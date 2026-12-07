// Modified for pshell in 2026 under the Apache License, Version 2.0.

package workbench

import (
	"fmt"

	"github.com/vivaui/viva/components"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
)

// A remote desktop's clipboard may carry data in both directions, and the host
// switch that allows sharing is a standing preference, not a decision about a
// particular transfer. Crossing that boundary without the user seeing it first
// is the audit finding H-CLIP-1: once sharing was on, a session could send the
// local clipboard out on its own, and a remote copy could replace the local
// clipboard. So every transfer that the user did not start by pasting or
// dropping something asks first. The host switch still says whether sharing is
// allowed at all and is still saved with the host; it is not the answer to this
// question, and neither is the protocol's own acknowledgement.
//
// A paste or a file drop is the user asking for that transfer, so it needs no
// separate question. Only the transfers a session starts by itself (a changed
// local clipboard offered on a click, a remote clipboard arriving) are deferred
// here until the user allows them.

type desktopClipboardDirection uint8

const (
	desktopClipboardOut desktopClipboardDirection = iota
	desktopClipboardIn
)

type desktopClipboardKind uint8

const (
	desktopClipboardText desktopClipboardKind = iota
	desktopClipboardImage
	desktopClipboardFiles
)

// desktopClipboardPrompt is one cross-boundary transfer waiting for the user's
// answer. approve runs only when the user allows it; decline runs when the user
// cancels, closes or dismisses the dialog, so a refusal can record what it
// refused and keep an automatic offer from asking again and again.
type desktopClipboardPrompt struct {
	pending     bool
	direction   desktopClipboardDirection
	kind        desktopClipboardKind
	description string
	preview     string
	approve     func()
	decline     func()
}

// askDesktopClipboard shows a transfer for the user to allow or cancel. Only one
// question is asked at a time: while it is open, another transfer is held back
// (the pending flag also keeps a click from queuing the same transfer over and
// over).
func (state *State) askDesktopClipboard(prompt desktopClipboardPrompt) {
	if state.desktopClipboard.pending {
		return
	}
	prompt.pending = true
	state.desktopClipboard = prompt
	state.showNextPrompt()
}

// clickDesktopClipboard answers the pending transfer. Allow applies it; cancel,
// close and dismiss refuse it. Silence never means allow.
func (state *State) clickDesktopClipboard(id gfx.ID) {
	prompt := state.desktopClipboard
	if !prompt.pending {
		return
	}
	var run func()
	switch id {
	case hitClipboardAllow:
		run = prompt.approve
	case hitClipboardCancel, hitClipboardClose, hitClipboardDismiss:
		run = prompt.decline
		state.status = state.messages.ClipboardTransferBlocked
	default:
		return
	}
	// Clear the question before closing it, so the request cannot be shown or
	// answered twice.
	state.desktopClipboard = desktopClipboardPrompt{}
	state.closeModal()
	if run != nil {
		run()
	}
	state.showNextPrompt()
}

// desktopViewAddress names the session a view belongs to, for the dialog. A
// view a test made on its own has no session, and the generic label is used.
func (state *State) desktopViewAddress(view *desktopView) string {
	for index := range state.sessions {
		if state.sessions[index].desk == view {
			return state.sessions[index].Address
		}
	}
	for _, source := range state.dashboard.sources {
		if source.session.desk == view {
			return source.session.Address
		}
	}
	return ""
}

// desktopClipboardDescription describes a transfer for its dialog.
func (state *State) desktopClipboardDescription(direction desktopClipboardDirection, kind desktopClipboardKind, address string, count int) string {
	if address == "" {
		address = state.messages.ClipboardRemoteLabel
	}
	m := state.messages
	switch direction {
	case desktopClipboardOut:
		switch kind {
		case desktopClipboardImage:
			return fmt.Sprintf(m.ClipboardTransferOutImageFmt, address)
		case desktopClipboardFiles:
			return fmt.Sprintf(m.ClipboardTransferOutFilesFmt, count, address)
		default:
			return fmt.Sprintf(m.ClipboardTransferOutTextFmt, address)
		}
	case desktopClipboardIn:
		switch kind {
		case desktopClipboardImage:
			return fmt.Sprintf(m.ClipboardTransferInImageFmt, address)
		case desktopClipboardFiles:
			return fmt.Sprintf(m.ClipboardTransferInFilesFmt, address, count)
		default:
			return fmt.Sprintf(m.ClipboardTransferInTextFmt, address)
		}
	}
	return ""
}

// declareDesktopClipboardDialog draws the confirmation. It offers only one
// answer besides cancel: a standing grant would let later transfers cross
// without being seen, which is what this dialog exists to prevent.
func (state *State) declareDesktopClipboardDialog(c ui.C) {
	messages, palette := state.messages, state.pal
	viewport := dialogViewport(c)
	height := dialogContentHeight(c.Canvas(), *c.Theme(), viewport, 560, state.desktopClipboard.description, 66) // the preview box
	dialog := ui.Dialog(c, ui.DialogSpec{
		Title: messages.ClipboardTransferTitle, Description: state.desktopClipboard.description,
		Width: 560, Height: height, Layer: dialogLayer,
		Scope: dialogScope, DismissID: hitClipboardDismiss, CloseID: hitClipboardClose, InitialFocusID: hitClipboardCancel,
	})
	if state.desktopClipboard.preview != "" {
		dialog.Body(func() {
			ui.Column(c).Fill().Children(func() {
				ui.Row(c).Height(58).Shrink(0).Items(ui.Center).PadX(11).MarginSides(8, 0, 0, 0).
					Border(1, palette.line).Background(palette.surface).Radius(radius.control).Children(func() {
					ui.Text(c, state.desktopClipboard.preview).FontSize(metrics.FontSizeS).Color(palette.text)
				})
			})
		})
	}
	dialog.Footer(func() {
		state.dialogActionFooter(c,
			components.ButtonAction{ID: hitClipboardCancel, Label: messages.Cancel, Variant: components.ButtonSecondary},
			components.ButtonAction{ID: hitClipboardAllow, Label: messages.ClipboardAllowOnce},
		)
	})
}
