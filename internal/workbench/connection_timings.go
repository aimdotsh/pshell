// Derived from Motty 0.5.18 internal/workbench/connection_timings.go (Apache-2.0).
// Modified for pshell's tab menu and Viva API. No endpoint or raw response text.
package workbench

import (
	"fmt"
	"time"

	"github.com/vivaui/viva/components"
	"github.com/vivaui/viva/ui"
	"pshell/internal/sshconn"
)

var (
	hitTabTimings     = tree.ID(tabMenuHits, "connection-timings")
	hitTimingsClose   = tree.ID(tabMenuHits, "connection-timings-close")
	hitTimingsDismiss = tree.ID(tabMenuHits, "connection-timings-dismiss")
)

type connectionTimer interface {
	ConnectionTimings() []sshconn.ConnectTiming
}

func (state *State) declareConnectionTimings(c ui.C) {
	session, ok := state.sessionByIDPointer(state.timingSession)
	if !ok {
		c.After(state.closeModal)
		return
	}
	source, ok := session.conn.(connectionTimer)
	if !ok {
		c.After(state.closeModal)
		return
	}
	rows := source.ConnectionTimings()
	m := state.language.ConnectionTimings()
	names := [...]string{
		sshconn.ConnectDNS:            "DNS",
		sshconn.ConnectTCP:            "TCP",
		sshconn.ConnectTransport:      m.Transport,
		sshconn.ConnectPreparation:    m.Preparation,
		sshconn.ConnectKeyExchange:    m.KeyExchange,
		sshconn.ConnectAuthentication: m.Authentication,
	}
	statuses := [...]string{
		sshconn.TimingRunning:   m.Running,
		sshconn.TimingCompleted: m.Completed,
		sshconn.TimingFailed:    m.Failed,
		sshconn.TimingCanceled:  m.Canceled,
	}
	viewport := dialogViewport(c)
	bodyHeight := min(float32(260), max(float32(80), viewport.Height-220))
	height := dialogContentHeight(c.Canvas(), *c.Theme(), viewport, 520, m.IncludesPrompts, bodyHeight)
	dialog := ui.Dialog(c, ui.DialogSpec{
		Title:          m.Title,
		Description:    m.IncludesPrompts,
		Width:          520,
		Height:         height,
		Layer:          dialogLayer,
		Scope:          dialogScope,
		DismissID:      hitTimingsDismiss,
		CloseID:        hitTimingsClose,
		InitialFocusID: hitTimingsClose,
	})
	dialog.Body(func() {
		ui.Scroll(c).FillWidth().Height(bodyHeight).Scrollbars().Children(func() {
			for i, row := range rows {
				if i > 0 && row.Stage == sshconn.ConnectTransport {
					ui.Column(c).Height(1).Background(state.pal.line)
				}
				elapsed := row.Elapsed.Round(time.Millisecond).String()
				if row.Elapsed < time.Millisecond {
					elapsed = "<1 ms"
				}
				ui.Text(c, fmt.Sprintf("%s    %s    %s", names[row.Stage], elapsed, statuses[row.State])).LineHeight(26).Color(state.pal.text)
				if row.State == sshconn.TimingRunning {
					c.Canvas().RequestFrameIn(100 * time.Millisecond)
				}
			}
		})
	})
	dialog.Footer(func() {
		state.dialogActionFooter(c, components.ButtonAction{ID: hitTimingsClose, Label: state.messages.LabelWindowClose, Variant: components.ButtonDefault})
	})
}
