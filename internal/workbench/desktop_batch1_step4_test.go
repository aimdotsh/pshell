// Created for pshell in 2026 under the Apache License, Version 2.0.

package workbench

import (
	"fmt"
	"testing"

	"github.com/vivaui/viva/gfx"

	"pshell/internal/desktop"
)

type stubRemotePuller struct {
	*pictureOnly
	announced      bool
	hasText        bool
	hasFiles       bool
	version        uint64
	pulledTextVer  []uint64
	pulledFilesVer []uint64
}

func (s *stubRemotePuller) ClipboardAnnouncement() (hasText, hasFiles bool, version uint64, ok bool) {
	if !s.announced {
		return false, false, 0, false
	}
	s.announced = false
	return s.hasText, s.hasFiles, s.version, true
}

func (s *stubRemotePuller) PullRemoteClipboardText(version uint64) error {
	s.pulledTextVer = append(s.pulledTextVer, version)
	return nil
}

func (s *stubRemotePuller) PullRemoteClipboardFiles(_ bool, version uint64) error {
	s.pulledFilesVer = append(s.pulledFilesVer, version)
	return nil
}

func (s *stubRemotePuller) RemoteClipboardWithGeneration() (string, uint64, bool) {
	return "", 0, false
}

func (s *stubRemotePuller) RemoteFilesWithGeneration() (desktop.ReceivedFiles, uint64, bool) {
	return desktop.ReceivedFiles{}, 0, false
}

func (s *stubRemotePuller) RemoteFileListWithGeneration() (desktop.ClipboardFileList, uint64, bool) {
	return desktop.ClipboardFileList{}, 0, false
}

// 验证「接收 RDP 文件前先确认」设置：
// 1. 可在设置页切换并持久化保存；
// 2. 开启后，即便主机已勾选 ClipboardAllow（远程复制文本自动免问接收），每次从远程 RDP 复制文件时依然强制弹窗确认，点击允许后才拉取文件，且下一次远程复制文件继续要求确认。
func TestRDPConfirmFilesRequiresApprovalEvenWhenHostClipboardIsGranted(t *testing.T) {
	remote := &stubRemotePuller{pictureOnly: newPictureOnly()}
	state, session := openedDesktopSession(t, Host{
		Label:          "WinFiles",
		Address:        "rdp.example.com",
		Protocol:       protocolRDP,
		Clipboard:      true,
		ClipboardAllow: true,
	}, remote)
	session.desk.files.remote = &crossHostPromiseReceiver{pictureOnly: remote.pictureOnly}

	// 通过设置开关开启「接收 RDP 文件前先确认」并校验快照持久化
	state.activeSection = sectionSettings
	state.Click(hitSettingsRDPConfirmFiles)
	if !state.rdpConfirmFiles || !state.snapshot().RDPConfirmFiles {
		t.Fatal("clicking hitSettingsRDPConfirmFiles did not enable and persist rdpConfirmFiles")
	}
	state.activeSection = sectionTerminal

	// 1. 远程复制文本：由于 ClipboardAllow=true，直接自动放行拉取，不弹窗
	remote.announced, remote.hasText, remote.hasFiles, remote.version = true, true, false, 10
	state.pumpClipboardAnnouncement(session.desk, remote)
	if state.modal == modalDesktopClipboard || len(remote.pulledTextVer) != 1 || remote.pulledTextVer[0] != 10 {
		t.Fatalf("remote text with ClipboardAllow should auto-pull without prompt: modal=%v pulled=%v", state.modal, remote.pulledTextVer)
	}

	// 2. 远程第一次复制文件：因为 rdpConfirmFiles=true，必须拦截弹窗，绝不自动拉取！
	remote.announced, remote.hasText, remote.hasFiles, remote.version = true, false, true, 11
	state.pumpClipboardAnnouncement(session.desk, remote)
	if state.modal != modalDesktopClipboard || len(remote.pulledFilesVer) != 0 {
		t.Fatalf("remote files #1 should wait for confirmation: modal=%v pulled=%v", state.modal, remote.pulledFilesVer)
	}
	prompt := state.currentDesktopClipboard()
	if prompt == nil {
		t.Fatal("missing clipboard confirmation prompt")
	}
	state.Click(hitDesktopClipboardAllowFor.At(int(prompt.id)))
	if len(remote.pulledFilesVer) != 1 || remote.pulledFilesVer[0] != 11 {
		t.Fatalf("after approving file receive #1, pulledFilesVer = %v, want [11]", remote.pulledFilesVer)
	}

	// 3. 远程第二次复制文件：必须再次弹窗确认！
	remote.announced, remote.hasText, remote.hasFiles, remote.version = true, false, true, 12
	state.pumpClipboardAnnouncement(session.desk, remote)
	if state.modal != modalDesktopClipboard || len(remote.pulledFilesVer) != 1 {
		t.Fatalf("remote files #2 should still require confirmation: modal=%v pulled=%v", state.modal, remote.pulledFilesVer)
	}
}

// 验证远程桌面顶栏键盘归属显式指示：
// 宽窗口（>=900）显示「键盘：远程桌面」/「键盘：pshell」，窄窗口（<900）自动收缩为紧凑图标按钮。
func TestDesktopKeyboardSwitchNamesOwnerAndCompactsOnNarrowBar(t *testing.T) {
	state, session := openedDesktopSession(t, Host{
		Label:    "WinDesk",
		Address:  "rdp.example.com",
		Protocol: protocolRDP,
	}, newPictureOnly())
	m := state.messages.Desktop
	captureID := state.paneIdentity(session, hitDesktopCapture)

	wide := gfx.Size{Width: 1200, Height: 800}
	paintAtSize := func(sz gfx.Size) *gfx.Canvas {
		var c gfx.Canvas
		c.SetPixelScale(1)
		state.Resize(sz)
		c.BeginFrame()
		state.Paint(&c, sz)
		c.EndFrame()
		return &c
	}
	canvas := paintAtSize(wide)

	hit, ok := hitByID(canvas, captureID)
	if !ok {
		t.Fatal("missing keyboard capture button on wide desktop bar")
	}
	if hit.Label != m.CaptureOwnerDesktop || hit.Bounds.Width <= barToolSize {
		t.Fatalf("wide captured switch = label %q width %v, want %q wider than %v", hit.Label, hit.Bounds.Width, m.CaptureOwnerDesktop, barToolSize)
	}

	// 点击切换为留在 pshell
	state.Click(captureID)
	if !session.desk.released {
		t.Fatal("clicking keyboard switch did not release keyboard to pshell")
	}
	canvas = paintAtSize(wide)
	hit, ok = hitByID(canvas, captureID)
	if !ok || hit.Label != m.CaptureOwnerPshell {
		t.Fatalf("wide released switch = %q (ok=%v), want %q", hit.Label, ok, m.CaptureOwnerPshell)
	}

	// 窄窗口（< 900）收缩为紧凑方形图标
	narrow := gfx.Size{Width: 780, Height: 800}
	canvas = paintAtSize(narrow)
	hit, ok = hitByID(canvas, captureID)
	if !ok || hit.Bounds.Width != barToolSize || hit.Label != fmt.Sprintf(m.TipRelease, desktopEscapeChord) {
		t.Fatalf("narrow released switch = bounds %+v label %q, want %v square with tip label", hit.Bounds, hit.Label, barToolSize)
	}
}
