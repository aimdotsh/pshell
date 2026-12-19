package workbench

import (
	"fmt"
	"sync/atomic"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/components"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
)

type panelKind uint8

const (
	historyPanel panelKind = iota
	monitorPanel
	panelCount
)

var panelPageID atomic.Uint64

// Both pages share the owner's view model, never a second SSH session, command
// database or sampling worker. Only one page at a time declares each view.
type panelWindow struct {
	owner   *State
	kind    panelKind
	window  *app.ContentWindow
	page    *ui.Page
	session uint32
	bounds  gfx.Rect
	closed  bool
}

func (s *State) panelButton(c ui.C, kind panelKind) {
	if s.options.OpenContentWindow == nil {
		return
	}
	label, icon := s.messages.Tools.PanelDetach, uint8(iconPaneMaximize)
	if s.panels[kind] != nil {
		label, icon = s.messages.Tools.PanelDock, iconPin
	}
	if ui.Button(c, label).Icon(lucideIcons[icon]).IconOnly().Ghost().Size(24, 24).Clicked() {
		c.After(func() {
			if s.panels[kind] != nil {
				s.dockPanel(kind)
			} else {
				s.detachPanel(kind)
			}
		})
	}
}

func (s *State) detachPanel(kind panelKind) {
	if s.closed || s.appLocked() || s.options.OpenContentWindow == nil || s.modal != modalNone || kind >= panelCount {
		return
	}
	if w := s.panels[kind]; w != nil {
		if w.window != nil {
			w.window.Show()
		}
		return
	}
	if !s.panelOpen(kind) {
		return
	}
	title := s.messages.History.Title
	if kind == monitorPanel {
		title = s.messages.Monitor.Title
	}
	w := &panelWindow{owner: s, kind: kind}
	w.page = ui.NewPage(ui.PageConfig{Tree: &tree, Root: fmt.Sprintf("panel-window-%d", panelPageID.Add(1)), Theme: &s.theme, EditMenu: &s.editMenu, View: w.view})
	cfg := ui.Configure(w.page, app.Config{Title: title + " · pshell", Icon: AppIcon(), Tree: &tree, Width: 470, Height: 740, MinWidth: 360, MinHeight: 300, OnClosed: w.dispose, OnKey: w.key})
	cfg.Paint = w.paint
	if kind == historyPanel {
		cfg.OnScroll = w.historyWheel
	}
	s.panels[kind] = w
	win, err := s.options.OpenContentWindow(zoomChildWindow(cfg, func() *State { return s }), nil)
	if err != nil || win == nil {
		w.dispose()
		if err != nil {
			s.fileNotices.show(title, err.Error(), components.ToastError)
		}
		return
	}
	w.window = win
	if win.Closed() || w.closed {
		w.dispose()
		return
	}
	if kind == monitorPanel {
		s.monitorMenu = false
		s.monitorResizing = false
		s.monitorRect = gfx.Rect{}
	}
	s.fitTerminals()
	s.invalidateWindow()
}

func (s *State) panelOpen(kind panelKind) bool {
	if kind == historyPanel {
		return s.history.pinned
	}
	return s.monitorShown(s.deck.ActiveWorkspace())
}

func (s *State) dockPanel(kind panelKind) {
	if w := s.panels[kind]; w != nil {
		w.dispose()
		if w.window != nil {
			w.window.Close()
		}
	}
}
func (w *panelWindow) dispose() {
	if w.closed {
		return
	}
	w.closed = true
	s := w.owner
	if s.panels[w.kind] != w {
		return
	}
	s.panels[w.kind] = nil
	if s.closed {
		return
	}
	if w.kind == monitorPanel {
		s.monitorMenu = false
		s.monitorRect = gfx.Rect{}
		s.reconcileAIPanelWithMonitor(s.viewport)
	}
	s.fitTerminals()
	s.invalidateWindow()
}

func (s *State) syncPanelWindows() {
	for kind, w := range s.panels {
		if w == nil || w.window == nil {
			continue
		}
		if w.window.Closed() {
			w.dispose()
			continue
		}
		if !s.panelOpen(panelKind(kind)) {
			s.dockPanel(panelKind(kind))
			continue
		}
		w.window.Invalidate()
	}
}

func (w *panelWindow) ready() bool {
	s := w.owner
	return !w.closed && !s.closed && !s.appLocked() && s.modal == modalNone && s.terminalPage() && s.panelOpen(w.kind) && s.contextSession() != nil
}

func (w *panelWindow) view(c ui.C) {
	s := w.owner
	b := c.Bounds()
	w.bounds = b
	ui.Column(c).Fill().Background(s.pal.workspace).Children(func() {
		if !w.ready() {
			ui.Text(c, s.messages.History.StatusNotConnected).MarginTop(24).TextCenter()
			return
		}
		if w.kind == monitorPanel {
			s.declareMonitorContent(c, b.Width, b.Height)
		} else {
			s.declareHistoryAt(c, b)
		}
	})
}
func (w *panelWindow) paint(canvas *gfx.Canvas, size gfx.Size) {
	s := w.owner
	if w.closed || s.closed || s.appLocked() {
		return
	}
	if id, ok := canvas.ClickTarget(); ok && w.ready() && w.session == s.activeSessionID {
		session := w.session
		canvas.AfterPaint(func() {
			if !w.ready() || s.activeSessionID != session {
				return
			}
			if w.kind == monitorPanel {
				s.clickMonitor(id)
			} else if _, ok := id.In(hitHistoryItems); ok {
				s.clickHistory(id)
			}
			s.invalidateWindow()
		})
	}
	w.session = 0
	if w.ready() {
		w.session = s.activeSessionID
	}
	w.page.Paint(canvas, size)
}

func (w *panelWindow) key(e gfx.KeyEvent) gfx.EventResult {
	if !w.ready() || w.session != w.owner.activeSessionID {
		return gfx.EventResult{Handled: true}
	}
	if e.Release {
		return gfx.EventResult{}
	}
	if e.Key == gfx.KeyEscape && !e.Repeat && (w.kind == historyPanel || !w.owner.monitorMenu) {
		w.owner.dockPanel(w.kind)
		return gfx.EventResult{Handled: true}
	}
	if w.kind == historyPanel {
		result, _ := w.owner.historyKey(e)
		if result.Handled {
			w.owner.invalidateWindow()
		}
		return result
	}
	result, _ := w.owner.monitorKey(e)
	return result
}

func (w *panelWindow) historyWheel(e gfx.ScrollEvent) gfx.EventResult {
	if w.ready() && w.session == w.owner.activeSessionID {
		if e.DeltaY > 0 {
			w.owner.moveHistorySelection(1)
		} else if e.DeltaY < 0 {
			w.owner.moveHistorySelection(-1)
		}
	}
	return gfx.EventResult{Handled: true, Repaint: true}
}
