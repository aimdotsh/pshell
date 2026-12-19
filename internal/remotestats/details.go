package remotestats

import (
	"context"
	"fmt"
	"math"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"
)

// DetailRunner is deliberately separate from the fast streaming sampler. A
// slow filesystem must never stop CPU/memory sampling or the terminal.
type DetailRunner interface {
	RunCommand(context.Context, string, int) ([]byte, error)
}

type Disk struct {
	Path                   string
	Used, Total, Available uint64
	Percent                float64
	Virtual                bool
	// ReadBytesPerSecond and WriteBytesPerSecond are the mount's backing
	// device throughput over the last two detail readings. HasIO stays false
	// when the platform cannot attribute the mount to a device or cannot split
	// reads from writes (macOS), so the row shows no invented rate.
	ReadBytesPerSecond  uint64
	WriteBytesPerSecond uint64
	HasIO               bool

	// readBytes and writeBytes are the device's cumulative byte counters that
	// the rate between two readings is worked out from; ioCounters says they
	// were reported, so a device that has simply done no I/O is told apart from
	// one whose counters are missing.
	readBytes, writeBytes uint64
	ioCounters            bool
}

type Network struct {
	Name                            string
	Received, Sent                  uint64
	ReceivePerSecond, SendPerSecond uint64
	HasRate                         bool
	// Windows formatted performance counters expose rates, not byte totals.
	TotalsUnavailable bool
}

type Details struct {
	LoadUnavailable bool
	PrimaryDisk     string
	CPUCount        int
	Load            [3]float64
	Uptime          float64
	Kernel          string
	Disks           []Disk
	Networks        []Network
	Logins          []Login
	LoginsAvailable bool
	LoginsTruncated bool
}

type Login struct {
	User, Terminal, Since string
}

type DetailResult struct {
	Details Details
	Err     error
}

// DetailsWorker polls bounded summaries only while the monitor is enabled.
// All commands are fixed strings; no host name, path or process name is executed.
type DetailsWorker struct {
	results chan DetailResult
	cancel  context.CancelFunc
	done    chan struct{}
	close   sync.Once
}

func StartDetails(runner DetailRunner, notify func()) *DetailsWorker {
	return StartDetailsWithInterval(runner, notify, 5)
}

// StartDetailsWithInterval keeps slow metadata independent of fast streaming.
// An explicit selection without disks or network needs no details worker.
func StartDetailsWithInterval(runner DetailRunner, notify func(), seconds int, selected ...Metrics) *DetailsWorker {
	script := detailsCommand
	if len(selected) > 0 {
		if selection(selected)&(Disks|NetworkIO) == 0 {
			return nil
		}
		script = selectedDetails(script, false, selection(selected))
	}
	return startDetails(runner, notify, seconds, linuxShellCommand(script), selected...)
}

func startDetails(runner DetailRunner, notify func(), seconds int, command string, selected ...Metrics) *DetailsWorker {
	if !validInterval(seconds) {
		seconds = 5
	}
	ctx, cancel := context.WithCancel(context.Background())
	w := &DetailsWorker{results: make(chan DetailResult, 1), cancel: cancel, done: make(chan struct{})}
	go func() {
		defer close(w.done)
		defer close(w.results)
		var previous Details
		var previousAt time.Time
		for {
			request, finish := context.WithTimeout(ctx, 4*time.Second)
			data, err := runner.RunCommand(request, command, 96<<10)
			finish()
			if ctx.Err() != nil {
				return
			}
			var current Details
			if err == nil {
				current, err = parseDetails(data)
				current = selection(selected).FilterDetails(current)
			}
			at := time.Now()
			if err == nil {
				if !previousAt.IsZero() {
					networkRates(&current, previous, at.Sub(previousAt).Seconds())
					diskRates(&current, previous, at.Sub(previousAt).Seconds())
				}
				previous, previousAt = current, at
			}
			select {
			case <-w.results:
			default:
			}
			w.results <- DetailResult{Details: current, Err: err}
			if notify != nil {
				notify()
			}
			timer := time.NewTimer(time.Duration(seconds) * time.Second)
			select {
			case <-ctx.Done():
				timer.Stop()
				return
			case <-timer.C:
			}
		}
	}()
	return w
}

func (w *DetailsWorker) Results() <-chan DetailResult { return w.results }
func (w *DetailsWorker) Done() <-chan struct{}        { return w.done }
func (w *DetailsWorker) Close() {
	if w != nil {
		w.close.Do(w.cancel)
	}
}

const detailsCommand = `# pshell-monitor-details-v1
LC_ALL=C
export LC_ALL
[ -r /proc/stat ] && [ -r /proc/loadavg ] && [ -r /proc/uptime ] || exit 1
cores=$(awk '/^cpu[0-9]+ / { n++ } END { print n+0 }' /proc/stat)
read -r load1 load5 load15 _ </proc/loadavg
read -r uptime _ </proc/uptime
printf 'info\t%s\t%s\t%s\t%s\t%s\t%s\n' "$cores" "$load1" "$load5" "$load15" "$uptime" "$(uname -r)"
# Each mount's I/O comes from the block device that backs it: /proc/self/mountinfo
# gives every mount point its device number, which matches the major:minor a
# /proc/diskstats row carries. The match goes by the mount point, not by the df
# source name, so partitions, device-mapper volumes and bind mounts resolve to
# the right device; virtual filesystems (tmpfs, overlay) have no diskstats entry
# and keep I/O unset rather than reporting zero.
df -Pk -l 2>/dev/null | awk '
BEGIN {
    while ((getline line < "/proc/diskstats") > 0) {
        n = split(line, df, " ")
        if (n >= 10) diskio[df[1] ":" df[2]] = df[6] "\t" df[10]
    }
    while ((getline line < "/proc/self/mountinfo") > 0) {
        n = split(line, mi, " ")
        if (n >= 5) {
            mp = mi[5]
            gsub(/\\040/, " ", mp); gsub(/\\011/, "\t", mp); gsub(/\\012/, "\n", mp); gsub(/\\134/, "\\", mp)
            devnum[mp] = mi[3]
        }
    }
}
NR>1 && $2 ~ /^[0-9]+$/ && $3 ~ /^[0-9]+$/ {
    mount=$0; for (i=0;i<5;i++) sub(/^[ \t]*[^ \t]+[ \t]+/, "", mount)
    virtual=($1=="tmpfs" || $1=="devtmpfs" || mount ~ /^\/(dev|sys|proc|run)(\/|$)/ || mount ~ /^\/snap\// || mount ~ /^\/etc\/(hosts|hostname|resolv.conf)$/)
    key = devnum[mount]
    if (key in diskio) {
        split(diskio[key], io, "\t")
        printf "disk\t%s\t%s\t%s\t%s\t%d\t%s\t%s\t%s\t1\n", $2,$3,$4,$5,virtual,mount,io[1],io[2]
    } else {
        printf "disk\t%s\t%s\t%s\t%s\t%d\t%s\t0\t0\t0\n", $2,$3,$4,$5,virtual,mount
    }
    if (++count>=64) exit
}'
awk 'NR>2 {
    split($0,parts,":"); name=parts[1]; gsub(/^[ \t]+|[ \t]+$/, "", name)
    rest=parts[2]; sub(/^[ \t]+/, "", rest); split(rest,v,/[ \t]+/)
    if (name!="lo") printf "net\t%s\t%s\t%s\n",name,v[1],v[9]
    if (++n>=64) exit
}' /proc/net/dev
` + loginsCommand

const loginsCommand = `if command -v who >/dev/null 2>&1 && logins=$(who 2>/dev/null); then
	printf 'logins-ready\n'
	printf '%s\n' "$logins" | awk 'NF>=3 {
		if (++count>32) { print "logins-truncated"; exit }
		printf "login\t%s\t%s\t", $1, $2
		for (i=3; i<=NF; i++) printf "%s%s", (i==3 ? "" : " "), $i
		printf "\n"
	}'
else
	printf 'logins-unavailable\n'
fi
`

func parseDetails(data []byte) (Details, error) {
	var d Details
	if len(data) > 96<<10 {
		return d, ErrMalformed
	}
	for _, line := range strings.Split(string(data), "\n") {
		p := strings.SplitN(strings.TrimSuffix(line, "\r"), "\t", 10)
		switch p[0] {
		case "logins-ready":
			d.LoginsAvailable = true
		case "logins-unavailable":
			d.LoginsAvailable = false
		case "logins-truncated":
			d.LoginsTruncated = true
		case "login":
			if len(p) != 4 || len(d.Logins) >= 32 || !d.LoginsAvailable {
				continue
			}
			user, terminal, since := detailText(p[1], 64), detailText(p[2], 64), detailText(p[3], 160)
			if user != "" && terminal != "" && since != "" {
				d.Logins = append(d.Logins, Login{User: user, Terminal: terminal, Since: since})
			}
		case "info":
			if len(p) != 7 {
				return Details{}, ErrMalformed
			}
			n, err := strconv.Atoi(p[1])
			if err != nil || n < 1 || n > 1<<20 {
				return Details{}, ErrMalformed
			}
			d.CPUCount = n
			for i := range d.Load {
				v, ok := detailFloat(p[i+2])
				if !ok {
					return Details{}, ErrMalformed
				}
				d.Load[i] = v
			}
			v, ok := detailFloat(p[5])
			if !ok {
				return Details{}, ErrMalformed
			}
			d.Uptime = v
			d.Kernel = detailText(p[6], 120)
		case "disk":
			// disk\t<total>\t<used>\t<available>\t<percent>%\t<virtual>\t<mount>[\t<sectors read>\t<sectors written>\t<has io>]
			if len(p) < 7 || len(d.Disks) >= 64 || !strings.HasPrefix(p[6], "/") {
				continue
			}
			total, ok1 := detailBytes(p[1])
			used, ok2 := detailBytes(p[2])
			available, ok3 := detailBytes(p[3])
			percent, ok4 := detailFloat(strings.TrimSuffix(p[4], "%"))
			if !ok1 || !ok2 || !ok3 || !ok4 || total == 0 {
				continue
			}
			disk := Disk{Path: detailText(p[6], 2048), Total: total, Used: used, Available: available, Percent: min(percent, 100), Virtual: p[5] == "1"}
			if len(p) == 10 && p[9] == "1" {
				read, okr := detailSectors(p[7])
				write, okw := detailSectors(p[8])
				if okr && okw {
					disk.readBytes, disk.writeBytes, disk.ioCounters = read, write, true
				}
			}
			d.Disks = append(d.Disks, disk)
		case "net":
			if len(p) != 4 || len(d.Networks) >= 64 {
				continue
			}
			rx, e1 := strconv.ParseUint(p[2], 10, 64)
			tx, e2 := strconv.ParseUint(p[3], 10, 64)
			if e1 == nil && e2 == nil {
				d.Networks = append(d.Networks, Network{Name: detailText(p[1], 64), Received: rx, Sent: tx})
			}

		}
	}
	if d.CPUCount == 0 {
		return Details{}, fmt.Errorf("%w: no system details", ErrMalformed)
	}
	sort.SliceStable(d.Disks, func(i, j int) bool {
		a, b := d.Disks[i], d.Disks[j]
		if (a.Path == "/") != (b.Path == "/") {
			return a.Path == "/"
		}
		if a.Virtual != b.Virtual {
			return !a.Virtual
		}
		return a.Percent > b.Percent
	})
	return d, nil
}

func detailText(value string, limit int) string {
	value = strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return -1
		}
		return r
	}, strings.ToValidUTF8(value, ""))
	r := []rune(strings.TrimSpace(value))
	if len(r) > limit {
		r = r[:limit]
	}
	return string(r)
}
func detailFloat(value string) (float64, bool) {
	v, e := strconv.ParseFloat(value, 64)
	return v, e == nil && !math.IsInf(v, 0) && !math.IsNaN(v) && v >= 0
}
func detailBytes(value string) (uint64, bool) {
	v, e := strconv.ParseUint(value, 10, 64)
	return v << 10, e == nil && v <= math.MaxUint64>>10
}

// detailSectors converts a /proc/diskstats sector count, which the kernel always
// reports in 512-byte units, to bytes.
func detailSectors(value string) (uint64, bool) {
	v, e := strconv.ParseUint(value, 10, 64)
	return v << 9, e == nil && v <= math.MaxUint64>>9
}
func networkRates(current *Details, previous Details, seconds float64) {
	if seconds <= 0 {
		return
	}
	for i := range current.Networks {
		for _, before := range previous.Networks {
			after := &current.Networks[i]
			if before.Name == after.Name {
				after.ReceivePerSecond = rate(before.Received, after.Received, seconds)
				after.SendPerSecond = rate(before.Sent, after.Sent, seconds)
				after.HasRate = true
				break
			}
		}
	}
}

// diskRates turns each mount's cumulative device counters into throughput
// between the two readings. A disk whose counters were not reported keeps
// HasIO false; a counter that moved backwards (a reset device) stays unavailable
// rather than a wrapped rate.
func diskRates(current *Details, previous Details, seconds float64) {
	if seconds <= 0 {
		return
	}
	for i := range current.Disks {
		after := &current.Disks[i]
		if !after.ioCounters {
			continue
		}
		for j := range previous.Disks {
			before := &previous.Disks[j]
			if before.Path != after.Path || !before.ioCounters || before.readBytes > after.readBytes || before.writeBytes > after.writeBytes {
				continue
			}
			after.ReadBytesPerSecond = rate(before.readBytes, after.readBytes, seconds)
			after.WriteBytesPerSecond = rate(before.writeBytes, after.writeBytes, seconds)
			after.HasIO = true
			break
		}
	}
}
