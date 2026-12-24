package workbench

import (
	"github.com/vivaui/viva/gfx"
	"pshell/internal/desktop"
)

// RDPCapsLockEnabled scopes the Mac keyboard binding to the focused RDP
// picture. A separate panel, prompt or local field must never trigger it.
func (state *State) RDPCapsLockEnabled(target gfx.ID) bool {
	if !state.rdpCapsLockShift || state.closed || state.appAccessBlocked() ||
		state.tabMenu.open || state.ClosingSSHLogs() || !state.desktopHoldsTheKeyboard() {
		return false
	}
	session, view := state.focusedDesktop(target)
	return view != nil && session.ID == state.activeSessionID && session.host.Protocol == protocolRDP
}

// RDPCapsLock rechecks focus at delivery, after any intervening UI change.
func (state *State) RDPCapsLock(target gfx.ID) {
	if state.RDPCapsLockEnabled(target) {
		_, view := state.focusedDesktop(target)
		view.tapInputShift()
	}
}

// The remote IME decides what a bare Shift does. Never combine it with
// another key or interrupt a physical Shift the user is holding.
func (view *desktopView) tapInputShift() {
	if view.ended || len(view.held) != 0 || view.buttons != 0 {
		return
	}
	view.cancelOTPFill()
	view.tap(nil, desktop.KeyEvent{Key: desktop.KeyShift})
}
