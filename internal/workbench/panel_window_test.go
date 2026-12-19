package workbench

import (
	"errors"
	"testing"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
)

func TestDetachedHistoryInsertsAndDocks(t *testing.T) {
	withRemoteWindowApplication(t, func(application *app.Application, host *remoteWindowHost) {
		h := pickerWorld(t)
		s := h.state
		s.options.OpenContentWindow = application.OpenContentWindow
		s.openHistory(&s.sessions[0])
		s.Click(hitHistoryPin)
		size := gfx.Size{Width: 1400, Height: 900}
		s.Paint(&gfx.Canvas{}, size)
		before := s.baseWorkspacePixelBounds(size)
		s.detachPanel(historyPanel)
		s.detachPanel(historyPanel)
		if len(host.windows) != 1 || s.baseWorkspacePixelBounds(size).Width <= before.Width {
			t.Fatal("did not release sidebar")
		}
		driver := nativeWindowDriver(t, host.windows[0].config)
		n := len(h.shell.input)
		driverClick(t, driver, driverHit(t, driver, "docker ps", gfx.RoleButton))
		if got := string(h.shell.input[n:]); got != "docker ps" {
			t.Fatalf("inserted %q", got)
		}
		driverClick(t, driver, driverHit(t, driver, s.messages.Tools.PanelDock, gfx.RoleButton))
		if s.panels[historyPanel] != nil || !host.windows[0].done || !s.history.pinned || s.baseWorkspacePixelBounds(size) != before {
			t.Fatal("dock failed")
		}
	})
}

func TestDetachedMonitorReturnsOnWindowClose(t *testing.T) {
	withRemoteWindowApplication(t, func(application *app.Application, host *remoteWindowHost) {
		s, _, _, _ := liveSession(t)
		s.options.OpenContentWindow = application.OpenContentWindow
		size := gfx.Size{Width: 1400, Height: 900}
		s.Paint(&gfx.Canvas{}, size)
		id := s.deck.ActiveWorkspace()
		ctx, _ := s.deck.Context(id)
		ctx.MonitorOpen = true
		if err := s.deck.SetContext(id, ctx); err != nil {
			t.Fatal(err)
		}
		s.detachPanel(monitorPanel)
		if len(host.windows) != 1 || s.independentMonitorReserve(id, size) != 0 || s.monitorDrawer(size) {
			t.Fatal("monitor still docked")
		}
		driver := nativeWindowDriver(t, host.windows[0].config)
		driverHit(t, driver, s.messages.Tools.PanelDock, gfx.RoleButton)
		host.windows[0].Close()
		if s.panels[monitorPanel] != nil || s.independentMonitorReserve(id, size) <= 0 {
			t.Fatal("monitor was not restored")
		}
		s.options.OpenContentWindow = func(app.Config, *gfx.Canvas) (*app.ContentWindow, error) { return nil, errors.New("unsupported") }
		s.detachPanel(monitorPanel)
		if s.panels[monitorPanel] != nil || !s.monitorShown(id) {
			t.Fatal("lost panel on failure")
		}
	})
}
