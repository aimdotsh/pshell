// Copyright 2026 pshell contributors
// SPDX-License-Identifier: Apache-2.0

package workbench

import (
	"context"
	"sync"
	"testing"
	"time"

	"pshell/internal/desktop"
	layoutcore "pshell/internal/workspace"
)

type visibilityTrackingDesktop struct {
	capturableDesktop
	mu       sync.Mutex
	actives  []bool
	presents int
}

func (d *visibilityTrackingDesktop) SetActive(active bool) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.actives = append(d.actives, active)
}

func (d *visibilityTrackingDesktop) Present(dst desktop.Presenter) bool {
	d.mu.Lock()
	d.presents++
	d.mu.Unlock()
	return d.capturableDesktop.Present(dst)
}

func TestMinimizeAndTrayHideImmediatelySuppressDesktopAndSkipPresent(t *testing.T) {
	state := newTestState(t, Options{})
	state.activeSection = sectionTerminal

	remote := &visibilityTrackingDesktop{capturableDesktop: *newCapturableDesktop(800, 600)}
	view := newDesktopView(remote, false)
	defer view.close()
	session := Session{ID: 1, host: Host{Protocol: protocolRDP}, desk: view}
	state.sessions = []Session{session}
	wsID, paneID, err := state.deck.Create("rdp")
	if err != nil {
		t.Fatalf("deck.Create: %v", err)
	}
	if err := state.deck.Bind(wsID, paneID, layoutcore.SessionID(1)); err != nil {
		t.Fatalf("deck.Bind: %v", err)
	}

	shown := true
	state.windowVisible = func() bool { return shown }

	// 最小化窗口时应立即向远程桌面发送 SetActive(false)，不依赖下一次重绘帧。
	state.SetWindowMinimized(true)
	remote.mu.Lock()
	if len(remote.actives) != 1 || remote.actives[0] {
		t.Fatalf("after minimize actives = %v, want [false]", remote.actives)
	}
	presentsBefore := remote.presents
	remote.mu.Unlock()

	// 不可见状态下 pumpDesktop 应跳过 Present 纹理同步。
	state.pumpDesktop(&state.sessions[0])
	remote.mu.Lock()
	if remote.presents != presentsBefore {
		t.Fatalf("invisible pumpDesktop called Present (%d -> %d)", presentsBefore, remote.presents)
	}
	remote.mu.Unlock()

	// 恢复窗口后立即恢复 SetActive(true)。
	state.SetWindowMinimized(false)
	remote.mu.Lock()
	if len(remote.actives) != 2 || !remote.actives[1] {
		t.Fatalf("after restore actives = %v, want [false true]", remote.actives)
	}
	remote.mu.Unlock()

	// 隐藏到托盘（windowVisible=false）时立即发送 SetActive(false)。
	shown = false
	state.NoteHiddenToTray()
	remote.mu.Lock()
	if len(remote.actives) != 3 || remote.actives[2] {
		t.Fatalf("after tray hide actives = %v, want [false true false]", remote.actives)
	}
	remote.mu.Unlock()
}

func TestAIBackendCapturePixelsIdleTrimAndRelease(t *testing.T) {
	origTTL := aiCapturePixelsIdleTTL
	aiCapturePixelsIdleTTL = 40 * time.Millisecond
	defer func() { aiCapturePixelsIdleTTL = origTTL }()

	b := &aiBackend{}
	b.captureMu.Lock()
	b.capturePixels = make([]byte, 0, 1024)
	b.scheduleCapturePixelsTrimLocked()
	b.captureMu.Unlock()

	deadline := time.Now().Add(time.Second)
	for time.Now().Before(deadline) {
		b.captureMu.Lock()
		released := b.capturePixels == nil
		b.captureMu.Unlock()
		if released {
			break
		}
		time.Sleep(15 * time.Millisecond)
	}
	b.captureMu.Lock()
	if b.capturePixels != nil {
		b.captureMu.Unlock()
		t.Fatal("expected capturePixels to be trimmed after idle TTL")
	}
	b.capturePixels = make([]byte, 0, 2048)
	b.scheduleCapturePixelsTrimLocked()
	b.captureMu.Unlock()

	// releaseDesktops 应立即清空复用缓冲并停止定时器。
	b.releaseDesktops()
	b.captureMu.Lock()
	defer b.captureMu.Unlock()
	if b.capturePixels != nil || b.captureTrim != nil {
		t.Fatalf("releaseDesktops left capture buffer or timer alive")
	}
}

func TestDashboardSuspendsCollectorsWhenWindowMinimizedOrHidden(t *testing.T) {
	s, _, _ := dashboardTestState(t)
	id := createDashboard(t, s, "A")
	s.Click(hitDashboardToggle)
	waitDashboard(t, s, id)

	source := s.dashboard.sources["host"]
	if source == nil || source.collecting == 0 || source.cancel == nil || source.session.conn == nil {
		t.Fatalf("expected active dashboard collector before minimize: %+v", source)
	}
	connBefore := source.session.conn

	// 窗口最小化后应立刻停止后台采集协程，但保留 SSH 连接以便恢复时零延迟续采。
	s.SetWindowMinimized(true)
	if source.collecting != 0 || source.cancel != nil {
		t.Fatalf("expected collector paused while minimized: collecting=%d cancel=%v", source.collecting, source.cancel != nil)
	}
	if source.session.conn != connBefore {
		t.Fatal("expected SSH connection to stay open across minimize")
	}
	if s.dashboard.visible.Load() {
		t.Fatal("expected dashboard.visible false while minimized")
	}

	// 窗口恢复后自动重新拉起采集器。
	s.SetWindowMinimized(false)
	if source.collecting == 0 || source.cancel == nil {
		t.Fatalf("expected collector resumed after restore: collecting=%d cancel=%v", source.collecting, source.cancel != nil)
	}

	// 隐藏到托盘后同样暂停采集。
	shown := false
	s.windowVisible = func() bool { return shown }
	s.NoteHiddenToTray()
	if source.collecting != 0 || source.cancel != nil {
		t.Fatalf("expected collector paused while hidden to tray")
	}

	// 清理上下文，避免测试退出时后台协程残留。
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_ = ctx
	s.closeDashboardSource(source)
}
