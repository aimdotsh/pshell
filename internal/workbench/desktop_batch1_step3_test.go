// Created for pshell in 2026 under the Apache License, Version 2.0.

package workbench

import (
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"sync"
	"testing"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"

	"pshell/internal/desktop"
	"pshell/internal/sshconn"
)

// 验证 desktopKeyEvent 完整保留物理扫描码（含非拉丁字符或无字符事件），供 RDP 物理键位优先路由处理。
func TestDesktopKeyEventPreservesPhysicalScanCode(t *testing.T) {
	ev, ok := desktopKeyEvent(gfx.KeyEvent{
		Text:  "。",
		Win32: gfx.Win32Key{ScanCode: 0x34},
	})
	if !ok || ev.Scan != 0x34 || ev.Rune != '。' {
		t.Fatalf("fullwidth period key event = %+v, ok=%v, want Scan=0x34", ev, ok)
	}

	// 无字符的物理键事件仍保留扫描码
	evNoText, ok := desktopKeyEvent(gfx.KeyEvent{
		Win32: gfx.Win32Key{ScanCode: 0x34},
	})
	if !ok || evNoText.Scan != 0x34 || evNoText.Rune != 0 {
		t.Fatalf("no-text physical key event = %+v, ok=%v, want Scan=0x34", evNoText, ok)
	}
}

// 验证 RDP 初次连接、断开重连及失败重试时（即便终端工具栏停靠在底部或侧边）均按最终桌面窗格的精确尺寸建连，避免连上后二次跳变分辨率。
func TestRDPDialAndRetryMeasureDestinationDesktopSize(t *testing.T) {
	_, options := newWorld(t)
	state := newTestState(t, options)
	state.options.Invalidate = func() {}
	state.connectionReconnect = reconnectOff

	// 将终端工具栏停靠到底部，测试桌面建连页不会被终端底栏误扣高度
	state.ensureToolbarDock()
	for i := range state.toolbars.dock {
		if entry := &state.toolbars.dock[i]; entry.Group == toolbarTerminal {
			entry.Zone = toolbarDockBottom
		}
	}

	size := gfx.Size{Width: 1280, Height: 800}
	screen := newFrames(state, 1)
	screen.paint(size, 0)
	eventCanvases[state] = &screen.canvas

	var widths, heights []int
	failFirst := true
	state.dialDesktop = func(ctx context.Context, req desktopRequest) (desktop.Session, error) {
		widths = append(widths, req.Width)
		heights = append(heights, req.Height)
		if failFirst {
			failFirst = false
			return nil, errors.New("temporary failure")
		}
		return newPictureOnly(), nil
	}

	addStreamHost(state, Host{Label: "Win", Address: "win.example.com", User: "admin", Protocol: protocolRDP})
	openHost(state)
	session, _ := state.sessionByIDPointer(state.activeSessionID)
	waitUntil(t, state, "failed dial", func() bool { return session.failed() })

	// 点击重试
	state.startConnection(session, session.host)
	waitUntil(t, state, "connected desktop", func() bool {
		return session.desk != nil && session.phase == sshconn.PhaseConnected
	})
	screen.paint(size, 0)

	want := desktopTargetFor(session.desk.area, state.pixelScale)
	if len(widths) != 2 || widths[0] != want.width || heights[0] != want.height || widths[1] != want.width || heights[1] != want.height {
		t.Fatalf("dialed sizes = %vx%v, want both equal to destination desktop %dx%d", widths, heights, want.width, want.height)
	}
}

type crossHostPromiseReceiver struct {
	*pictureOnly
	mu    sync.Mutex
	files map[string][]byte
}

func (r *crossHostPromiseReceiver) SetClipboardFiles(paths []string) (desktop.FileOffer, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.files == nil {
		r.files = make(map[string][]byte)
	}
	var offer desktop.FileOffer
	for _, p := range paths {
		data, err := os.ReadFile(p)
		if err != nil {
			return offer, err
		}
		r.files[filepath.Base(p)] = data
		offer.Files++
		offer.Bytes += uint64(len(data))
	}
	return offer, nil
}

// 验证 Windows Promise 模式下在一台 RDP 主机复制的文件，切换到另一台已授权剪贴板的 RDP 主机时可按需落盘暂存并完成跨主机提供与粘贴。
func TestPromisedRemoteFilesCanBePastedIntoAnotherRDPHost(t *testing.T) {
	var heldPromises []app.FilePromise
	var releaseFn func()
	_, options := newWorld(t)
	options.ClipboardFilePromises = func() bool { return true }
	options.ClipboardFiles = func() ([]string, error) { return nil, nil }
	options.SetClipboardFilePromises = func(files []app.FilePromise, released func()) error {
		heldPromises = files
		releaseFn = released
		return nil
	}
	defer func() {
		if releaseFn != nil {
			releaseFn()
		}
	}()

	target := &crossHostPromiseReceiver{pictureOnly: newPictureOnly()}
	state, sessionB := openedDesktopSession(t, Host{
		Label:          "HostB",
		Address:        "b.example.com",
		Protocol:       protocolRDP,
		Clipboard:      true,
		ClipboardAllow: true,
	}, target)

	// 模拟从另一台主机 HostA 接收到的 Promise 文件已写入进程剪贴板
	content := []byte("cross-host-rdp-payload")
	seq := state.promisedFileClipboard().nextSeq()
	promises := []app.FilePromise{{
		Name: "report.sql",
		Size: int64(len(content)),
		Open: func() (io.ReadCloser, error) {
			return io.NopCloser(bytes.NewReader(content)), nil
		},
	}}
	_ = options.SetClipboardFilePromises(promises, func() { state.promisedFileClipboard().release(seq) })
	state.promisedFileClipboard().install(seq, promises)
	if len(heldPromises) != 1 {
		t.Fatal("expected promise installed")
	}

	// 在 HostB 执行剪贴板文件同步，应自动暂存 Promise 文件并调用 SetClipboardFiles 发送给 HostB
	if !state.syncClipboardFiles(sessionB.desk) {
		t.Fatal("expected syncClipboardFiles to recognize live promised files")
	}
	waitUntil(t, state, "cross-host staged file offer", func() bool {
		state.finishFileOffers(sessionB.desk)
		target.mu.Lock()
		defer target.mu.Unlock()
		return bytes.Equal(target.files["report.sql"], content)
	})
}
