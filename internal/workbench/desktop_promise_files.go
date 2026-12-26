// Created for pshell in 2026 under the Apache License, Version 2.0.

package workbench

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"

	"github.com/vivaui/viva/app"

	"pshell/internal/desktop"
)

// errPromiseGone 表示剪贴板中的远程 Promise 文件已被新复制内容替换或释放，等待粘贴的请求静默中止。
var errPromiseGone = errors.New("the copied files are no longer on the clipboard")

// desktopPromisedClipboard 保存当前进程放入本机剪贴板的远程文件 Promise（Windows 平台），
// 使同一进程内的其他 RDP 主机在粘贴时能够按需落盘暂存一次并通过标准文件剪贴板发送给目标远端主机。
type desktopPromisedClipboard struct {
	mu    sync.Mutex
	next  uint64
	seq   uint64
	files []app.FilePromise
	prep  *promiseStaging
}

type promiseStaging struct {
	refs         atomic.Int32 // clipboard owner plus one per waiting or serving destination
	seq          uint64
	cancel       context.CancelFunc
	done         chan struct{}
	paths        []string
	skipped      int
	firstSkipped string
	err          error
}

func (p *desktopPromisedClipboard) nextSeq() uint64 {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.next++
	if p.next == 0 {
		p.next++
	}
	return p.next
}

func (p *desktopPromisedClipboard) install(seq uint64, files []app.FilePromise) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.prep != nil {
		p.prep.cancel()
		p.prep.drop()
		p.prep = nil
	}
	p.seq, p.files = seq, files
}

func (p *desktopPromisedClipboard) release(seq uint64) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.seq != seq {
		return
	}
	p.seq, p.files = 0, nil
	if p.prep != nil && p.prep.seq == seq {
		p.prep.cancel()
		p.prep.drop()
		p.prep = nil
	}
}

func (p *desktopPromisedClipboard) live() (seq uint64, count int, ok bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.seq == 0 || len(p.files) == 0 {
		return 0, 0, false
	}
	return p.seq, len(p.files), true
}

func (prep *promiseStaging) drop() {
	if prep.refs.Add(-1) == 0 && len(prep.paths) > 0 {
		// All paths are direct children of a newly created private directory.
		go os.RemoveAll(filepath.Dir(prep.paths[0]))
	}
}

// stage shares one download. Every waiter retains the directory before
// releasing p.mu so replacing the clipboard cannot race a pending read.
func (p *desktopPromisedClipboard) stage(seq uint64) ([]string, int, string, func(), error) {
	p.mu.Lock()
	if p.seq == 0 || p.seq != seq {
		p.mu.Unlock()
		return nil, 0, "", nil, errPromiseGone
	}
	prep := p.prep
	if prep == nil {
		ctx, cancel := context.WithCancel(context.Background())
		prep = &promiseStaging{seq: seq, cancel: cancel, done: make(chan struct{})}
		prep.refs.Store(1)
		p.prep = prep
		files := p.files
		go func() {
			defer close(prep.done)
			defer cancel()
			prep.paths, prep.skipped, prep.firstSkipped, prep.err = stageFilePromises(ctx, files)
		}()
	}
	prep.refs.Add(1)
	p.mu.Unlock()
	<-prep.done
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.prep != prep {
		prep.drop()
		return nil, 0, "", nil, errPromiseGone
	}
	if prep.err != nil {
		p.prep = nil
		prep.drop()
		prep.drop()
		return nil, prep.skipped, prep.firstSkipped, nil, prep.err
	}
	return prep.paths, prep.skipped, prep.firstSkipped, sync.OnceFunc(prep.drop), nil
}

func promiseFilesKey(seq uint64) string {
	return "\x00promise-files:" + strconv.FormatUint(seq, 16)
}

func (state *State) promisedFileClipboard() *desktopPromisedClipboard {
	if group := state.options.Group; group != nil {
		return &group.desktopPromise
	}
	return &state.desktopPromise
}

func (state *State) livePromisedFiles() (*desktopPromisedClipboard, uint64, int, bool) {
	holder := state.promisedFileClipboard()
	seq, count, ok := holder.live()
	if !ok {
		return holder, 0, 0, false
	}
	return holder, seq, count, true
}

func stageFilePromises(ctx context.Context, files []app.FilePromise) (paths []string, skipped int, firstSkipped string, err error) {
	return stagePromisesWithLimit(ctx, files, 4<<30)
}

// Only reap directories in our own cache that belong to a known dead
// process. Never infer inactivity from age, or scan unrelated system temp files.
func newPromiseDir() (string, error) {
	base, err := os.UserCacheDir()
	if err != nil {
		return "", err
	}
	base = filepath.Join(base, "pshell", "rdp-clipboard")
	if err = os.MkdirAll(base, 0700); err != nil {
		return "", err
	}
	entries, _ := os.ReadDir(base)
	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		parts := strings.Split(entry.Name(), "-")
		if len(parts) != 3 || parts[0] != "stage" {
			continue
		}
		pid, err := strconv.Atoi(parts[1])
		if err != nil || pid <= 0 || pid == os.Getpid() {
			continue
		}
		if _, err := strconv.ParseUint(parts[2], 10, 32); err != nil {
			continue
		}
		proc, err := os.FindProcess(pid)
		gone := runtime.GOOS == "windows" && errors.Is(err, syscall.Errno(87)) // ERROR_INVALID_PARAMETER
		if err == nil {
			if runtime.GOOS != "windows" {
				gone = errors.Is(proc.Signal(syscall.Signal(0)), os.ErrProcessDone)
			}
			_ = proc.Release()
		}
		if gone {
			_ = os.RemoveAll(filepath.Join(base, entry.Name()))
		}
	}
	return os.MkdirTemp(base, "stage-"+strconv.Itoa(os.Getpid())+"-")
}

var errPromiseLimit = errors.New("remote clipboard staging limit exceeded")

func stagePromisesWithLimit(ctx context.Context, files []app.FilePromise, remaining int64) (paths []string, skipped int, firstSkipped string, err error) {
	root, err := newPromiseDir()
	if err != nil {
		return nil, 0, "", err
	}
	keep := false
	defer func() {
		if !keep {
			_ = os.RemoveAll(root)
		}
	}()
	skip := func(name string) {
		skipped++
		if firstSkipped == "" {
			firstSkipped = name
		}
	}
	count := 0
	var walk func(depth int, parent string, promise app.FilePromise) (string, bool, error)
	walk = func(depth int, parent string, promise app.FilePromise) (string, bool, error) {
		if ctx.Err() != nil {
			return "", false, errPromiseGone
		}
		count++
		if depth > 32 || count > app.MaxDragFiles {
			return "", false, errPromiseLimit
		}
		name := promise.Name
		if !filepath.IsLocal(name) || strings.TrimRight(name, " .") != name || strings.Contains(name, ":") || strings.ContainsAny(name, "/\\\x00") {
			skip(name)
			return "", false, nil
		}
		target := filepath.Join(parent, name)
		if promise.Directory {
			if err := os.Mkdir(target, 0o700); err != nil {
				skip(name)
				return "", false, nil
			}
			children, listErr := promise.List()
			if listErr != nil {
				_ = os.RemoveAll(target)
				skip(name)
				return "", false, nil
			}
			for _, child := range children {
				if _, _, err := walk(depth+1, target, child); err != nil {
					return "", false, err
				}
			}
			return target, true, nil
		}
		reader, openErr := promise.Open()
		if openErr != nil {
			skip(name)
			return "", false, nil
		}
		defer reader.Close()
		file, createErr := os.OpenFile(target, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
		if createErr != nil {
			skip(name)
			return "", false, nil
		}
		limited := &io.LimitedReader{R: reader, N: remaining + 1}
		copyErr := copyPromisedFile(ctx, file, limited)
		remaining = limited.N - 1
		closeErr := file.Close()
		if remaining < 0 {
			return "", false, errPromiseLimit
		}
		if copyErr != nil {
			_ = os.Remove(target)
			if ctx.Err() != nil {
				return "", false, errPromiseGone
			}
			skip(name)
			return "", false, nil
		}
		if closeErr != nil {
			_ = os.Remove(target)
			skip(name)
			return "", false, nil
		}
		return target, true, nil
	}
	for _, top := range files {
		p, ok, walkErr := walk(1, root, top)
		if walkErr != nil {
			return nil, skipped, firstSkipped, walkErr
		}
		if ok {
			paths = append(paths, p)
		}
	}
	if ctx.Err() != nil {
		return nil, skipped, firstSkipped, errPromiseGone
	}
	if len(paths) == 0 {
		return nil, skipped, firstSkipped, desktop.ErrNothingToOffer
	}
	keep = true
	return paths, skipped, firstSkipped, nil
}

func copyPromisedFile(ctx context.Context, dst io.Writer, src io.Reader) error {
	buffer := make([]byte, 64<<10)
	for {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		read, readErr := src.Read(buffer)
		if read > 0 {
			if _, writeErr := dst.Write(buffer[:read]); writeErr != nil {
				return writeErr
			}
		}
		if readErr == io.EOF {
			return nil
		}
		if readErr != nil {
			return readErr
		}
	}
}
