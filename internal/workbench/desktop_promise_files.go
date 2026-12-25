// Created for pshell in 2026 under the Apache License, Version 2.0.

package workbench

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"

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

// stage 将序号为 seq 的 Promise 文件树在后台落盘暂存到私有临时目录一次，供所有等待粘贴该批文件的远端会话复用。
func (p *desktopPromisedClipboard) stage(seq uint64) (paths []string, skipped int, firstSkipped string, err error) {
	p.mu.Lock()
	if p.seq == 0 || p.seq != seq {
		p.mu.Unlock()
		return nil, 0, "", errPromiseGone
	}
	prep := p.prep
	if prep == nil || prep.seq != seq {
		ctx, cancel := context.WithCancel(context.Background())
		prep = &promiseStaging{seq: seq, cancel: cancel, done: make(chan struct{})}
		p.prep = prep
		files := p.files
		p.mu.Unlock()
		go func() {
			defer close(prep.done)
			defer cancel()
			prep.paths, prep.skipped, prep.firstSkipped, prep.err = stageFilePromises(ctx, files)
		}()
	} else {
		p.mu.Unlock()
	}
	<-prep.done
	paths, skipped, firstSkipped, err = prep.paths, prep.skipped, prep.firstSkipped, prep.err
	if err != nil {
		p.mu.Lock()
		if p.prep == prep {
			p.prep = nil
		}
		p.mu.Unlock()
	}
	return paths, skipped, firstSkipped, err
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
	root, err := os.MkdirTemp("", "pshell-rdp-promise-")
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
	var walk func(parent string, promise app.FilePromise) (string, bool, error)
	walk = func(parent string, promise app.FilePromise) (string, bool, error) {
		if ctx.Err() != nil {
			return "", false, errPromiseGone
		}
		name := promise.Name
		if name == "" || name == "." || name == ".." || strings.ContainsAny(name, "/\\\x00") {
			skip(name)
			return "", false, nil
		}
		target := filepath.Join(parent, name)
		if promise.Directory {
			if err := os.MkdirAll(target, 0o700); err != nil {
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
				if _, _, err := walk(target, child); err != nil {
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
		copyErr := copyPromisedFile(ctx, file, reader)
		closeErr := file.Close()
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
		p, ok, walkErr := walk(root, top)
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
