// Created for pshell in 2026 under the Apache License, Version 2.0.

package workbench

import (
	"testing"
	"time"

	"github.com/vivaui/viva/gfx"
)

// TestAIPanelOnRDPDesktopAndPerTab 验证：
//  1. 在宽窗口下的 RDP 远程桌面标签页打开/关闭 AI 助手时，面板始终以浮层（aiPanelDrawer）覆盖显示，
//     桌面画面区域尺寸 1 像素不变，且越过防抖周期后向远端发送的 Resize 请求数为 0；
//  2. 不同标签页以及主机列表等分区页的 AI 助手可见性彼此独立隔离。
func TestAIPanelOnRDPDesktopAndPerTab(t *testing.T) {
	t.Run("rdp_panel_overlays_without_resize", func(t *testing.T) {
		size := gfx.Size{Width: 1440, Height: 900}
		state, session, server, _, screen := followState(t, 1, true, size)
		defer func() { _ = server.Close() }()

		screen.paint(size, 0)
		initialW, initialH := session.desk.area.Width, session.desk.area.Height

		// 在 RDP 桌面上打开 AI 助手：必须走浮层 Drawer，不缩小桌面窗格
		state.setAIPanelOpen(true)
		screen.paint(size, 10*time.Millisecond)
		if state.ai.panel.mode != aiPanelDrawer {
			t.Fatalf("AI panel mode on RDP desktop = %v, want aiPanelDrawer (%v)", state.ai.panel.mode, aiPanelDrawer)
		}
		if session.desk.area.Width != initialW || session.desk.area.Height != initialH {
			t.Fatalf("desktop area changed on open: got %.0fx%.0f, want %.0fx%.0f", session.desk.area.Width, session.desk.area.Height, initialW, initialH)
		}

		// 推进超过 desktopResizeDelay，确认零 Resize 请求
		screen.paint(size, 10*time.Millisecond+desktopResizeDelay+time.Millisecond)
		if got := server.asked(); len(got) != 0 {
			t.Fatalf("opening AI panel triggered RDP resizes: %+v", got)
		}

		// 关闭 AI 助手同样保持桌面尺寸不变且零 Resize 请求
		state.setAIPanelOpen(false)
		screen.paint(size, 500*time.Millisecond)
		screen.paint(size, 500*time.Millisecond+desktopResizeDelay+time.Millisecond)
		if got := server.asked(); len(got) != 0 {
			t.Fatalf("closing AI panel triggered RDP resizes: %+v", got)
		}
	})

	t.Run("ai_panel_open_state_isolated_per_tab_and_section", func(t *testing.T) {
		_, options := newWorld(t)
		state := newTestState(t, options)
		size := gfx.Size{Width: 1440, Height: 900}
		state.Resize(size)

		tab1, _, err := state.deck.Create("Tab 1")
		if err != nil {
			t.Fatalf("Create tab1: %v", err)
		}
		tab2, _, err := state.deck.Create("Tab 2")
		if err != nil {
			t.Fatalf("Create tab2: %v", err)
		}
		state.deck.ActivateWorkspace(tab1)
		state.setActiveSection(sectionTerminal)

		// 仅在 Tab 1 打开 AI 助手
		state.setAIPanelOpen(true)
		if !state.aiPanelVisible() {
			t.Fatal("expected AI panel open on tab1")
		}
		if state.aiReserve(tab1, size) == 0 || state.aiReserve(tab2, size) != 0 {
			t.Fatal("only tab1 with its assistant open should reserve dock space")
		}

		// 切换到 Tab 2：AI 助手在 Tab 2 应保持关闭
		state.deck.ActivateWorkspace(tab2)
		if state.aiPanelVisible() {
			t.Fatal("expected AI panel closed on tab2")
		}

		// 在 Tab 2 打开再关闭，不应影响 Tab 1
		state.setAIPanelOpen(true)
		if !state.aiPanelVisible() {
			t.Fatal("expected AI panel open on tab2 after toggle")
		}
		state.setAIPanelOpen(false)
		if state.aiPanelVisible() {
			t.Fatal("expected AI panel closed on tab2 after close")
		}

		state.deck.ActivateWorkspace(tab1)
		if !state.aiPanelVisible() {
			t.Fatal("expected AI panel to remain open on tab1")
		}

		// 切换到主机列表页独立开关 AI 助手，不影响 Tab 1 / Tab 2
		state.setActiveSection(sectionHosts)
		if state.aiPanelVisible() {
			t.Fatal("expected Hosts section AI panel initially closed")
		}
		state.setAIPanelOpen(true)
		if !state.aiPanelVisible() {
			t.Fatal("expected Hosts section AI panel open")
		}
		state.setAIPanelOpen(false)
		state.setActiveSection(sectionTerminal)
		if !state.aiPanelVisible() {
			t.Fatal("closing Hosts section AI panel should not close tab1 AI panel")
		}
	})
}
