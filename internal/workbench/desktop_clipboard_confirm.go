// Modified for pshell in 2026 under the Apache License, Version 2.0.

package workbench

import (
	"fmt"

	"github.com/vivaui/viva/components"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
	"pshell/internal/desktop"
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
// local clipboard offered on a click, a remote clipboard announced by a backend
// that waits to be asked) are deferred here until the user allows them.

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

// maxDesktopClipboardPrompts bounds the questions one window keeps. A newer
// transfer for a session replaces that session's waiting question; on overflow
// the oldest question is dropped. Each removed question runs its cleanup, so a
// refused or replaced transfer releases whatever it held.
const maxDesktopClipboardPrompts = 4

// desktopClipboardPrompt is one cross-boundary transfer waiting for the user's
// answer. It is bound to the session and to that session's sharing version, so
// switching away, disconnecting or toggling sharing can revoke it.
//
// approve runs only when the user allows it. decline runs when the user refuses
// it (cancel, close, dismiss). cleanup runs whenever the question goes away for
// any reason, so a replaced or expired transfer can release data.
type desktopClipboardPrompt struct {
	// id names this question, so the dialog's controls act on the question they
	// were painted for and not on whichever one replaced it.
	id           uint64
	sessionID    uint32
	shareVersion uint64
	direction    desktopClipboardDirection
	kind         desktopClipboardKind
	description  string
	preview      string
	approve      func()
	decline      func()
	cleanup      func()
}

type desktopClipboardRemove uint8

const (
	desktopClipboardApprove desktopClipboardRemove = iota // answered yes: no refusal cleanup
	desktopClipboardRefuse                                // answered no
	desktopClipboardDiscard                               // invalidated or replaced
)

// currentDesktopClipboard is the question being shown, or nil.
func (state *State) currentDesktopClipboard() *desktopClipboardPrompt {
	if len(state.desktopClipboard) == 0 {
		return nil
	}
	return &state.desktopClipboard[0]
}

// requiresRDPFileConfirmation 判断当前传输是否因启用了「接收 RDP 文件前先确认」而必须每次单独弹窗确认。
func (state *State) requiresRDPFileConfirmation(prompt *desktopClipboardPrompt) bool {
	if !state.rdpConfirmFiles || prompt == nil ||
		prompt.direction != desktopClipboardIn || prompt.kind != desktopClipboardFiles {
		return false
	}
	if prompt.sessionID == 0 {
		return false
	}
	session, ok := state.sessionByIDPointer(prompt.sessionID)
	return ok && session.host.Protocol == protocolRDP
}

// askDesktopClipboard queues a transfer for the user. A newer transfer for the
// same session replaces the earlier one (latest wins), and the queue is bounded;
// both removals run the replaced question's cleanup.
//
// A grant the user gave from an earlier dialog skips the question for that
// session or host. The grant is never inferred: only clicking one of the allow
// controls sets it, and a host that never got one still asks every time.
func (state *State) askDesktopClipboard(prompt desktopClipboardPrompt) {
	if prompt.sessionID != 0 && !state.requiresRDPFileConfirmation(&prompt) {
		if session, ok := state.sessionByIDPointer(prompt.sessionID); ok &&
			session.desk != nil && session.desk.desktopClipboardGranted() {
			if prompt.approve != nil {
				prompt.approve()
			}
			return
		}
	}
	state.desktopClipboardSeq++
	prompt.id = state.desktopClipboardSeq
	if prompt.sessionID != 0 {
		state.removeDesktopClipboardSession(prompt.sessionID, desktopClipboardDiscard)
	}
	for len(state.desktopClipboard) >= maxDesktopClipboardPrompts {
		state.removeDesktopClipboardAt(0, desktopClipboardDiscard)
	}
	state.desktopClipboard = append(state.desktopClipboard, prompt)
	state.showNextPrompt()
}

// removeDesktopClipboardAt removes one question and runs the cleanup its removal
// calls for. When it was the question on screen, the modal is closed so the next
// one can be shown.
func (state *State) removeDesktopClipboardAt(index int, reason desktopClipboardRemove) {
	if index < 0 || index >= len(state.desktopClipboard) {
		return
	}
	prompt := state.desktopClipboard[index]
	state.desktopClipboard = append(state.desktopClipboard[:index], state.desktopClipboard[index+1:]...)
	if reason != desktopClipboardApprove && prompt.decline != nil {
		prompt.decline()
	}
	if prompt.cleanup != nil {
		prompt.cleanup()
	}
	if index == 0 && state.modal == modalDesktopClipboard {
		state.modal = modalNone
		state.modalSession = 0
	}
}

// removeDesktopClipboardSession removes every question waiting for one session.
func (state *State) removeDesktopClipboardSession(sessionID uint32, reason desktopClipboardRemove) {
	if sessionID == 0 {
		return
	}
	for index := len(state.desktopClipboard) - 1; index >= 0; index-- {
		if state.desktopClipboard[index].sessionID == sessionID {
			state.removeDesktopClipboardAt(index, reason)
		}
	}
}

// removeDesktopClipboardOtherSessions removes the questions waiting for other
// sessions: the user moved to another session, so those transfers are not asked
// about here any more.
func (state *State) removeDesktopClipboardOtherSessions(sessionID uint32) {
	for index := len(state.desktopClipboard) - 1; index >= 0; index-- {
		if state.desktopClipboard[index].sessionID != sessionID {
			state.removeDesktopClipboardAt(index, desktopClipboardDiscard)
		}
	}
}

// cancelDesktopClipboardPrompt discards the question on screen, as a generic
// dialog close does. Its cleanup still runs.
func (state *State) cancelDesktopClipboardPrompt() {
	if len(state.desktopClipboard) > 0 {
		state.removeDesktopClipboardAt(0, desktopClipboardDiscard)
	}
}

// pruneDesktopClipboard removes questions whose session ended, lost sharing, or
// changed its sharing version since the question was asked.
func (state *State) pruneDesktopClipboard() {
	for index := len(state.desktopClipboard) - 1; index >= 0; index-- {
		if !state.desktopClipboardPromptValid(&state.desktopClipboard[index]) {
			state.removeDesktopClipboardAt(index, desktopClipboardDiscard)
		}
	}
}

// applyDesktopClipboardSettings updates one connected view when its saved
// host changes. Never offer the local clipboard here: the change may come
// from an editor or another tab, including one in the background.
func (state *State) applyDesktopClipboardSettings(session *Session) {
	view := session.desk
	if view == nil || view.ended {
		return
	}
	if vnc, ok := view.session.(interface{ SetViewOnly(bool) }); ok {
		only := session.host.VNCViewOnly
		if only != view.viewOnly {
			view.releaseInput()
			view.viewOnly = only
		}
		vnc.SetViewOnly(only)
	}
	enabled := session.host.Clipboard && !view.viewOnly
	view.clipboardHostAllowed = enabled && session.host.ClipboardAllow
	if view.clipboard == enabled {
		return
	}
	view.clipboard = enabled
	view.clipboardVersion++
	view.clipboardSessionAllowed = false
	state.removeDesktopClipboardSession(session.ID, desktopClipboardDiscard)
	if !enabled {
		view.sentClip = ""
		view.sentImage = imageDigest{}
		state.releaseRemoteFileState(view)
	} else {
		view.pasteTakenOverKey = ""
		view.files.revokePaste()
	}
	if clipper, ok := view.session.(desktop.ClipboardAdjuster); ok {
		clipper.SetClipboardSharing(enabled)
	}
}

// A saved grant is dormant while sharing is off.
func (view *desktopView) desktopClipboardGranted() bool {
	return view != nil && view.clipboard && !view.ended && (view.clipboardSessionAllowed || view.clipboardHostAllowed)
}

func (state *State) desktopClipboardPromptValid(prompt *desktopClipboardPrompt) bool {
	if prompt.sessionID == 0 {
		// A view a test made without a session is not tied to one.
		return true
	}
	session, ok := state.sessionByIDPointer(prompt.sessionID)
	if !ok || session.desk == nil {
		return false
	}
	return !session.desk.ended && session.desk.clipboard && session.desk.clipboardVersion == prompt.shareVersion
}

// clickDesktopClipboard answers the question its dialog was painted for. The
// three allow controls apply it, and the last two also grant this session or
// this host so later automatic transfers do not ask again; cancel, close and
// dismiss refuse it. Silence never means allow.
func (state *State) clickDesktopClipboard(id gfx.ID) {
	prompt := state.currentDesktopClipboard()
	if prompt == nil {
		return
	}
	var (
		reason                  = desktopClipboardRefuse
		seq                     = uint64(0)
		refuse                  bool
		grantSession, grantHost bool
	)
	switch {
	case matchesDesktopClipboard(id, hitDesktopClipboardAllowFor):
		reason, seq = desktopClipboardApprove, desktopClipboardPromptID(id, hitDesktopClipboardAllowFor)
	case matchesDesktopClipboard(id, hitDesktopClipboardAllowSessionFor):
		reason, seq, grantSession = desktopClipboardApprove, desktopClipboardPromptID(id, hitDesktopClipboardAllowSessionFor), true
	case matchesDesktopClipboard(id, hitDesktopClipboardAllowHostFor):
		reason, seq, grantHost = desktopClipboardApprove, desktopClipboardPromptID(id, hitDesktopClipboardAllowHostFor), true
	case matchesDesktopClipboard(id, hitDesktopClipboardCancelFor):
		refuse = true
		seq = desktopClipboardPromptID(id, hitDesktopClipboardCancelFor)
	case matchesDesktopClipboard(id, hitDesktopClipboardCloseFor):
		refuse = true
		seq = desktopClipboardPromptID(id, hitDesktopClipboardCloseFor)
	case matchesDesktopClipboard(id, hitDesktopClipboardDismissFor):
		refuse = true
		seq = desktopClipboardPromptID(id, hitDesktopClipboardDismissFor)
	default:
		return
	}
	if refuse {
		state.status = state.messages.ClipboardTransferBlocked
	}
	if seq != prompt.id {
		// The dialog of an older question is still on screen; it does not answer
		// the question that replaced it.
		return
	}
	if grantSession {
		state.grantDesktopClipboardSession(prompt)
	}
	if grantHost {
		state.grantDesktopClipboardHost(prompt)
	}
	approve := prompt.approve
	state.removeDesktopClipboardAt(0, reason)
	if reason == desktopClipboardApprove && approve != nil {
		approve()
	}
	state.showNextPrompt()
}

// grantDesktopClipboardSession remembers, for this connection only, that the
// user allowed its clipboard transfers. Nothing is written to the host; the
// grant goes away with the session or when sharing is turned off.
func (state *State) grantDesktopClipboardSession(prompt *desktopClipboardPrompt) {
	session, ok := state.sessionByIDPointer(prompt.sessionID)
	if !ok || session.desk == nil {
		return
	}
	session.desk.clipboardSessionAllowed = true
	session.desk.declinedClip = ""
	session.desk.declinedImage = imageDigest{}
}

// grantDesktopClipboardHost saves the user's standing grant on the host, so its
// clipboard transfers no longer ask, now and after a restart. The connected
// session sees the grant at once.
func (state *State) grantDesktopClipboardHost(prompt *desktopClipboardPrompt) {
	session, ok := state.sessionByIDPointer(prompt.sessionID)
	if !ok || session.desk == nil {
		return
	}
	session.desk.clipboardHostAllowed = true
	session.desk.declinedClip = ""
	session.desk.declinedImage = imageDigest{}
	index := state.hostIndex(session.HostID)
	if index < 0 || state.hosts[index].ClipboardAllow {
		return
	}
	previous := state.hosts[index]
	updated := previous
	updated.ClipboardAllow = true
	state.replaceHost(index, previous, updated)
	state.save()
}

// desktopClipboardPromptID reads the question's ID out of one of its controls.
func desktopClipboardPromptID(id gfx.ID, family gfx.Scope) uint64 {
	if index, ok := id.In(family); ok {
		return uint64(index)
	}
	return 0
}

// matchesDesktopClipboard reports whether the hit is one of the dialog's
// controls.
func matchesDesktopClipboard(id gfx.ID, family gfx.Scope) bool {
	_, ok := id.In(family)
	return ok
}

// desktopViewAddress names the session a view belongs to, for the dialog. A
// view a test made on its own has no session, and the generic label is used.
func (state *State) desktopViewAddress(view *desktopView) string {
	if session, ok := state.desktopViewSession(view); ok {
		return session.Address
	}
	return ""
}

func (state *State) desktopViewSession(view *desktopView) (*Session, bool) {
	for index := range state.sessions {
		if state.sessions[index].desk == view {
			return &state.sessions[index], true
		}
	}
	for _, source := range state.dashboard.sources {
		if source.session.desk == view {
			return &source.session, true
		}
	}
	return nil, false
}

func (state *State) desktopViewSessionID(view *desktopView) uint32 {
	if session, ok := state.desktopViewSession(view); ok {
		return session.ID
	}
	return view.sessionID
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
		case desktopClipboardFiles:
			// The count is not known before the remote's list is read, and the
			// list is read only after the user allowed it.
			return fmt.Sprintf(m.ClipboardTransferInFilesFmt, address)
		default:
			return fmt.Sprintf(m.ClipboardTransferInTextFmt, address)
		}
	}
	return ""
}

// releaseRemoteFileState lets go of the remote files this side was holding: a
// promised list, a download in progress, and any pull approval not yet applied.
// It is called when the sharing switch goes off, when a session ends, and when a
// newer remote clipboard replaces the one a pull was approved for.
func (state *State) releaseRemoteFileState(view *desktopView) {
	view.textPullVersion = 0
	view.filesPullVersion = 0
	view.pasteTakenOverKey = ""
	view.files.revokePaste()
	if view.files.promised {
		state.promisedFileClipboard().release(view.files.promiseSeq)
		if lister, ok := view.session.(desktop.FileLister); ok {
			lister.ReleaseRemoteFileList(view.files.promiseVersion)
		}
		view.files.promised = false
	}
	if receiver, ok := view.session.(desktop.FileReceiver); ok && view.files.isReceiving {
		receiver.CancelReceivingFiles()
		view.files.isReceiving = false
	}
}

// declareDesktopClipboardDialog draws the question on screen. Besides cancel it
// offers one transfer, the rest of this session, or every transfer to this host:
// a grant only comes from the user clicking it, and it can be withdrawn (the
// session one by disconnecting or turning sharing off, the host one in the host
// editor).
func (state *State) declareDesktopClipboardDialog(c ui.C) {
	prompt := state.currentDesktopClipboard()
	if prompt == nil {
		return
	}
	allow := hitDesktopClipboardAllowFor.At(int(prompt.id))
	allowSession := hitDesktopClipboardAllowSessionFor.At(int(prompt.id))
	allowHost := hitDesktopClipboardAllowHostFor.At(int(prompt.id))
	cancel := hitDesktopClipboardCancelFor.At(int(prompt.id))
	messages, palette := state.messages, state.pal
	viewport := dialogViewport(c)
	height := dialogContentHeight(c.Canvas(), *c.Theme(), viewport, 560, prompt.description, 66) // the preview box
	dialog := ui.Dialog(c, ui.DialogSpec{
		Title: messages.ClipboardTransferTitle, Description: prompt.description,
		Width: 560, Height: height, Layer: dialogLayer,
		Scope:          dialogScope,
		DismissID:      hitDesktopClipboardDismissFor.At(int(prompt.id)),
		CloseID:        hitDesktopClipboardCloseFor.At(int(prompt.id)),
		InitialFocusID: cancel,
	})
	if prompt.preview != "" {
		dialog.Body(func() {
			ui.Column(c).Fill().Children(func() {
				ui.Row(c).Height(58).Shrink(0).Items(ui.Center).PadX(11).MarginSides(8, 0, 0, 0).
					Border(1, palette.line).Background(palette.surface).Radius(radius.control).Children(func() {
					ui.Text(c, prompt.preview).FontSize(metrics.FontSizeS).Color(palette.text)
				})
			})
		})
	}
	dialog.Footer(func() {
		if state.requiresRDPFileConfirmation(prompt) {
			state.dialogActionFooter(c,
				components.ButtonAction{ID: cancel, Label: messages.Cancel, Variant: components.ButtonSecondary},
				components.ButtonAction{ID: allow, Label: messages.ClipboardAllowOnce, Variant: components.ButtonOutline},
			)
			return
		}
		state.dialogActionFooter(c,
			components.ButtonAction{ID: cancel, Label: messages.Cancel, Variant: components.ButtonSecondary},
			components.ButtonAction{ID: allow, Label: messages.ClipboardAllowOnce, Variant: components.ButtonOutline},
			components.ButtonAction{ID: allowSession, Label: messages.ClipboardAllowSession, Variant: components.ButtonOutline},
			components.ButtonAction{ID: allowHost, Label: messages.ClipboardAllowHost, Variant: components.ButtonOutline},
		)
	})
}
