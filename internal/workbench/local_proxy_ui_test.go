// Modified for pshell in 2026 under the Apache License, Version 2.0.

package workbench

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

func TestDockerProxyCommandInstallsBeforeItCleansAndRestarts(t *testing.T) {
	command := localProxyDockerConfigCommand(7897)
	for _, want := range []string{
		"mktemp /etc/systemd/system/docker.service.d/.pshell-proxy.conf.XXXXXX",
		"tee \"$pshell_proxy_tmp\"",
		"mv \"$pshell_proxy_tmp\" /etc/systemd/system/docker.service.d/pshell-proxy.conf",
		"rm -f /etc/systemd/system/docker.service.d/motty-proxy.conf",
		"HTTP_PROXY=http://127.0.0.1:7897",
		"HTTPS_PROXY=http://127.0.0.1:7897",
	} {
		if !strings.Contains(command, want) {
			t.Fatalf("config command lacks %q:\n%s", want, command)
		}
	}
	temporary := strings.Index(command, "mktemp")
	write := strings.Index(command, "tee \"$pshell_proxy_tmp\"")
	install := strings.Index(command, "mv \"$pshell_proxy_tmp\"")
	clean := strings.Index(command, "rm -f /etc/systemd/system/docker.service.d/motty-proxy.conf")
	restart := strings.Index(command, "systemctl restart docker")
	if temporary < 0 || write < 0 || install < 0 || clean < 0 || restart < 0 ||
		!(temporary < write && write < install && install < clean && clean < restart) {
		t.Fatalf("order temporary=%d write=%d install=%d clean=%d restart=%d:\n%s",
			temporary, write, install, clean, restart, command)
	}
	// A failed run cleans up the file it made and no other.
	if !strings.Contains(command, "sudo rm -f \"$pshell_proxy_tmp\"") {
		t.Fatalf("the failed write does not clean up its own file:\n%s", command)
	}
	if strings.Contains(command, "pshell-proxy.conf.tmp") {
		t.Fatalf("the command still uses a fixed temporary name:\n%s", command)
	}

	restore := localProxyDockerRestoreCommand()
	for _, want := range []string{
		"rm -f /etc/systemd/system/docker.service.d/motty-proxy.conf",
		"rm -f /etc/systemd/system/docker.service.d/pshell-proxy.conf",
	} {
		if !strings.Contains(restore, want) {
			t.Fatalf("restore command lacks %q:\n%s", want, restore)
		}
	}
	// The restore leaves the temporary file of a run that is still writing alone.
	if strings.Contains(restore, ".pshell-proxy.conf") {
		t.Fatalf("the restore command removes a temporary file:\n%s", restore)
	}
	if localProxyDockerConfigCommand(0) != "" {
		t.Fatal("port 0 produced a config command")
	}
}

// dockerProxyHarness runs the command the user copies with a sudo stand-in, so
// the files it writes are the ones a test can look at. Each run carries its own
// marker, so two runs can be told apart without sharing state.
type dockerProxyHarness struct {
	root       string
	operations string
	temporary  string
	ready      string
	installed  string
	snapshot   string
}

func newDockerProxyHarness(t *testing.T) *dockerProxyHarness {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("the copied command is a POSIX shell script, which a Windows test cannot run")
	}
	if _, err := exec.LookPath("sh"); err != nil {
		t.Skip("sh is unavailable")
	}
	root := t.TempDir()
	bin := filepath.Join(root, "bin")
	if err := os.Mkdir(bin, 0o755); err != nil {
		t.Fatal(err)
	}
	sudo := `#!/bin/sh
command_name=$1
shift
printf '%s\n' "$command_name" >>"$PSHELL_STUB_OPERATIONS"
mapped() { printf '%s/%s' "$PSHELL_STUB_ROOT" "${1##*/}"; }
case "$command_name" in
mkdir)
	exit 0
	;;
mktemp)
	template=$(mapped "$1")
	name=${template##*/}
	prefix=${name%.XXXXXX}
	suffix="$$-$(awk 'BEGIN{srand();printf "%06d", rand()*1000000}')"
	path="$PSHELL_STUB_ROOT/$prefix$suffix"
	: >"$path"
	if [ -n "${PSHELL_STUB_TEMP_LOG:-}" ]; then printf '%s\n' "$path" >>"$PSHELL_STUB_TEMP_LOG"; fi
	printf '%s\n' "$path"
	;;
tee)
	destination=$(mapped "$1")
	content=$(cat)
	if [ "${PSHELL_STUB_FAIL_TEE:-0}" = 1 ]; then
		printf '%s\n' "$content" | head -n 1 >"$destination"
		exit 1
	fi
	if [ -n "${PSHELL_STUB_READY:-}" ]; then
		# Part of the file, a ready signal, then wait for the other run to
		# install its own file before writing the rest.
		printf '%s\n' "$content" | head -n 1 >"$destination"
		: >"$PSHELL_STUB_READY"
		waited=0
		while [ ! -e "${PSHELL_STUB_INSTALLED:-}" ]; do
			waited=$((waited + 1))
			if [ "$waited" -gt 400 ]; then exit 1; fi
			sleep 0.05
		done
		printf '%s' "$content" >>"$destination"
	else
		printf '%s' "$content" >"$destination"
	fi
	printf '\n# marker %s\n' "${PSHELL_STUB_MARKER:-}" >>"$destination"
	;;
chmod)
	;;
mv)
	mv "$(mapped "$1")" "$(mapped "$2")"
	if [ -n "${PSHELL_STUB_SNAPSHOT:-}" ]; then
		{ printf '=== marker: %s ===\n' "${PSHELL_STUB_MARKER:-}"; cat "$(mapped "$2")"; } >>"$PSHELL_STUB_SNAPSHOT"
	fi
	if [ -n "${PSHELL_STUB_INSTALLED:-}" ]; then : >"$PSHELL_STUB_INSTALLED"; fi
	;;
rm)
	for argument in "$@"; do
		case "$argument" in
		-*) ;;
		*) rm -f "$(mapped "$argument")" ;;
		esac
	done
	;;
systemctl)
	;;
*)
	exit 1
	;;
esac
`
	if err := os.WriteFile(filepath.Join(bin, "sudo"), []byte(sudo), 0o755); err != nil {
		t.Fatal(err)
	}
	return &dockerProxyHarness{
		root:       root,
		operations: filepath.Join(root, "operations.log"),
		temporary:  filepath.Join(root, "temporary.log"),
		ready:      filepath.Join(root, "ready"),
		installed:  filepath.Join(root, "installed"),
		snapshot:   filepath.Join(root, "installs.log"),
	}
}

func (h *dockerProxyHarness) environment(extra map[string]string) []string {
	values := map[string]string{
		"PATH":                   filepath.Join(h.root, "bin") + string(os.PathListSeparator) + os.Getenv("PATH"),
		"PSHELL_STUB_OPERATIONS": h.operations,
		"PSHELL_STUB_ROOT":       h.root,
		"PSHELL_STUB_TEMP_LOG":   h.temporary,
		"PSHELL_STUB_SNAPSHOT":   h.snapshot,
		"PSHELL_STUB_INSTALLED":  h.installed,
	}
	for key, value := range extra {
		values[key] = value
	}
	env := make([]string, 0, len(os.Environ())+len(values))
	for _, entry := range os.Environ() {
		key, _, _ := strings.Cut(entry, "=")
		if _, replaced := values[key]; replaced {
			continue
		}
		env = append(env, entry)
	}
	for key, value := range values {
		env = append(env, key+"="+value)
	}
	return env
}

func (h *dockerProxyHarness) command(extra map[string]string) *exec.Cmd {
	shell, err := exec.LookPath("sh")
	if err != nil {
		return nil
	}
	command := exec.Command(shell, "-c", localProxyDockerConfigCommand(7897))
	command.Env = h.environment(extra)
	return command
}

func (h *dockerProxyHarness) run(t *testing.T, extra map[string]string) (string, error) {
	t.Helper()
	command := h.command(extra)
	output, err := command.CombinedOutput()
	recorded, readErr := os.ReadFile(h.operations)
	if readErr != nil {
		t.Fatalf("the command ran without a sudo stand-in: %v\n%s", readErr, output)
	}
	return string(recorded), err
}

// temporaryFiles are the files a run made for itself and has not installed yet.
func (h *dockerProxyHarness) temporaryFiles(t *testing.T) []string {
	t.Helper()
	entries, err := os.ReadDir(h.root)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, entry := range entries {
		if strings.HasPrefix(entry.Name(), ".pshell-proxy.conf") {
			names = append(names, entry.Name())
		}
	}
	return names
}

// temporaryNames are the paths runs asked mktemp for, in order.
func (h *dockerProxyHarness) temporaryNames(t *testing.T) []string {
	t.Helper()
	content, err := os.ReadFile(h.temporary)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		t.Fatal(err)
	}
	return strings.Fields(string(content))
}

// installs are the drop-in contents written in place, in the order they were
// installed. The stand-in records each one as it happens, so a later install
// that overwrites the file does not hide it.
func (h *dockerProxyHarness) installs(t *testing.T) []string {
	t.Helper()
	content, err := os.ReadFile(h.snapshot)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		t.Fatal(err)
	}
	var entries []string
	for _, part := range strings.Split(string(content), "=== marker: ") {
		if part != "" {
			entries = append(entries, part)
		}
	}
	return entries
}

func (h *dockerProxyHarness) installedContent(t *testing.T) string {
	t.Helper()
	content, err := os.ReadFile(filepath.Join(h.root, "pshell-proxy.conf"))
	if err != nil {
		t.Fatalf("the drop-in was not installed: %v", err)
	}
	return string(content)
}

// TestDockerProxyCommandLeavesTheInstalledDropInIntact covers a write that
// fails part way: the installed drop-in stays as it was, the run reports the
// failure, and the file the run made for itself is cleaned up.
func TestDockerProxyCommandLeavesTheInstalledDropInIntact(t *testing.T) {
	harness := newDockerProxyHarness(t)
	installed := filepath.Join(harness.root, "pshell-proxy.conf")
	legacy := filepath.Join(harness.root, "motty-proxy.conf")
	if err := os.WriteFile(installed, []byte("previous\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(legacy, []byte("legacy\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	recorded, err := harness.run(t, map[string]string{"PSHELL_STUB_FAIL_TEE": "1"})
	if err == nil {
		t.Fatalf("a failed write returned success:\n%s", recorded)
	}
	content, err := os.ReadFile(installed)
	if err != nil {
		t.Fatal(err)
	}
	if string(content) != "previous\n" {
		t.Fatalf("a failed write damaged the installed drop-in: %q", content)
	}
	if _, err := os.Stat(legacy); err != nil {
		t.Fatalf("a failed write removed the legacy drop-in: %v", err)
	}
	if names := harness.temporaryFiles(t); len(names) != 0 {
		t.Fatalf("a failed write left its file behind: %v", names)
	}
	if strings.Contains(recorded, "mv") || strings.Contains(recorded, "systemctl") {
		t.Fatalf("a failed write installed the file or restarted Docker:\n%s", recorded)
	}
}

// waitForPath waits until a marker file a run writes exists.
func waitForPath(t *testing.T, path string) {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for {
		if _, err := os.Stat(path); err == nil {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("%s was not written", path)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

// TestTwoDockerProxyCommandsDoNotShareTheirFile runs two configuration
// commands with the first one stopped in the middle of its write. The second
// installs its own file and only then does the first continue: each run owns
// the file it writes, so neither can install or remove the other's.
func TestTwoDockerProxyCommandsDoNotShareTheirFile(t *testing.T) {
	harness := newDockerProxyHarness(t)
	legacy := filepath.Join(harness.root, "motty-proxy.conf")
	if err := os.WriteFile(legacy, []byte("legacy\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	// The first run writes part of its own file, signals ready, and waits for
	// the second run to install.
	first := harness.command(map[string]string{
		"PSHELL_STUB_MARKER":    "first",
		"PSHELL_STUB_READY":     harness.ready,
		"PSHELL_STUB_INSTALLED": harness.installed,
	})
	if err := first.Start(); err != nil {
		t.Fatal(err)
	}
	finished := false
	defer func() {
		if !finished {
			// Release a run that is still waiting before stopping it: killing
			// only the outer shell would leave the wait loop behind.
			_ = os.WriteFile(harness.installed, nil, 0o600)
			_ = first.Process.Kill()
			_ = first.Wait()
		}
	}()
	waitForPath(t, harness.ready)
	firstFile := harness.temporaryNames(t)
	if len(firstFile) != 1 {
		t.Fatalf("the first run made %d files of its own, want one", len(firstFile))
	}
	partial, err := os.ReadFile(firstFile[0])
	if err != nil {
		t.Fatalf("the first run has not written its file: %v", err)
	}
	if strings.Contains(string(partial), "# marker first") {
		t.Fatalf("the first run finished writing before the second one started:\n%s", partial)
	}

	// The second run finishes while the first is still writing.
	recorded, err := harness.run(t, map[string]string{"PSHELL_STUB_MARKER": "second"})
	if err != nil {
		t.Fatalf("the second run failed: %v\n%s", err, recorded)
	}
	// Each run took a file of its own from mktemp.
	names := harness.temporaryNames(t)
	if len(names) != 2 || names[0] == names[1] {
		t.Fatalf("the two runs did not take different files: %v", names)
	}
	// The second run installed a complete file of its own, before the first
	// continued writing.
	installs := harness.installs(t)
	if len(installs) == 0 || !strings.HasPrefix(installs[0], "second ===") ||
		!strings.Contains(installs[0], "HTTP_PROXY=http://127.0.0.1:7897") ||
		!strings.Contains(installs[0], "# marker second") {
		t.Fatalf("the second run did not install its own complete file: %q", installs)
	}

	if err := first.Wait(); err != nil {
		t.Fatalf("the first run: %v", err)
	}
	finished = true
	// The first installed its own complete file after the second, and no run
	// left a file of its own behind.
	installs = harness.installs(t)
	if len(installs) != 2 || !strings.HasPrefix(installs[1], "first ===") ||
		!strings.Contains(installs[1], "HTTP_PROXY=http://127.0.0.1:7897") ||
		!strings.Contains(installs[1], "# marker first") {
		t.Fatalf("the first run did not install its own complete file: %q", installs)
	}
	installed := harness.installedContent(t)
	if !strings.Contains(installed, "# marker first") || strings.Count(installed, "# marker") != 1 {
		t.Fatalf("the installed drop-in does not hold exactly the first run's file:\n%s", installed)
	}
	if names := harness.temporaryFiles(t); len(names) != 0 {
		t.Fatalf("a run left its file behind: %v", names)
	}
	if _, err := os.Stat(legacy); !os.IsNotExist(err) {
		t.Fatalf("the legacy drop-in remains: %v", err)
	}
}
