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

// allowDesktopClipboard answers the pending transfer question with Allow,
// when one is on screen. Tests that exercise the transfer itself use it to get
// past the question the new confirmation asks first.
func allowDesktopClipboard(t testing.TB, state *State) {
	t.Helper()
	if state.modal == modalDesktopClipboard && state.currentDesktopClipboard() != nil {
		state.Click(hitClipboardAllow)
	}
}

// refuseDesktopClipboard answers the pending transfer question with Cancel.
func refuseDesktopClipboard(t testing.TB, state *State) {
	t.Helper()
	if state.modal == modalDesktopClipboard && state.currentDesktopClipboard() != nil {
		state.Click(hitClipboardCancel)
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

// pullingDesktop is a desktop that announces the remote clipboard and waits to
// be asked for its content, as an RDP session does: nothing is read before the
// workbench asks.
type pullingDesktop struct {
	*promisingDesktop
	pmu            sync.Mutex
	hasText        bool
	hasFiles       bool
	version        uint64
	announced      bool
	text           string
	hasRemoteText  bool
	pulledText     bool
	pulledFiles    bool
	pulledDeferred bool
}

func newPullingDesktop() *pullingDesktop {
	return &pullingDesktop{promisingDesktop: newPromisingDesktop()}
}

// announce is the remote's format list: a new clipboard, or a new one for the
// same clipboard.
func (s *pullingDesktop) announce(hasText, hasFiles bool) {
	s.pmu.Lock()
	s.hasText, s.hasFiles = hasText, hasFiles
	s.version++
	s.announced = true
	s.pmu.Unlock()
}

func (s *pullingDesktop) ClipboardAnnouncement() (bool, bool, uint64, bool) {
	s.pmu.Lock()
	defer s.pmu.Unlock()
	if !s.announced {
		return false, false, 0, false
	}
	s.announced = false
	return s.hasText, s.hasFiles, s.version, true
}

func (s *pullingDesktop) PullRemoteClipboardText() {
	s.pmu.Lock()
	s.pulledText = true
	s.pmu.Unlock()
}

func (s *pullingDesktop) PullRemoteClipboardFiles(deferred bool) {
	s.pmu.Lock()
	s.pulledFiles, s.pulledDeferred = true, deferred
	s.pmu.Unlock()
}

// deliverText is the remote's text arriving after the workbench asked for it.
func (s *pullingDesktop) deliverText(text string) {
	s.pmu.Lock()
	s.text, s.hasRemoteText = text, true
	s.pmu.Unlock()
}

func (s *pullingDesktop) RemoteClipboard() (string, bool) {
	s.pmu.Lock()
	defer s.pmu.Unlock()
	if !s.hasRemoteText {
		return "", false
	}
	s.hasRemoteText = false
	return s.text, true
}

func (s *pullingDesktop) readText() bool {
	s.pmu.Lock()
	defer s.pmu.Unlock()
	return s.pulledText
}

func (s *pullingDesktop) readFiles() (bool, bool) {
	s.pmu.Lock()
	defer s.pmu.Unlock()
	return s.pulledFiles, s.pulledDeferred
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

	prompt := state.currentDesktopClipboard()
	if state.modal != modalDesktopClipboard || prompt == nil {
		t.Fatalf("modal=%v prompt=%+v", state.modal, state.desktopClipboard)
	}
	if prompt.direction != desktopClipboardOut || prompt.kind != desktopClipboardText {
		t.Fatalf("prompt = %+v", prompt)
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

	if state.currentDesktopClipboard() != nil || state.modal != modalNone {
		t.Fatalf("cancel left the request pending: %+v", state.desktopClipboard)
	}
	if state.status != state.messages.ClipboardTransferBlocked {
		t.Fatalf("status = %q, want the blocked message", state.status)
	}
	if offered := remote.offered(); len(offered) != 0 {
		t.Fatalf("a refused clipboard was sent: %v", offered)
	}

	state.syncClipboard(session.desk)
	if state.currentDesktopClipboard() != nil || state.modal != modalNone {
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
	prompt := state.currentDesktopClipboard()
	if state.modal != modalDesktopClipboard || prompt == nil || prompt.kind != desktopClipboardImage {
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
	prompt := state.currentDesktopClipboard()
	if state.modal != modalDesktopClipboard || prompt == nil || prompt.kind != desktopClipboardFiles {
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

// remoteTextDesktop is a desktop that delivers one clipboard text the way a
// backend without a pull does, before the workbench decides what to do with it.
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
	prompt := state.currentDesktopClipboard()
	if state.modal != modalDesktopClipboard || prompt == nil || prompt.direction != desktopClipboardIn {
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
	prompt := state.currentDesktopClipboard()
	if state.modal != modalDesktopClipboard || prompt == nil || prompt.kind != desktopClipboardFiles {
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
	prompt := state.currentDesktopClipboard()
	if state.modal != modalDesktopClipboard || prompt == nil || prompt.kind != desktopClipboardFiles {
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
	if state.modal != modalNone || state.currentDesktopClipboard() != nil {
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
	if state.currentDesktopClipboard() == nil {
		t.Fatalf("the switch answered the transfer question: %+v", state.desktopClipboard)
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

// TestRemoteTextIsNotReadBeforeConfirmation is the first review finding: the
// remote's text must not be fetched before the user allowed the transfer.
func TestRemoteTextIsNotReadBeforeConfirmation(t *testing.T) {
	remote := newPullingDesktop()
	state, session := newConfirmDesktopState(t, testOptions(t), remote, true)

	remote.announce(true, false)
	state.pumpDesktop(session)
	if state.currentDesktopClipboard() == nil {
		t.Fatal("the remote's clipboard was not asked about")
	}
	if remote.readText() {
		t.Fatal("the remote text was read before the confirmation")
	}
	state.Click(hitClipboardCancel)
	if remote.readText() {
		t.Fatal("a refused transfer read the remote text")
	}
}

// TestAllowedRemoteTextIsReadAndApplied: the allowed transfer reads the text
// and puts it on the local clipboard without asking a second time.
func TestAllowedRemoteTextIsReadAndApplied(t *testing.T) {
	var writes []string
	options := testOptions(t)
	options.SetClipboardText = func(value string) error {
		writes = append(writes, value)
		return nil
	}
	remote := newPullingDesktop()
	state, session := newConfirmDesktopState(t, options, remote, true)

	remote.announce(true, false)
	state.pumpDesktop(session)
	state.Click(hitClipboardAllow)
	if !remote.readText() {
		t.Fatal("the allowed transfer did not read the remote text")
	}
	remote.deliverText("remote text")
	state.pumpDesktop(session)
	if !slices.Equal(writes, []string{"remote text"}) {
		t.Fatalf("writes = %q, want [remote text]", writes)
	}
	if state.currentDesktopClipboard() != nil {
		t.Fatalf("the allowed transfer asked again: %+v", state.desktopClipboard)
	}
}

// TestRemoteFilesAreNotDownloadedBeforeConfirmation covers the case where the
// platform cannot hold promised files: the download must not start before the
// user allowed it, and a refusal leaves nothing running.
func TestRemoteFilesAreNotDownloadedBeforeConfirmation(t *testing.T) {
	options := testOptions(t)
	options.ClipboardFilePromises = func() bool { return false }
	remote := newPullingDesktop()
	state, session := newConfirmDesktopState(t, options, remote, true)

	remote.announce(false, true)
	state.pumpDesktop(session)
	if state.currentDesktopClipboard() == nil {
		t.Fatal("the remote's files were not asked about")
	}
	if read, _ := remote.readFiles(); read {
		t.Fatal("the remote files were downloaded before the confirmation")
	}
	state.Click(hitClipboardCancel)
	if read, _ := remote.readFiles(); read {
		t.Fatal("a refused transfer started the file download")
	}
}

// TestAllowedRemoteFilesAreDownloadedWhenPromisesAreUnavailable: the allowed
// transfer asks for the files themselves when the clipboard cannot promise
// them, and they reach the local clipboard.
func TestAllowedRemoteFilesAreDownloadedWhenPromisesAreUnavailable(t *testing.T) {
	var put [][]string
	options := testOptions(t)
	options.ClipboardFilePromises = func() bool { return false }
	options.SetClipboardFiles = func(paths []string) error {
		put = append(put, append([]string(nil), paths...))
		return nil
	}
	remote := newPullingDesktop()
	state, session := newConfirmDesktopState(t, options, remote, true)

	remote.announce(false, true)
	state.pumpDesktop(session)
	state.Click(hitClipboardAllow)
	read, deferred := remote.readFiles()
	if !read || deferred {
		t.Fatalf("the allowed transfer asked for files: read=%v deferred=%v", read, deferred)
	}
	remote.received = append(remote.received, desktop.ReceivedFiles{Paths: []string{"/staged/a.txt"}, Files: 1})
	state.pumpDesktop(session)
	if len(put) != 1 || put[0][0] != "/staged/a.txt" {
		t.Fatalf("put = %v, want the downloaded file", put)
	}
	if state.currentDesktopClipboard() != nil {
		t.Fatalf("the allowed transfer asked again: %+v", state.desktopClipboard)
	}
}

// TestAllowedRemoteFileListIsPromised: where the clipboard can hold promised
// files, the allowed transfer asks for the list alone.
func TestAllowedRemoteFileListIsPromised(t *testing.T) {
	var promises []app.FilePromise
	options := testOptions(t)
	options.ClipboardFilePromises = func() bool { return true }
	options.SetClipboardFilePromises = func(files []app.FilePromise, _ func()) error {
		promises = files
		return nil
	}
	remote := newPullingDesktop()
	state, session := newConfirmDesktopState(t, options, remote, true)

	remote.announce(false, true)
	state.pumpDesktop(session)
	state.Click(hitClipboardAllow)
	read, deferred := remote.readFiles()
	if !read || !deferred {
		t.Fatalf("the allowed transfer asked for the list: read=%v deferred=%v", read, deferred)
	}
	// The server answers the request with the list.
	remote.mu.Lock()
	remote.list = desktop.ClipboardFileList{Version: 4, Files: []desktop.FileListing{{Name: "a.bin", Size: 3}}}
	remote.hasList = true
	remote.mu.Unlock()
	state.pumpDesktop(session)
	if len(promises) != 1 || promises[0].Name != "a.bin" {
		t.Fatalf("promised %+v", promises)
	}
}

// TestSwitchingSessionsRevokesThePendingTransfer: a transfer asked for one
// session is not asked about after the user moved to another one.
func TestSwitchingSessionsRevokesThePendingTransfer(t *testing.T) {
	state := newTestState(t, testOptions(t))
	state.options.Invalidate = func() {}
	first := newPullingDesktop()
	second := newPullingDesktop()
	state.sessions = append(state.sessions,
		Session{ID: 51, Address: "one.test:3389", desk: newDesktopView(first, true)},
		Session{ID: 52, Address: "two.test:3389", desk: newDesktopView(second, true)},
	)
	state.activeSessionID = 51
	state.activeSection = sectionTerminal

	first.announce(true, false)
	state.pumpDesktop(&state.sessions[0])
	if state.currentDesktopClipboard() == nil {
		t.Fatal("the remote's clipboard was not asked about")
	}
	state.setActiveSession(52)
	if state.currentDesktopClipboard() != nil {
		t.Fatalf("the question survived the session switch: %+v", state.desktopClipboard)
	}
	if first.readText() {
		t.Fatal("the revoked transfer read the remote text")
	}
}

// TestAQuestionWaitingBehindAnotherDialogIsRevokedToo: the question may not be
// on screen yet when the session changes; it is revoked just the same.
func TestAQuestionWaitingBehindAnotherDialogIsRevokedToo(t *testing.T) {
	state := newTestState(t, testOptions(t))
	state.options.Invalidate = func() {}
	first := newPullingDesktop()
	state.sessions = append(state.sessions, Session{ID: 61, Address: "one.test:3389", desk: newDesktopView(first, true)})
	state.activeSessionID = 61
	state.activeSection = sectionTerminal

	// Another dialog holds the screen, so the question waits behind it.
	state.modal = modalHostKey
	first.announce(true, false)
	state.pumpDesktop(&state.sessions[0])
	if state.modal != modalHostKey {
		t.Fatalf("the question took the screen: modal=%v", state.modal)
	}
	if len(state.desktopClipboard) != 1 {
		t.Fatalf("the question was not queued: %+v", state.desktopClipboard)
	}
	state.setActiveSession(62)
	if len(state.desktopClipboard) != 0 {
		t.Fatalf("the waiting question survived the session switch: %+v", state.desktopClipboard)
	}
}

// TestTurningSharingOffRevokesThePendingTransfer: the switch is what says the
// session may share at all, so turning it off takes the question away.
func TestTurningSharingOffRevokesThePendingTransfer(t *testing.T) {
	remote := &syncedTestDesktop{fileDesktop: newFileDesktop(), ready: true}
	text := "at open"
	state, session := fileDesktopState(t, remote, true, Options{
		ClipboardText: func() (string, error) { return text, nil },
	})
	text = "pending"
	state.ClipboardChanged()
	state.Wake()
	if state.currentDesktopClipboard() == nil {
		t.Fatalf("the transfer was not asked about: %+v", state.desktopClipboard)
	}
	state.setDesktopQuality(session, func(host *Host) { host.Clipboard = false })
	if state.currentDesktopClipboard() != nil {
		t.Fatalf("the question survived the switch: %+v", state.desktopClipboard)
	}
	if slices.Contains(remote.sentTexts(), "pending") {
		t.Fatalf("the revoked transfer sent %v", remote.sentTexts())
	}
}

// TestClosingTheSessionRevokesThePendingTransfer: a connection that ends
// revokes the transfer asked for it.
func TestClosingTheSessionRevokesThePendingTransfer(t *testing.T) {
	remote := &syncedTestDesktop{fileDesktop: newFileDesktop(), ready: true}
	text := "at open"
	state, session := fileDesktopState(t, remote, true, Options{
		ClipboardText: func() (string, error) { return text, nil },
	})
	text = "pending"
	state.ClipboardChanged()
	state.Wake()
	if state.currentDesktopClipboard() == nil {
		t.Fatalf("the transfer was not asked about: %+v", state.desktopClipboard)
	}
	state.endDesktop(session)
	if state.currentDesktopClipboard() != nil {
		t.Fatalf("the question survived the end of the session: %+v", state.desktopClipboard)
	}
}

// TestClosingTheDialogRevokesThePendingTransfer: a generic close of the dialog
// is not an answer, so the question is cleaned up rather than left waiting.
func TestClosingTheDialogRevokesThePendingTransfer(t *testing.T) {
	remote := &syncedTestDesktop{fileDesktop: newFileDesktop(), ready: true}
	text := "at open"
	state, _ := fileDesktopState(t, remote, true, Options{
		ClipboardText: func() (string, error) { return text, nil },
	})
	text = "pending"
	state.ClipboardChanged()
	state.Wake()
	if state.currentDesktopClipboard() == nil {
		t.Fatalf("the transfer was not asked about: %+v", state.desktopClipboard)
	}
	state.closeModal()
	if state.currentDesktopClipboard() != nil {
		t.Fatalf("the question survived the dialog close: %+v", state.desktopClipboard)
	}
	if slices.Contains(remote.sentTexts(), "pending") {
		t.Fatalf("the dismissed transfer sent %v", remote.sentTexts())
	}
}

// TestANewerRemoteUpdateReplacesTheOlderQuestion: the latest remote clipboard
// is the one asked about, and the older question is cleaned up.
func TestANewerRemoteUpdateReplacesTheOlderQuestion(t *testing.T) {
	remote := newPullingDesktop()
	state, session := newConfirmDesktopState(t, testOptions(t), remote, true)

	remote.announce(true, false)
	state.pumpDesktop(session)
	remote.announce(true, false)
	state.pumpDesktop(session)
	if len(state.desktopClipboard) != 1 {
		t.Fatalf("the older question was not replaced: %+v", state.desktopClipboard)
	}
	state.Click(hitClipboardAllow)
	if !remote.readText() {
		t.Fatal("the newest question did not read the remote text")
	}
}

// TestTwoSessionsAskInTurn: questions of different sessions wait for each
// other instead of being lost.
func TestTwoSessionsAskInTurn(t *testing.T) {
	state := newTestState(t, testOptions(t))
	state.options.Invalidate = func() {}
	first, second := newPullingDesktop(), newPullingDesktop()
	state.sessions = append(state.sessions,
		Session{ID: 71, Address: "one.test:3389", desk: newDesktopView(first, true)},
		Session{ID: 72, Address: "two.test:3389", desk: newDesktopView(second, true)},
	)
	state.activeSessionID = 71
	state.activeSection = sectionTerminal

	first.announce(true, false)
	state.pumpDesktop(&state.sessions[0])
	second.announce(true, false)
	state.pumpDesktop(&state.sessions[1])
	if len(state.desktopClipboard) != 2 {
		t.Fatalf("the second question was lost: %+v", state.desktopClipboard)
	}
	state.Click(hitClipboardAllow)
	if !first.readText() {
		t.Fatal("the first session's transfer did not run")
	}
	if second.readText() {
		t.Fatal("the second session's transfer ran too early")
	}
	if state.currentDesktopClipboard() == nil {
		t.Fatal("the second question did not come up")
	}
	state.Click(hitClipboardAllow)
	if !second.readText() {
		t.Fatal("the second session's transfer did not run")
	}
}

// TestAnExpiredRemoteFileListIsReleased: a newer remote clipboard replaces the
// list that was promised, and the server's data is let go.
func TestAnExpiredRemoteFileListIsReleased(t *testing.T) {
	options := testOptions(t)
	options.ClipboardFilePromises = func() bool { return true }
	options.SetClipboardFilePromises = func([]app.FilePromise, func()) error { return nil }
	remote := newPullingDesktop()
	state, session := newConfirmDesktopState(t, options, remote, true)

	remote.announce(false, true)
	state.pumpDesktop(session)
	state.Click(hitClipboardAllow)
	remote.mu.Lock()
	remote.list = desktop.ClipboardFileList{Version: 3, Files: []desktop.FileListing{{Name: "a.bin", Size: 1}}}
	remote.hasList = true
	remote.mu.Unlock()
	state.pumpDesktop(session)
	if len(remote.releasedVersions()) != 0 {
		t.Fatalf("the promised list was released too early: %v", remote.releasedVersions())
	}

	// A newer remote clipboard replaces the promised list.
	remote.announce(true, false)
	state.pumpDesktop(session)
	if got := remote.releasedVersions(); len(got) != 1 || got[0] != 3 {
		t.Fatalf("released %v, want the expired list's version", got)
	}
}

// pasteChords counts the remote's paste chords in the keys it received.
func pasteChords(keys []desktop.KeyEvent) int {
	count := 0
	for index, key := range keys {
		if key.Rune != 'v' || !key.Down {
			continue
		}
		if index > 0 && keys[index-1].Key == desktop.KeyControl && keys[index-1].Down {
			count++
		}
	}
	return count
}

// TestThePhysicalPasteOfFilesPressesTheKeyOnlyAfterTheOffer is the second
// review finding: the paste key follows the files only when they are on the
// remote clipboard, and it is pressed once.
func TestThePhysicalPasteOfFilesPressesTheKeyOnlyAfterTheOffer(t *testing.T) {
	remote := newFileDesktop()
	var paths []string
	state, _ := fileDesktopState(t, remote, true, Options{
		ClipboardFiles: func() ([]string, error) {
			if len(paths) == 0 {
				return nil, app.ErrNoFiles
			}
			return paths, nil
		},
		ClipboardText: func() (string, error) { return "", nil },
	})
	paths = copiedFiles(t, "a.txt")
	hit := state.activeTerminalFocusHit()

	state.Key(gfx.KeyEvent{Key: gfx.KeyControlLeft, Modifiers: gfx.ModifierControl, Target: hit})
	state.Key(gfx.KeyEvent{Text: "v", Modifiers: gfx.ModifierControl, Target: hit})
	state.Key(gfx.KeyEvent{Key: gfx.KeyControlLeft, Release: true, Target: hit})
	if pasteChords(remote.keys) != 0 {
		t.Fatalf("the paste key was sent before the files were offered: %+v", remote.keys)
	}
	waitForOffer(t, remote)
	waitUntil(t, state, "the paste", func() bool { return pasteChords(remote.keys) == 1 })
	if chords := pasteChords(remote.keys); chords != 1 {
		t.Fatalf("the paste sent %d chords, want one: %+v", chords, remote.keys)
	}
	if offered := remote.offered(); len(offered) != 1 || !slices.Equal(offered[0], paths) {
		t.Fatalf("offered %v, want the copied files", offered)
	}
}

// TestThePhysicalPasteSendsNoKeyWhenTheOfferFails: a refused channel leaves the
// remote clipboard as it was, so nothing is pasted.
func TestThePhysicalPasteSendsNoKeyWhenTheOfferFails(t *testing.T) {
	remote := newFileDesktop()
	remote.err = desktop.ErrClipboardNotReady
	var paths []string
	state, _ := fileDesktopState(t, remote, true, Options{
		ClipboardFiles: func() ([]string, error) {
			if len(paths) == 0 {
				return nil, app.ErrNoFiles
			}
			return paths, nil
		},
		ClipboardText: func() (string, error) { return "", nil },
	})
	paths = copiedFiles(t, "a.txt")
	hit := state.activeTerminalFocusHit()

	state.Key(gfx.KeyEvent{Key: gfx.KeyControlLeft, Modifiers: gfx.ModifierControl, Target: hit})
	state.Key(gfx.KeyEvent{Text: "v", Modifiers: gfx.ModifierControl, Target: hit})
	state.Key(gfx.KeyEvent{Key: gfx.KeyControlLeft, Release: true, Target: hit})
	waitForOffer(t, remote)
	waitUntil(t, state, "the offer to finish", func() bool { return !state.sessions[0].desk.files.busy() })
	if chords := pasteChords(remote.keys); chords != 0 {
		t.Fatalf("a failed offer pasted anyway: %+v", remote.keys)
	}
}

// TestThePhysicalPasteOfAPicturePressesTheKeyOnce: the picture is sent to the
// remote before the paste key, and the key is pressed once.
func TestThePhysicalPasteOfAPicturePressesTheKeyOnce(t *testing.T) {
	remote := newFileDesktop()
	var picture []byte
	state, _ := fileDesktopState(t, remote, true, Options{
		ClipboardText:     func() (string, error) { return "", nil },
		ClipboardImagePNG: func() ([]byte, error) { return picture, nil },
	})
	picture = redSquarePNG(t)
	hit := state.activeTerminalFocusHit()

	state.Key(gfx.KeyEvent{Key: gfx.KeyControlLeft, Modifiers: gfx.ModifierControl, Target: hit})
	state.Key(gfx.KeyEvent{Text: "v", Modifiers: gfx.ModifierControl, Target: hit})
	state.Key(gfx.KeyEvent{Key: gfx.KeyControlLeft, Release: true, Target: hit})
	if images := remote.offeredImages(); len(images) != 1 {
		t.Fatalf("the picture was not sent: %d", len(images))
	}
	if chords := pasteChords(remote.keys); chords != 1 {
		t.Fatalf("the paste sent %d chords, want one: %+v", chords, remote.keys)
	}
}

// TestThePhysicalPasteWithSharingOffTypesTheText keeps the documented
// fallback: with sharing off the clipboard does not cross, and a fresh local
// copy is typed on the remote instead.
func TestThePhysicalPasteWithSharingOffTypesTheText(t *testing.T) {
	remote := newFileDesktop()
	copied := "typed instead"
	state, _ := fileDesktopState(t, remote, false, Options{
		ClipboardText: func() (string, error) { return copied, nil },
	})
	hit := state.activeTerminalFocusHit()

	state.ClipboardChanged()
	state.Key(gfx.KeyEvent{Key: gfx.KeyControlLeft, Modifiers: gfx.ModifierControl, Target: hit})
	state.Key(gfx.KeyEvent{Text: "v", Modifiers: gfx.ModifierControl, Target: hit})
	state.Key(gfx.KeyEvent{Key: gfx.KeyControlLeft, Release: true, Target: hit})
	if typed := remote.typedTexts(); len(typed) != 1 || typed[0] != copied {
		t.Fatalf("typed = %v, want [%q]", typed, copied)
	}
	if chords := pasteChords(remote.keys); chords != 0 {
		t.Fatalf("the remote clipboard was pasted with sharing off: %+v", remote.keys)
	}
}
