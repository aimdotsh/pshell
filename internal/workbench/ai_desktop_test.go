// Copyright 2026 pshell contributors
// SPDX-License-Identifier: Apache-2.0

package workbench

import (
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"pshell/internal/ai/agent"
	"pshell/internal/ai/llm"
	"pshell/internal/ai/risk"
	"pshell/internal/ai/store"
	"pshell/internal/ai/tools"
	"pshell/internal/desktop"
	"pshell/internal/sshconn"
)

// capturableDesktop 模拟支持完整帧捕获、鼠标与键盘事件记录的远程 Windows RDP 会话。
type capturableDesktop struct {
	*followingDesktop
	recMu sync.Mutex
	keys  []desktop.KeyEvent
	texts []string
	clips []string
}

var _ desktop.ScreenCapturer = (*capturableDesktop)(nil)

func newCapturableDesktop(width, height int) *capturableDesktop {
	return &capturableDesktop{
		followingDesktop: newFollowingDesktop(width, height, false),
	}
}

func (c *capturableDesktop) CaptureScreen() (int, int, []byte, error) {
	w, h := c.Size()
	bgra := make([]byte, w*h*4)
	for i := 0; i < len(bgra); i += 4 {
		bgra[i], bgra[i+1], bgra[i+2], bgra[i+3] = 48, 32, 24, 255
	}
	return w, h, bgra, nil
}

func (c *capturableDesktop) SendKey(ev desktop.KeyEvent) error {
	c.recMu.Lock()
	c.keys = append(c.keys, ev)
	c.recMu.Unlock()
	return nil
}

func (c *capturableDesktop) SendText(s string) error {
	c.recMu.Lock()
	c.texts = append(c.texts, s)
	c.recMu.Unlock()
	return nil
}

func (c *capturableDesktop) SetClipboard(s string) error {
	c.recMu.Lock()
	c.clips = append(c.clips, s)
	c.recMu.Unlock()
	return nil
}

func TestAIAskOnRemoteDesktopOffersEscalationInsteadOfCapture(t *testing.T) {
	var request llm.Request
	model := &scriptedModel{turn: func(_ int, req llm.Request) []llm.Event {
		request = req
		return toolTurn(tools.NameRequestAgentMode, `{"reason":"Inspecting the live desktop requires Agent mode"}`)
	}}
	_, options := newWorld(t)
	options.Invalidate = func() {}
	options.AIStorePath = filepath.Join(t.TempDir(), "ai.db")
	options.AIProvider = func(store.Provider) llm.Provider { return model }
	state := newTestState(t, options)
	t.Cleanup(state.Close)
	withModel(t, state)
	state.ai.settings.contextLines = 8

	view := newDesktopView(newCapturableDesktop(800, 600), false)
	view.present()
	state.sessions = append(state.sessions, Session{
		ID: 77, Title: "Win-Desktop", phase: sshconn.PhaseConnected,
		host: Host{Protocol: protocolRDP}, term: newTerminal(80, 24), desk: view,
	})
	state.activeSessionID = 77
	state.activeSection = sectionTerminal

	ask(state, "Describe the open window on the remote desktop", agent.ModeAsk)
	pumpUntil(t, state, "Agent mode request", func() bool {
		return len(state.ai.approvals) == 1 && state.ai.run == nil
	})
	if state.ai.mode != agent.ModeAsk || !state.ai.approvals[0].escalation {
		t.Fatal("Ask must request the user's approval before switching to Agent")
	}
	if !strings.Contains(request.System, "[graphical remote desktop (RDP)]") ||
		!strings.Contains(request.System, "live remote desktop operations (including screenshots) require switching to Agent") {
		t.Fatal("Ask prompt must describe the target and explain how to request Agent mode")
	}
	if strings.Contains(request.System, tools.NameDesktopScreenshot) {
		t.Fatal("Ask system prompt instructed the model to use a desktop screenshot tool")
	}
	hasDesktopContext := false
	for _, msg := range request.Messages {
		if strings.Contains(msg.Text, tools.NameDesktopScreenshot) {
			t.Fatal("Ask session context instructed the model to use a desktop screenshot tool")
		}
		hasDesktopContext = hasDesktopContext || strings.Contains(msg.Text, "[Remote Desktop of Win-Desktop")
	}
	if !hasDesktopContext {
		t.Fatal("Ask lost the desktop session context")
	}
	for _, spec := range request.Tools {
		if spec.Name != tools.NameRequestAgentMode && spec.Name != tools.NameNoteQuery {
			t.Fatalf("Ask offered unexpected tool %q", spec.Name)
		}
	}
}

func TestAIComputerUseEndToEndOnRemoteDesktop(t *testing.T) {
	var seenToolImages int
	var seenSystem string
	model := &scriptedModel{turn: func(index int, request llm.Request) []llm.Event {
		seenSystem = request.System
		switch index {
		case 0:
			return toolTurn("desktop_screenshot", `{}`)
		case 1:
			for _, m := range request.Messages {
				if m.Role == llm.RoleTool && len(m.Images) > 0 {
					seenToolImages += len(m.Images)
				}
			}
			// 在 1280x720 截图像素空间点击正中心 (640, 360)，后端应自动换算到 1920x1080 的 (960, 540)。
			return toolTurn("desktop_mouse", `{"action":"click","x":640,"y":360,"settle_ms":0,"screenshot":true}`)
		case 2:
			return toolTurn("desktop_keyboard", `{"action":"type","text":"hello windows","settle_ms":0,"screenshot":false}`)
		default:
			return textTurn("已完成远程桌面点击与输入")
		}
	}}

	_, options := newWorld(t)
	options.Invalidate = func() {}
	options.AIStorePath = filepath.Join(t.TempDir(), "ai.db")
	options.AIProvider = func(store.Provider) llm.Provider { return model }
	state := newTestState(t, options)
	t.Cleanup(state.Close)
	withModel(t, state)
	state.aiSetAutoUpTo(risk.Medium)
	if !state.aiPut("ai.desktop_ocr", "off") || state.ai.settings.desktopOCR {
		t.Fatal("could not switch to the screenshot mode")
	}

	remote := newCapturableDesktop(1920, 1080)
	deskSession := Session{
		ID:      77,
		Title:   "Win-Desktop",
		Address: "10.20.30.40:3389",
		phase:   sshconn.PhaseConnected,
		host:    Host{Protocol: protocolRDP, Clipboard: true},
		term:    newTerminal(80, 24),
		desk:    newDesktopView(remote, true),
	}
	deskSession.desk.present()
	state.sessions = append(state.sessions, deskSession)
	state.activeSessionID = 77
	state.activeSection = sectionTerminal

	// 验证打开远程桌面标签页时，AI 默认目标自动识别该桌面会话并标记为 Ready + Desktop。
	target := state.aiTarget()
	if target.ID != "77" || !target.Desktop || !target.Ready || target.Protocol != "RDP" {
		t.Fatalf("unexpected desktop aiTarget: %+v", target)
	}

	// 验证点击 AI 面板控件时不会触发远程桌面强抢键盘焦点。
	state.setAIPanelOpen(true)
	state.Click(hitAIInput)
	if state.sessions[len(state.sessions)-1].desk.focusPending {
		t.Fatal("clicking inside AI panel must not set desktop focusPending")
	}

	ask(state, "点击屏幕中心并输入 hello windows", agent.ModeAgent)
	pumpUntil(t, state, "screenshot disclosure approval", func() bool { return len(state.ai.approvals) == 1 })
	if req := state.ai.approvals[0].request; req.Tool != "desktop_screenshot" || req.Session != "77" {
		t.Fatalf("wrong screenshot approval: %+v", req)
	}
	state.aiAnswerApproval(true)
	pumpUntil(t, state, "computer use run finish", func() bool { return state.ai.run == nil })

	if !strings.Contains(seenSystem, "Graphical Remote Desktop (Computer Use) rules:") {
		t.Fatalf("system prompt missing Computer Use instructions: %s", seenSystem)
	}
	if seenToolImages == 0 {
		t.Fatal("model never received screenshot image in RoleTool message")
	}
	for _, message := range state.ai.history {
		if message.Role == llm.RoleTool && len(message.Images) != 0 {
			t.Fatal("screenshot survived its approved request")
		}
	}

	remote.mu.Lock()
	points := append([][2]int(nil), remote.pointer...)
	remote.mu.Unlock()
	if len(points) == 0 {
		t.Fatal("no pointer events delivered to remote desktop")
	}
	lastPt := points[len(points)-1]
	if lastPt[0] < 959 || lastPt[0] > 961 || lastPt[1] < 539 || lastPt[1] > 541 {
		t.Fatalf("expected scaled click near (960, 540), got (%d, %d)", lastPt[0], lastPt[1])
	}

	remote.recMu.Lock()
	typed := append([]string(nil), remote.texts...)
	remote.recMu.Unlock()
	if len(typed) != 1 || typed[0] != "hello windows" {
		t.Fatalf("expected typed text 'hello windows', got %v", typed)
	}
}
