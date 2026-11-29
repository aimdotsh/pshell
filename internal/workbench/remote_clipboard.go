// Modified for pshell in 2026 under the Apache License, Version 2.0.

package workbench

import (
	"fmt"
	"strconv"

	"github.com/vivaui/viva/components"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
	"pshell/internal/term"
)

type terminalClipboardPolicy uint8

const (
	terminalClipboardBlock terminalClipboardPolicy = iota
	terminalClipboardAsk
	terminalClipboardAllow
)

const defaultTerminalClipboard = terminalClipboardAsk

// Larger local selections also require confirmation. The terminal parser
// separately caps the decoded size of every OSC 52 request.
const silentClipboardLimit = 64 << 10

func (policy terminalClipboardPolicy) String() string {
	switch policy {
	case terminalClipboardBlock:
		return "block"
	case terminalClipboardAllow:
		return "allow"
	default:
		return "ask"
	}
}

func terminalClipboardPolicyFromString(value string) terminalClipboardPolicy {
	switch value {
	case terminalClipboardBlock.String():
		return terminalClipboardBlock
	case terminalClipboardAsk.String():
		return terminalClipboardAsk
	case terminalClipboardAllow.String():
		return terminalClipboardAllow
	default:
		// Older states and unknown values follow the default.
		return defaultTerminalClipboard
	}
}

type remoteClipboardRequest struct {
	sessionID   uint32
	text        string
	description string
	preview     string
	pending     bool
	allowAlways bool
}

func (state *State) remoteClipboardWrite(sessionID uint32, write term.ClipboardWrite) {
	if state.appAccessBlocked() {
		return
	}
	if state.terminalClipboard == terminalClipboardBlock {
		state.status = state.messages.StatusClipboardBlocked
		return
	}
	session, ok := state.sessionByIDPointer(sessionID)
	if !ok {
		return
	}
	allowAlways := session.host.isLocal() && len(write.Text) <= silentClipboardLimit
	if state.terminalClipboard == terminalClipboardAllow && allowAlways {
		state.setRemoteClipboard(write.Text)
		return
	}
	if state.clipboardRequest.pending {
		return
	}
	state.clipboardRequest = remoteClipboardRequest{
		sessionID:   sessionID,
		text:        write.Text,
		description: fmt.Sprintf(state.messages.ClipboardRequestDescriptionFmt, session.Address),
		preview:     clipboardPreview(write.Text),
		pending:     true,
		allowAlways: allowAlways,
	}
	state.showNextPrompt()
}

func (state *State) setRemoteClipboard(text string) {
	if err := state.options.SetClipboardText(text); err != nil {
		state.status = fmt.Sprintf(state.messages.StatusClipboardFailedFmt, err)
		return
	}
	state.status = state.messages.StatusClipboardCopied
}

func (state *State) clickRemoteClipboard(id gfx.ID) {
	request := state.clipboardRequest
	if !request.pending {
		return
	}
	switch id {
	case hitClipboardAllow:
		state.setRemoteClipboard(request.text)
	case hitClipboardAlways:
		if !request.allowAlways {
			return
		}
		state.terminalClipboard = terminalClipboardAllow
		state.save()
		state.setRemoteClipboard(request.text)
	case hitClipboardDismiss, hitClipboardClose, hitClipboardCancel:
		state.status = state.messages.StatusClipboardBlocked
	default:
		return
	}
	state.closeModal()
	state.showNextPrompt()
}

func clipboardPreview(text string) string {
	const maxPreviewRunes = 160
	runes := 0
	for i := range text {
		if runes == maxPreviewRunes {
			return strconv.QuoteToGraphic(text[:i] + "…")
		}
		runes++
	}
	return strconv.QuoteToGraphic(text)
}

func (state *State) declareRemoteClipboardDialog(c ui.C) {
	messages, palette := state.messages, state.pal
	viewport := dialogViewport(c)
	height := dialogContentHeight(c.Canvas(), *c.Theme(), viewport, 560, state.clipboardRequest.description, 66) // the preview box
	dialog := ui.Dialog(c, ui.DialogSpec{
		Title: messages.ClipboardRequestTitle, Description: state.clipboardRequest.description,
		Width: 560, Height: height, Layer: dialogLayer,
		Scope: dialogScope, DismissID: hitClipboardDismiss, CloseID: hitClipboardClose, InitialFocusID: hitClipboardCancel,
	})
	dialog.Body(func() {
		// The text the program wants to copy, in a box of its own.
		ui.Column(c).Fill().Children(func() {
			ui.Row(c).Height(58).Shrink(0).Items(ui.Center).PadX(11).MarginSides(8, 0, 0, 0).
				Border(1, palette.line).Background(palette.surface).Radius(radius.control).Children(func() {
				ui.Text(c, state.clipboardRequest.preview).FontSize(metrics.FontSizeS).Color(palette.text)
			})
		})
	})
	dialog.Footer(func() {
		actions := []components.ButtonAction{{ID: hitClipboardCancel, Label: messages.Cancel, Variant: components.ButtonSecondary}}
		if state.clipboardRequest.allowAlways {
			actions = append(actions, components.ButtonAction{ID: hitClipboardAlways, Label: messages.ClipboardAlwaysAllow, Variant: components.ButtonOutline})
		}
		state.dialogActionFooter(c, append(actions, components.ButtonAction{ID: hitClipboardAllow, Label: messages.ClipboardAllowOnce})...)
	})
}
