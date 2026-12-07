// Modified for pshell in 2026 under the Apache License, Version 2.0.

package workbench

import (
	"slices"
	"sync"
	"testing"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
	"pshell/internal/desktop"
)

// allowDesktopClipboard answers the pending transfer confirmation with Allow,
// when one is open. Tests that exercise the transfer itself use it to get past
// the question the new confirmation asks first.
func allowDesktopClipboard(t testing.TB, state *State) {
	t.Helper()
	if state.modal == modalDesktopClipboard && state.desktopClipboard.pending {
		state.Click(hitClipboardAllow)
	}
}

// newConfirmDesktopState is a window with one sharing desktop in front, made
// without opening a connection so the test sees the very first transfer. Unlike
// fileDesktopState it does not answer the confirmation a clipboard found at open
// would raise.
func newConfirmDesktopState(t *testing.T, options Options, remote desktop.Session, clipboard bool) (*State, *Session) {
	t.Helper()
	state := newTestState(t, options)
	state.options.Invalidate = func() {}
	view := newDesktopView(remote, clipboard)
	state.sessions = append(state.sessions, Session{ID: 41, Address: "win.test:3389", desk: view})
	session := &state.sessions[len(state.sessions)-1]
	state.activeSessionID = session.ID
	state.activeSection = sectionTerminal
	return state, session
}

// TestAutomaticTextTransferWaitsForConfirmation is the audit finding: with
// sharing on, a changed local clipboard used to reach the remote on its own. It
// must now wait for the user, and nothing may cross before the answer.
func TestAutomaticTextTransferWaitsForConfirmation(t *testing.T) {
	remote := &clippingDesktop{followingDesktop: newFollowingDesktop(64, 48, false)}
	state, _ := newConfirmDesktopState(t, Options{
		ClipboardText: func() (string, error) { return "secret", nil },
	}, remote, true)

	state.ClipboardChanged()
	state.Wake()

	if state.modal != modalDesktopClipboard || !state.desktopClipboard.pending {
		t.Fatalf("modal=%v prompt=%+v", state.modal, state.desktopClipboard)
	}
	if state.desktopClipboard.direction != desktopClipboardOut || state.desktopClipboard.kind != desktopClipboardText {
		t.Fatalf("prompt = %+v", state.desktopClipboard)
	}
	if offered := remote.offered(); len(offered) != 0 {
		t.Fatalf("the clipboard crossed before confirmation: %v", offered)
	}

	state.Click(hitClipboardAllow)
	if offered := remote.offered(); len(offered) != 1 || offered[0] != "secret" {
		t.Fatalf("offered %v after allow, want [secret]", offered)
	}
}

// TestRefusedTextTransferIsNotSentAndIsNotAskedAgain: cancel is a refusal and
// must not be read as consent; a later automatic offer of the same refused
// clipboard stays quiet, so a click does not raise the dialog over and over.
func TestRefusedTextTransferIsNotSentAndIsNotAskedAgain(t *testing.T) {
	remote := &clippingDesktop{followingDesktop: newFollowingDesktop(64, 48, false)}
	state, session := newConfirmDesktopState(t, Options{
		ClipboardText: func() (string, error) { return "secret", nil },
	}, remote, true)

	state.ClipboardChanged()
	state.Wake()
	state.Click(hitClipboardCancel)

	if state.desktopClipboard.pending || state.modal != modalNone {
		t.Fatalf("cancel left the request pending: %+v", state.desktopClipboard)
	}
	if state.status != state.messages.ClipboardTransferBlocked {
		t.Fatalf("status = %q, want the blocked message", state.status)
	}
	if offered := remote.offered(); len(offered) != 0 {
		t.Fatalf("a refused clipboard was sent: %v", offered)
	}

	state.syncClipboard(session.desk)
	if state.desktopClipboard.pending || state.modal != modalNone {
		t.Fatalf("the refused clipboard asked again: %+v", state.desktopClipboard)
	}
	if offered := remote.offered(); len(offered) != 0 {
		t.Fatalf("a click sent the refused clipboard: %v", offered)
	}
}

// TestAutomaticPictureTransferWaitsForConfirmation covers the picture path,
// which reaches the remote through its own clipboard format.
func TestAutomaticPictureTransferWaitsForConfirmation(t *testing.T) {
	picture := redSquarePNG(t)
	state, remote := pictureDesktopState(t,
		func() (string, error) { return "", nil },
		func() ([]byte, error) { return picture, nil })

	state.ClipboardChanged()
	state.Wake()
	if state.modal != modalDesktopClipboard || state.desktopClipboard.kind != desktopClipboardImage {
		t.Fatalf("modal=%v prompt=%+v", state.modal, state.desktopClipboard)
	}
	if images := remote.offeredImages(); len(images) != 0 {
		t.Fatalf("the picture crossed before confirmation: %d", len(images))
	}
	state.Click(hitClipboardAllow)
	if images := remote.offeredImages(); len(images) != 1 {
		t.Fatalf("offered %d pictures after allow, want 1", len(images))
	}
}

// TestAutomaticFileOfferWaitsForConfirmation covers copied file paths, which go
// to the remote as a clipboard file offer.
func TestAutomaticFileOfferWaitsForConfirmation(t *testing.T) {
	paths := copiedFiles(t, "report.txt")
	remote := newFileDesktop()
	state, _ := newConfirmDesktopState(t, Options{
		ClipboardFiles: func() ([]string, error) { return paths, nil },
	}, remote, true)

	state.ClipboardChanged()
	state.Wake()
	if state.modal != modalDesktopClipboard || state.desktopClipboard.kind != desktopClipboardFiles {
		t.Fatalf("modal=%v prompt=%+v", state.modal, state.desktopClipboard)
	}
	if offered := remote.offered(); len(offered) != 0 {
		t.Fatalf("files were offered before confirmation: %v", offered)
	}
	state.Click(hitClipboardAllow)
	waitForOffer(t, remote)
	if offered := remote.offered(); len(offered) != 1 || !slices.Equal(offered[0], paths) {
		t.Fatalf("offered %v after allow, want %v", offered, paths)
	}
}

// remoteTextDesktop is a desktop that delivers one clipboard text the way the
// remote does, before the workbench decides what to do with it.
type remoteTextDesktop struct {
	*followingDesktop
	mu   sync.Mutex
	text string
	has  bool
}

func (s *remoteTextDesktop) RemoteClipboard() (string, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.has {
		return "", false
	}
	s.has = false
	return s.text, true
}

func (s *remoteTextDesktop) deliver(text string) {
	s.mu.Lock()
	s.text, s.has = text, true
	s.mu.Unlock()
}

// TestRemoteTextWaitsForConfirmation is the other direction: a remote copy must
// not replace the local clipboard on its own.
func TestRemoteTextWaitsForConfirmation(t *testing.T) {
	var writes []string
	options := testOptions(t)
	options.SetClipboardText = func(value string) error {
		writes = append(writes, value)
		return nil
	}
	remote := &remoteTextDesktop{followingDesktop: newFollowingDesktop(64, 48, false)}
	state, session := newConfirmDesktopState(t, options, remote, true)

	remote.deliver("remote text")
	state.pumpDesktop(session)
	if state.modal != modalDesktopClipboard || state.desktopClipboard.direction != desktopClipboardIn {
		t.Fatalf("modal=%v prompt=%+v", state.modal, state.desktopClipboard)
	}
	if len(writes) != 0 {
		t.Fatalf("the local clipboard was replaced before confirmation: %q", writes)
	}
	state.Click(hitClipboardAllow)
	if !slices.Equal(writes, []string{"remote text"}) {
		t.Fatalf("writes = %q, want [remote text]", writes)
	}
}

// TestRefusedRemoteTextDoesNotTouchTheLocalClipboard: refusing leaves what the
// user had on the local clipboard in place.
func TestRefusedRemoteTextDoesNotTouchTheLocalClipboard(t *testing.T) {
	writes := 0
	options := testOptions(t)
	options.SetClipboardText = func(string) error { writes++; return nil }
	remote := &remoteTextDesktop{followingDesktop: newFollowingDesktop(64, 48, false)}
	state, session := newConfirmDesktopState(t, options, remote, true)

	remote.deliver("remote text")
	state.pumpDesktop(session)
	state.Click(hitClipboardCancel)
	if writes != 0 {
		t.Fatalf("a refused remote text wrote the clipboard %d times", writes)
	}
	if state.status != state.messages.ClipboardTransferBlocked {
		t.Fatalf("status = %q", state.status)
	}
}

// TestRemoteFilesWaitForConfirmation: the remote's copied files are written to
// the local clipboard only after the user allows it.
func TestRemoteFilesWaitForConfirmation(t *testing.T) {
	remote := newFileDesktop()
	remote.received = append(remote.received, desktop.ReceivedFiles{
		Paths: []string{"/staged/report.pdf", "/staged/folder"}, Files: 1, Folders: 1, Bytes: 2048,
	})
	var put [][]string
	options := testOptions(t)
	options.SetClipboardFiles = func(paths []string) error {
		put = append(put, append([]string(nil), paths...))
		return nil
	}
	state, session := newConfirmDesktopState(t, options, remote, true)

	state.pumpDesktop(session)
	if state.modal != modalDesktopClipboard || state.desktopClipboard.kind != desktopClipboardFiles {
		t.Fatalf("modal=%v prompt=%+v", state.modal, state.desktopClipboard)
	}
	if len(put) != 0 {
		t.Fatalf("remote files reached the clipboard before confirmation: %v", put)
	}
	state.Click(hitClipboardAllow)
	if len(put) != 1 || len(put[0]) != 2 {
		t.Fatalf("put = %v after allow, want the two remote paths", put)
	}
}

// TestRemoteFileListWaitsForConfirmation covers the deferred file list, which
// puts the remote tree on the local clipboard (as a promise or a download).
func TestRemoteFileListWaitsForConfirmation(t *testing.T) {
	remote := newPromisingDesktop()
	remote.list = desktop.ClipboardFileList{Version: 9, Files: []desktop.FileListing{
		{Name: "big.bin", Size: 10},
		{Name: "folder", Dir: true},
	}}
	remote.hasList = true
	var promises []app.FilePromise
	options := testOptions(t)
	options.ClipboardFilePromises = func() bool { return true }
	options.SetClipboardFilePromises = func(files []app.FilePromise, _ func()) error {
		promises = files
		return nil
	}
	state, session := newConfirmDesktopState(t, options, remote, true)

	state.pumpDesktop(session)
	if state.modal != modalDesktopClipboard || state.desktopClipboard.kind != desktopClipboardFiles {
		t.Fatalf("modal=%v prompt=%+v", state.modal, state.desktopClipboard)
	}
	if len(promises) != 0 {
		t.Fatalf("the remote list was promised before confirmation: %+v", promises)
	}
	state.Click(hitClipboardAllow)
	if len(promises) != 2 || promises[0].Name != "big.bin" {
		t.Fatalf("promised %+v after allow", promises)
	}

	// A refusal releases the server's list instead of keeping it.
	remote.mu.Lock()
	remote.list = desktop.ClipboardFileList{Version: 10, Files: []desktop.FileListing{{Name: "b.bin", Size: 1}}}
	remote.hasList = true
	remote.mu.Unlock()
	state.pumpDesktop(session)
	state.Click(hitClipboardCancel)
	if got := remote.releasedVersions(); len(got) != 1 || got[0] != 10 {
		t.Fatalf("released %v, want the refused list's version", got)
	}
}

// TestSharedClipboardOffKeepsTheOldBehaviour: with the host switch off, there is
// no question to answer, nothing crosses either way, and the switch still saves
// with the host.
func TestSharedClipboardOffKeepsTheOldBehaviour(t *testing.T) {
	remote := &clippingDesktop{followingDesktop: newFollowingDesktop(64, 48, false)}
	state, _ := newConfirmDesktopState(t, Options{
		ClipboardText: func() (string, error) { return "private", nil },
	}, remote, false)

	state.ClipboardChanged()
	state.Wake()
	if state.modal != modalNone || state.desktopClipboard.pending {
		t.Fatalf("sharing off raised a prompt: modal=%v prompt=%+v", state.modal, state.desktopClipboard)
	}
	if offered := remote.offered(); len(offered) != 0 {
		t.Fatalf("sharing off sent %v", offered)
	}
}

// TestEnablingSharingIsNotTheConfirmation: the status-bar switch is how sharing
// is turned on and saved with the host, but turning it on must not itself answer
// the transfer question. The transfer still waits, and only the dialog lets it
// through.
func TestEnablingSharingIsNotTheConfirmation(t *testing.T) {
	remote := &syncedTestDesktop{fileDesktop: newFileDesktop(), ready: true}
	state, session := fileDesktopState(t, remote, false, Options{
		ClipboardText: func() (string, error) { return "after toggle", nil },
	})

	state.setDesktopQuality(session, func(host *Host) { host.Clipboard = true })
	if !session.desk.clipboard || !slices.Equal(remote.sharing, []bool{true}) {
		t.Fatalf("the switch did not turn sharing on: view=%v sharing=%v", session.desk.clipboard, remote.sharing)
	}
	if state.modal != modalDesktopClipboard || !state.desktopClipboard.pending {
		t.Fatalf("the switch answered the transfer question: modal=%v prompt=%+v", state.modal, state.desktopClipboard)
	}
	if offered := remote.sentTexts(); len(offered) != 0 {
		t.Fatalf("turning the switch on sent %v before confirmation", offered)
	}
	state.Click(hitClipboardAllow)
	if offered := remote.sentTexts(); len(offered) != 1 || offered[0] != "after toggle" {
		t.Fatalf("offered %v after allow, want [after toggle]", offered)
	}
	// The choice is the host's, saved the same way as before.
	if index := state.hostIndex(session.HostID); index < 0 || !state.hosts[index].Clipboard {
		t.Fatal("the switch was not saved with the host")
	}
}

// TestDesktopClipboardConfirmationDrawsAllowAndCancel: the dialog offers a
// one-time allow and a cancel, no standing grant, and schedules no background
// work.
func TestDesktopClipboardConfirmationDrawsAllowAndCancel(t *testing.T) {
	remote := &clippingDesktop{followingDesktop: newFollowingDesktop(64, 48, false)}
	state, _ := newConfirmDesktopState(t, Options{
		ClipboardText: func() (string, error) { return "preview", nil },
	}, remote, true)
	state.ClipboardChanged()
	state.Wake()

	var canvas gfx.Canvas
	canvas.SetTree(&tree)
	page := ui.NewPage(ui.PageConfig{Tree: &tree, Root: "desktop-clipboard-test", Theme: &state.theme})
	page.Draw(&canvas, gfx.Rect{Width: 900, Height: 600}, state.declareDesktopClipboardDialog)
	if _, ok := hitByID(&canvas, hitClipboardAllow); !ok {
		t.Fatal("confirmation dialog did not paint Allow once")
	}
	if _, ok := hitByID(&canvas, hitClipboardCancel); !ok {
		t.Fatal("confirmation dialog did not paint Cancel")
	}
	if _, scheduled := canvas.NextFrame(); scheduled {
		t.Fatal("clipboard confirmation scheduled background work")
	}
}
