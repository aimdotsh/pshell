// Modified for pshell in 2026 under the Apache License, Version 2.0.

package workbench

import (
	"errors"
	"fmt"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/keymap"
	"github.com/vivaui/viva/ui"
	"pshell/internal/desktop"
)

// clipboardAllowID is the Allow control of the question on screen.
func clipboardAllowID(state *State) gfx.ID {
	return hitDesktopClipboardAllowFor.At(int(state.desktopClipboard[0].id))
}

// clipboardCancelID is the Cancel control of the question on screen.
func clipboardCancelID(state *State) gfx.ID {
	return hitDesktopClipboardCancelFor.At(int(state.desktopClipboard[0].id))
}

// clipboardSessionAllowID is the "allow for this session" control.
func clipboardSessionAllowID(state *State) gfx.ID {
	return hitDesktopClipboardAllowSessionFor.At(int(state.desktopClipboard[0].id))
}

// clipboardHostAllowID is the "allow for this host" control.
func clipboardHostAllowID(state *State) gfx.ID {
	return hitDesktopClipboardAllowHostFor.At(int(state.desktopClipboard[0].id))
}

// allowDesktopClipboard answers the pending transfer question with Allow,
// when one is on screen. Tests that exercise the transfer itself use it to get
// past the question the new confirmation asks first.
func allowDesktopClipboard(t testing.TB, state *State) {
	t.Helper()
	if state.modal == modalDesktopClipboard && state.currentDesktopClipboard() != nil {
		state.Click(clipboardAllowID(state))
	}
}

// refuseDesktopClipboard answers the pending transfer question with Cancel.
func refuseDesktopClipboard(t testing.TB, state *State) {
	t.Helper()
	if state.modal == modalDesktopClipboard && state.currentDesktopClipboard() != nil {
		state.Click(clipboardCancelID(state))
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
// be asked for its content, as an RDP session does: a pull is bound to the
// announcement's generation at the protocol layer, and a delivered payload
// carries the generation its pull was made for.
type pullingDesktop struct {
	*promisingDesktop
	pmu            sync.Mutex
	hasText        bool
	hasFiles       bool
	version        uint64
	announced      bool
	text           string
	textGen        uint64
	hasTextGen     bool
	files          desktop.ReceivedFiles
	filesGen       uint64
	hasFilesGen    bool
	listGen        uint64
	listGeneration uint64
	textPulls      []uint64
	filesPulls     []uint64
	listPulls      []uint64
	pulledText     bool
	pulledFiles    bool
	pullRefused    bool
	pulledDeferred bool
	// pullErr 模拟协议层发送失败：一次拉取失败后，下一次仍能成功。
	pullErr bool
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

func (s *pullingDesktop) PullRemoteClipboardText(version uint64) error {
	s.pmu.Lock()
	if version != s.version {
		s.pullRefused = true
		s.pmu.Unlock()
		return desktop.ErrClipboardAnnouncementChanged
	}
	if s.pullErr {
		s.pmu.Unlock()
		return errors.New("the request could not be sent")
	}
	s.textPulls = append(s.textPulls, version)
	s.pulledText = true
	s.pmu.Unlock()
	return nil
}

func (s *pullingDesktop) PullRemoteClipboardFiles(deferred bool, version uint64) error {
	s.pmu.Lock()
	if version != s.version {
		s.pullRefused = true
		s.pmu.Unlock()
		return desktop.ErrClipboardAnnouncementChanged
	}
	if deferred {
		s.listPulls = append(s.listPulls, version)
	} else {
		s.filesPulls = append(s.filesPulls, version)
	}
	s.pulledFiles, s.pulledDeferred = true, deferred
	s.pmu.Unlock()
	return nil
}

// DownloadRemoteFileList 是承诺不可用时的暂存下载：它的文件属于列表被读取时的
// 公告代次。
func (s *pullingDesktop) DownloadRemoteFileList(version, generation uint64) error {
	s.pmu.Lock()
	if generation != 0 && generation != s.listGeneration {
		s.pmu.Unlock()
		return desktop.ErrClipboardAnnouncementChanged
	}
	s.downloads = append(s.downloads, version)
	s.downloadGenerations = append(s.downloadGenerations, generation)
	s.filesPulls = append(s.filesPulls, generation)
	s.pmu.Unlock()
	return nil
}

func (s *pullingDesktop) pop(queue *[]uint64) uint64 {
	if len(*queue) == 0 {
		return 0
	}
	generation := (*queue)[0]
	*queue = (*queue)[1:]
	return generation
}

// deliverText is the remote's text arriving for the pull at the front of the
// queue.
func (s *pullingDesktop) deliverText(text string) {
	s.pmu.Lock()
	s.text, s.textGen, s.hasTextGen = text, s.pop(&s.textPulls), true
	s.pmu.Unlock()
}

// deliverTextAs delivers text tagged with a generation of the caller's choosing,
// as a callback that belongs to an older transfer would.
func (s *pullingDesktop) deliverTextAs(text string, generation uint64) {
	s.pmu.Lock()
	s.text, s.textGen, s.hasTextGen = text, generation, true
	s.pmu.Unlock()
}

func (s *pullingDesktop) RemoteClipboardWithGeneration() (string, uint64, bool) {
	s.pmu.Lock()
	defer s.pmu.Unlock()
	if !s.hasTextGen {
		return "", 0, false
	}
	s.hasTextGen = false
	return s.text, s.textGen, true
}

// deliverFiles is the remote's files arriving for the pull at the front of the
// queue.
func (s *pullingDesktop) deliverFiles(files desktop.ReceivedFiles) {
	s.pmu.Lock()
	s.files, s.filesGen, s.hasFilesGen = files, s.pop(&s.filesPulls), true
	s.pmu.Unlock()
}

func (s *pullingDesktop) RemoteFilesWithGeneration() (desktop.ReceivedFiles, uint64, bool) {
	s.pmu.Lock()
	defer s.pmu.Unlock()
	if !s.hasFilesGen {
		return desktop.ReceivedFiles{}, 0, false
	}
	s.hasFilesGen = false
	return s.files, s.filesGen, true
}

// deliverList is the remote's deferred file list arriving for its pull.
func (s *pullingDesktop) deliverList(list desktop.ClipboardFileList) {
	s.pmu.Lock()
	generation := s.pop(&s.listPulls)
	list.Generation = generation
	s.list, s.listGen, s.listGeneration, s.hasList = list, generation, generation, true
	s.pmu.Unlock()
}

func (s *pullingDesktop) RemoteFileListWithGeneration() (desktop.ClipboardFileList, uint64, bool) {
	s.pmu.Lock()
	defer s.pmu.Unlock()
	if !s.hasList {
		return desktop.ClipboardFileList{}, 0, false
	}
	s.hasList = false
	list, generation := s.list, s.listGen
	return list, generation, true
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

	state.Click(clipboardAllowID(state))
	if offered := remote.offered(); len(offered) != 1 || offered[0] != "secret" {
		t.Fatalf("offered %v after allow, want [secret]", offered)
	}
}

// TestAllowOnceStillAsksForTheNextTransfer: a one-time allow is not remembered,
// so a later automatic transfer of new content asks again.
func TestAllowOnceStillAsksForTheNextTransfer(t *testing.T) {
	remote := &clippingDesktop{followingDesktop: newFollowingDesktop(64, 48, false)}
	text := "first"
	state, _ := newConfirmDesktopState(t, Options{
		ClipboardText: func() (string, error) { return text, nil },
	}, remote, true)

	state.ClipboardChanged()
	state.Wake()
	if state.currentDesktopClipboard() == nil {
		t.Fatal("the first transfer was not asked about")
	}
	state.Click(clipboardAllowID(state))
	if offered := remote.offered(); len(offered) != 1 || offered[0] != "first" {
		t.Fatalf("offered %v after allow once, want [first]", offered)
	}

	text = "second"
	state.ClipboardChanged()
	state.Wake()
	if state.currentDesktopClipboard() == nil {
		t.Fatal("allow once was remembered as a standing grant")
	}
	if offered := remote.offered(); len(offered) != 1 {
		t.Fatalf("a standing grant sent %v before confirmation", offered)
	}
}

// TestAllowingTheSessionSkipsLaterTransfersUntilSharingOff: "allow for this
// session" covers the rest of the connection in both directions, and turning
// the sharing switch off (or on again) withdraws it so the next transfer asks.
func TestAllowingTheSessionSkipsLaterTransfersUntilSharingOff(t *testing.T) {
	remote := &syncedTestDesktop{fileDesktop: newFileDesktop(), ready: true}
	text := "opened"
	state, session := fileDesktopState(t, remote, true, Options{
		ClipboardText: func() (string, error) { return text, nil },
	})

	text = "first"
	state.ClipboardChanged()
	state.Wake()
	if state.currentDesktopClipboard() == nil {
		t.Fatal("the transfer was not asked about")
	}
	state.Click(clipboardSessionAllowID(state))
	if got := remote.sentTexts(); len(got) == 0 || got[len(got)-1] != "first" {
		t.Fatalf("the allowed transfer sent %v, want first", got)
	}
	if !session.desk.clipboardSessionAllowed {
		t.Fatal("the session grant was not remembered")
	}

	text = "second"
	state.ClipboardChanged()
	state.Wake()
	if state.currentDesktopClipboard() != nil {
		t.Fatalf("the session grant asked again: %+v", state.desktopClipboard)
	}
	if got := remote.sentTexts(); len(got) == 0 || got[len(got)-1] != "second" {
		t.Fatalf("the granted transfer sent %v, want second", got)
	}

	state.setDesktopQuality(session, func(host *Host) { host.Clipboard = false })
	if session.desk.clipboardSessionAllowed {
		t.Fatal("the session grant survived the sharing switch")
	}
	state.setDesktopQuality(session, func(host *Host) { host.Clipboard = true })
	if state.currentDesktopClipboard() == nil {
		t.Fatalf("sharing on asked nothing after the grant was withdrawn: %+v", state.desktopClipboard)
	}
}

// TestSessionGrantDoesNotSurviveAReconnect: the session grant belongs to one
// connection; the view a new connection gets starts without it, so the next
// transfer asks again.
func TestSessionGrantDoesNotSurviveAReconnect(t *testing.T) {
	remote := &syncedTestDesktop{fileDesktop: newFileDesktop(), ready: true}
	state, session := fileDesktopState(t, remote, true, testOptions(t))
	if session.desk == nil {
		t.Fatal("no desktop view to reconnect")
	}
	session.desk.clipboardSessionAllowed = true
	state.endDesktop(session)
	state.openDesktop(session)
	if session.desk == nil || session.desk.clipboardSessionAllowed {
		t.Fatal("a new connection inherited the session grant")
	}
}

// TestAllowingTheHostSavesTheGrantAndStopsAsking: "allow for this host" is
// written with the host, survives the transport round trip, skips later
// transfers, and unchecking it in the host editor restores the question at once.
func TestAllowingTheHostSavesTheGrantAndStopsAsking(t *testing.T) {
	remote := &syncedTestDesktop{fileDesktop: newFileDesktop(), ready: true}
	text := "opened"
	state, session := fileDesktopState(t, remote, true, Options{
		ClipboardText: func() (string, error) { return text, nil },
	})

	text = "first"
	state.ClipboardChanged()
	state.Wake()
	if state.currentDesktopClipboard() == nil {
		t.Fatal("the transfer was not asked about")
	}
	state.Click(clipboardHostAllowID(state))
	index := state.hostIndex(session.HostID)
	if index < 0 || !state.hosts[index].ClipboardAllow {
		t.Fatal("allow for this host was not saved with the host")
	}
	saved := state.hosts[index].transport()
	if !saved.ClipboardAllow {
		t.Fatal("the host grant was not written to the saved transport")
	}
	var restored Host
	if !restored.applyTransport(saved) || !restored.ClipboardAllow {
		t.Fatal("the host grant did not survive the transport round trip")
	}

	text = "second"
	state.ClipboardChanged()
	state.Wake()
	if state.currentDesktopClipboard() != nil {
		t.Fatalf("the host grant asked again: %+v", state.desktopClipboard)
	}
	if got := remote.sentTexts(); len(got) == 0 || got[len(got)-1] != "second" {
		t.Fatalf("the granted transfer sent %v, want second", got)
	}

	// The host editor's save path: the grant is withdrawn on the host, written
	// back, and the open session stops trusting it immediately.
	previous := state.hosts[index]
	updated := previous
	updated.ClipboardAllow = false
	state.replaceHost(index, previous, updated)
	state.save()
	if session.desk.clipboardHostAllowed {
		t.Fatal("the withdrawn host grant stayed in the connected session")
	}
	if state.hosts[index].transport().ClipboardAllow {
		t.Fatal("the withdrawn host grant was still written to the transport")
	}
	text = "third"
	state.ClipboardChanged()
	state.Wake()
	if state.currentDesktopClipboard() == nil {
		t.Fatal("a withdrawn host grant still skipped the question")
	}
}

// TestHostEditorShowsAndWithdrawsTheClipboardGrant: the host form loads the
// saved grant into its clipboard row and writes the row back, so unchecking it
// is how the grant is withdrawn.
func TestHostEditorShowsAndWithdrawsTheClipboardGrant(t *testing.T) {
	state := newTestState(t, testOptions(t))
	state.editor.reset()
	state.editor.setProtocol(protocolRDP)
	state.editor.load(Host{Label: "win", Address: "win.example.com", User: "alice", Protocol: protocolRDP, Clipboard: true, ClipboardAllow: true})
	if !state.editor.allowClipboardHost {
		t.Fatal("the host form did not show the saved clipboard grant")
	}
	state.editor.allowClipboardHost = false
	if state.editor.host(7).ClipboardAllow {
		t.Fatal("unchecking the grant was not written back to the host")
	}
}

// TestSessionAndHostGrantsCoverRemoteTransfers: a grant is for both directions,
// so a remote clipboard announced afterwards is read without another question.
func TestSessionAndHostGrantsCoverRemoteTransfers(t *testing.T) {
	for _, grant := range []struct {
		name  string
		apply func(*desktopView)
	}{
		{"session", func(view *desktopView) { view.clipboardSessionAllowed = true }},
		{"host", func(view *desktopView) { view.clipboardHostAllowed = true }},
	} {
		t.Run(grant.name, func(t *testing.T) {
			remote := newPullingDesktop()
			state, session := newConfirmDesktopState(t, testOptions(t), remote, true)
			grant.apply(session.desk)
			remote.announce(true, false)
			state.pumpDesktop(session)
			if state.currentDesktopClipboard() != nil {
				t.Fatalf("the %s grant asked before reading the remote text", grant.name)
			}
			if !remote.readText() {
				t.Fatalf("the %s grant did not allow the remote text to be read", grant.name)
			}
		})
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
	state.Click(clipboardCancelID(state))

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
	state.Click(clipboardAllowID(state))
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
	state.Click(clipboardAllowID(state))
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
	state.Click(clipboardAllowID(state))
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
	state.Click(clipboardCancelID(state))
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
	state.Click(clipboardAllowID(state))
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
	state.Click(clipboardAllowID(state))
	if len(promises) != 2 || promises[0].Name != "big.bin" {
		t.Fatalf("promised %+v after allow", promises)
	}

	// A refusal releases the server's list instead of keeping it.
	remote.mu.Lock()
	remote.list = desktop.ClipboardFileList{Version: 10, Files: []desktop.FileListing{{Name: "b.bin", Size: 1}}}
	remote.hasList = true
	remote.mu.Unlock()
	state.pumpDesktop(session)
	state.Click(clipboardCancelID(state))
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
	state.Click(clipboardAllowID(state))
	if offered := remote.sentTexts(); len(offered) != 1 || offered[0] != "after toggle" {
		t.Fatalf("offered %v after allow, want [after toggle]", offered)
	}
	// The choice is the host's, saved the same way as before.
	if index := state.hostIndex(session.HostID); index < 0 || !state.hosts[index].Clipboard {
		t.Fatal("the switch was not saved with the host")
	}
}

// TestDesktopClipboardConfirmationDrawsAllowAndCancel: the dialog offers a
// one-time allow, the two standing grants and a cancel, and schedules no
// background work. The grants are choices the user must click; painting the
// dialog grants nothing by itself.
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
	if _, ok := hitByID(&canvas, clipboardAllowID(state)); !ok {
		t.Fatal("confirmation dialog did not paint Allow once")
	}
	if _, ok := hitByID(&canvas, clipboardSessionAllowID(state)); !ok {
		t.Fatal("confirmation dialog did not paint Allow for this session")
	}
	if _, ok := hitByID(&canvas, clipboardHostAllowID(state)); !ok {
		t.Fatal("confirmation dialog did not paint Allow for this host")
	}
	if _, ok := hitByID(&canvas, clipboardCancelID(state)); !ok {
		t.Fatal("confirmation dialog did not paint Cancel")
	}
	if session := state.sessions[0].desk; session.clipboardSessionAllowed || session.clipboardHostAllowed {
		t.Fatal("painting the dialog granted a transfer")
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
	state.Click(clipboardCancelID(state))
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
	state.Click(clipboardAllowID(state))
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
	state.Click(clipboardCancelID(state))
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
	state.Click(clipboardAllowID(state))
	read, deferred := remote.readFiles()
	if !read || deferred {
		t.Fatalf("the allowed transfer asked for files: read=%v deferred=%v", read, deferred)
	}
	remote.deliverFiles(desktop.ReceivedFiles{Paths: []string{"/staged/a.txt"}, Files: 1})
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
	state.Click(clipboardAllowID(state))
	read, deferred := remote.readFiles()
	if !read || !deferred {
		t.Fatalf("the allowed transfer asked for the list: read=%v deferred=%v", read, deferred)
	}
	// The server answers the request with the list.
	remote.deliverList(desktop.ClipboardFileList{Version: 4, Files: []desktop.FileListing{{Name: "a.bin", Size: 3}}})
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
	state.Click(clipboardAllowID(state))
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
	state.Click(clipboardAllowID(state))
	if !first.readText() {
		t.Fatal("the first session's transfer did not run")
	}
	if second.readText() {
		t.Fatal("the second session's transfer ran too early")
	}
	if state.currentDesktopClipboard() == nil {
		t.Fatal("the second question did not come up")
	}
	state.Click(clipboardAllowID(state))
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
	state.Click(clipboardAllowID(state))
	remote.deliverList(desktop.ClipboardFileList{Version: 3, Files: []desktop.FileListing{{Name: "a.bin", Size: 1}}})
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

// pasteChords counts the remote's paste chords in the keys it received: a v
// pressed while Control is held.
func pasteChords(keys []desktop.KeyEvent) int {
	count, control := 0, false
	for _, key := range keys {
		if key.Key == desktop.KeyControl {
			control = key.Down
			continue
		}
		if key.Rune == 'v' && key.Down && control {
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

// TestAPullRefusedForAReplacedAnnouncement: the announcement a question was
// asked about can be replaced before the user answers; the protocol layer
// refuses the pull then, so the newer clipboard is not read under the older
// approval.
func TestAPullRefusedForAReplacedAnnouncement(t *testing.T) {
	remote := newPullingDesktop()
	state, session := newConfirmDesktopState(t, testOptions(t), remote, true)

	remote.announce(true, false)
	state.pumpDesktop(session)
	// The remote's clipboard changes again before the question is answered.
	remote.announce(true, false)
	allowDesktopClipboard(t, state)
	if !remote.pullRefused {
		t.Fatal("the pull of a replaced announcement was not refused")
	}
	if state.status != state.messages.ClipboardTransferStaleFmt {
		t.Fatalf("status = %q, want the stale message", state.status)
	}
	if remote.readText() {
		t.Fatal("the replaced announcement's text was read")
	}
	// The newer announcement is asked about on its own.
	state.pumpDesktop(session)
	if state.currentDesktopClipboard() == nil {
		t.Fatal("the newer announcement was not asked about")
	}
}

// TestAResultOfAnotherGenerationIsNotApplied: a payload is applied only when it
// answers the pull that was allowed.
func TestAResultOfAnotherGenerationIsNotApplied(t *testing.T) {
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
	allowDesktopClipboard(t, state)
	// A callback that belongs to an older transfer arrives.
	remote.deliverTextAs("stale text", 999)
	state.pumpDesktop(session)
	if len(writes) != 0 {
		t.Fatalf("a result of another generation was applied: %q", writes)
	}
	// The payload of the allowed pull is.
	remote.deliverText("allowed text")
	state.pumpDesktop(session)
	if !slices.Equal(writes, []string{"allowed text"}) {
		t.Fatalf("writes = %q, want [allowed text]", writes)
	}
}

// TestAClickOnAReplacedDialogDoesNotAnswer: the controls act on the question
// they were painted for, so a click on a dialog that has since been replaced
// does not answer the one that took its place.
func TestAClickOnAReplacedDialogDoesNotAnswer(t *testing.T) {
	remote := newPullingDesktop()
	state, session := newConfirmDesktopState(t, testOptions(t), remote, true)

	remote.announce(true, false)
	state.pumpDesktop(session)
	oldAllow := clipboardAllowID(state)
	remote.announce(true, false)
	state.pumpDesktop(session)
	if len(state.desktopClipboard) != 1 {
		t.Fatalf("the question was not replaced: %+v", state.desktopClipboard)
	}
	// The old dialog's Allow is clicked after the replacement.
	state.Click(oldAllow)
	if remote.readText() {
		t.Fatal("the replaced dialog answered the newer question")
	}
	// The dialog on screen answers.
	state.Click(clipboardAllowID(state))
	if !remote.readText() {
		t.Fatal("the dialog on screen did not answer")
	}
}

// TestAFilePasteWaitsForItsOwnSupply: a paste chord pressed while another
// supply is running waits for its own supply, and an earlier supply finishing
// does not press its key.
func TestAFilePasteWaitsForItsOwnSupply(t *testing.T) {
	remote := newFileDesktop()
	remote.hold, remote.release = true, make(chan struct{})
	var clipboard []string
	state, _ := fileDesktopState(t, remote, true, Options{
		ClipboardFiles: func() ([]string, error) { return clipboard, nil },
		ClipboardText:  func() (string, error) { return "", nil },
	})
	hit := state.activeTerminalFocusHit()

	pressPaste := func() {
		state.Key(gfx.KeyEvent{Key: gfx.KeyControlLeft, Modifiers: gfx.ModifierControl, Target: hit})
		state.Key(gfx.KeyEvent{Text: "v", Modifiers: gfx.ModifierControl, Target: hit})
		state.Key(gfx.KeyEvent{Text: "v", Release: true, Target: hit})
		state.Key(gfx.KeyEvent{Key: gfx.KeyControlLeft, Release: true, Target: hit})
	}

	clipboard = copiedFiles(t, "a.txt")
	pressPaste()
	waitForOffer(t, remote)
	// A second paste while the first supply runs: it waits for its own.
	clipboard = copiedFiles(t, "b.txt")
	pressPaste()

	// The first supply finishes successfully; it presses nothing.
	close(remote.release)
	waitForOffer(t, remote)
	waitUntil(t, state, "both offers to finish", func() bool { return !state.sessions[0].desk.files.busy() })
	if chords := pasteChords(remote.keys); chords != 1 {
		t.Fatalf("the two supplies pressed %d paste chords, want the second one only: %+v", chords, remote.keys)
	}
}

// TestAFilePasteSendsNoKeyWhenItsOwnSupplyFails: a refused supply presses
// nothing, so the remote never pastes what it held before.
func TestAFilePasteSendsNoKeyWhenItsOwnSupplyFails(t *testing.T) {
	remote := newFileDesktop()
	var clipboard []string
	state, _ := fileDesktopState(t, remote, true, Options{
		ClipboardFiles: func() ([]string, error) { return clipboard, nil },
		ClipboardText:  func() (string, error) { return "", nil },
	})
	clipboard = copiedFiles(t, "a.txt")
	remote.err = desktop.ErrClipboardNotReady
	hit := state.activeTerminalFocusHit()

	state.Key(gfx.KeyEvent{Key: gfx.KeyControlLeft, Modifiers: gfx.ModifierControl, Target: hit})
	state.Key(gfx.KeyEvent{Text: "v", Modifiers: gfx.ModifierControl, Target: hit})
	state.Key(gfx.KeyEvent{Key: gfx.KeyControlLeft, Release: true, Target: hit})
	waitForOffer(t, remote)
	waitUntil(t, state, "the offer to finish", func() bool { return !state.sessions[0].desk.files.busy() })
	if chords := pasteChords(remote.keys); chords != 0 {
		t.Fatalf("a failed supply pasted anyway: %+v", remote.keys)
	}
}

// TestAFilePasteStartedBeforeSharingWasTurnedOffSendsNoKey: turning the sharing
// switch off revokes a paste that was waiting for its supply.
func TestAFilePasteStartedBeforeSharingWasTurnedOffSendsNoKey(t *testing.T) {
	remote := newFileDesktop()
	remote.hold, remote.release = true, make(chan struct{})
	var clipboard []string
	state, session := fileDesktopState(t, remote, true, Options{
		ClipboardFiles: func() ([]string, error) { return clipboard, nil },
		ClipboardText:  func() (string, error) { return "", nil },
	})
	clipboard = copiedFiles(t, "a.txt")
	hit := state.activeTerminalFocusHit()

	state.Key(gfx.KeyEvent{Key: gfx.KeyControlLeft, Modifiers: gfx.ModifierControl, Target: hit})
	state.Key(gfx.KeyEvent{Text: "v", Modifiers: gfx.ModifierControl, Target: hit})
	state.Key(gfx.KeyEvent{Key: gfx.KeyControlLeft, Release: true, Target: hit})
	waitForOffer(t, remote)

	// Sharing goes off while the supply runs.
	state.setDesktopQuality(session, func(host *Host) { host.Clipboard = false })
	close(remote.release)
	waitUntil(t, state, "the offer to finish", func() bool { return !session.desk.files.busy() })
	if chords := pasteChords(remote.keys); chords != 0 {
		t.Fatalf("a paste revoked by the switch pasted anyway: %+v", remote.keys)
	}
}

// TestARepeatOfThePasteChordIsConsumedWhileSupplying: holding the chord down
// must not forward its repeats to the remote while the supply is running.
func TestARepeatOfThePasteChordIsConsumedWhileSupplying(t *testing.T) {
	remote := newFileDesktop()
	remote.hold, remote.release = true, make(chan struct{})
	var clipboard []string
	state, _ := fileDesktopState(t, remote, true, Options{
		ClipboardFiles: func() ([]string, error) { return clipboard, nil },
		ClipboardText:  func() (string, error) { return "", nil },
	})
	clipboard = copiedFiles(t, "a.txt")
	hit := state.activeTerminalFocusHit()

	state.Key(gfx.KeyEvent{Key: gfx.KeyControlLeft, Modifiers: gfx.ModifierControl, Target: hit})
	state.Key(gfx.KeyEvent{Text: "v", Modifiers: gfx.ModifierControl, Target: hit})
	// The key is held down: the repeats it generates must not reach the remote.
	for range 3 {
		state.Key(gfx.KeyEvent{Text: "v", Modifiers: gfx.ModifierControl, Repeat: true, Target: hit})
	}
	if chords := pasteChords(remote.keys); chords != 0 {
		t.Fatalf("a repeat pasted while the supply was running: %+v", remote.keys)
	}
	close(remote.release)
	waitUntil(t, state, "the paste", func() bool { return pasteChords(remote.keys) == 1 })
	if chords := pasteChords(remote.keys); chords != 1 {
		t.Fatalf("the supply pressed %d paste chords, want one", chords)
	}
}

// TestTheDirectMetaPasteOfAPicturePressesRemoteControlV: a Cmd+V whose picture
// this side supplies is consumed, and one remote Ctrl+V is pressed, so the
// remote never sees a pasted Meta+V.
func TestTheDirectMetaPasteOfAPicturePressesRemoteControlV(t *testing.T) {
	remote := newFileDesktop()
	var picture []byte
	state, _ := fileDesktopState(t, remote, true, Options{
		ClipboardText:     func() (string, error) { return "", nil },
		ClipboardImagePNG: func() ([]byte, error) { return picture, nil },
	})
	picture = redSquarePNG(t)
	hit := state.activeTerminalFocusHit()

	state.Key(gfx.KeyEvent{Key: gfx.KeyMetaLeft, Modifiers: gfx.ModifierMeta, Target: hit})
	state.Key(gfx.KeyEvent{Text: "v", Modifiers: gfx.ModifierMeta, Target: hit})
	state.Key(gfx.KeyEvent{Key: gfx.KeyMetaLeft, Release: true, Target: hit})

	if images := remote.offeredImages(); len(images) != 1 {
		t.Fatalf("the picture was not sent: %d", len(images))
	}
	if chords := pasteChords(remote.keys); chords != 1 {
		t.Fatalf("the paste sent %d chords, want one remote Ctrl+V: %+v", chords, remote.keys)
	}
	// No v went to the remote while Meta was held: the last Meta event before
	// each v down is a release, and Control comes after it.
	for index, key := range remote.keys {
		if key.Rune != 'v' || !key.Down {
			continue
		}
		controlSeen := false
		for _, earlier := range remote.keys[:index] {
			if earlier.Key == desktop.KeyMeta && earlier.Down {
				controlSeen = false
				continue
			}
			if earlier.Key == desktop.KeyControl && earlier.Down {
				controlSeen = true
			}
		}
		if !controlSeen {
			t.Fatalf("a v was sent without Control held after Meta went up: %+v", remote.keys)
		}
	}
}

// TestLegacyFilePromptsFollowTheLifecycleRules: the file questions of a backend
// that delivers by itself are bound to the session and the sharing state like
// every other one.
func TestLegacyFilePromptsFollowTheLifecycleRules(t *testing.T) {
	remote := newFileDesktop()
	options := testOptions(t)
	options.SetClipboardFiles = func([]string) error { return nil }
	state, session := newConfirmDesktopState(t, options, remote, true)
	// The host shares, so the switch can revoke what it allowed.
	session.host = Host{Protocol: protocolRDP, Clipboard: true}

	deliver := func() {
		state.receiveDesktopFiles(session.desk, desktop.ReceivedFiles{
			Paths: []string{"/staged/file.bin"}, Files: 1,
		})
	}

	// A newer delivery replaces the older question of the same session.
	deliver()
	deliver()
	if len(state.desktopClipboard) != 1 {
		t.Fatalf("the older file question was not replaced: %+v", state.desktopClipboard)
	}
	// Turning sharing off revokes it.
	state.setDesktopQuality(session, func(host *Host) { host.Clipboard = false })
	if len(state.desktopClipboard) != 0 {
		t.Fatalf("the file question survived the switch: %+v", state.desktopClipboard)
	}

	// The queue is bounded: with more sessions asking than it holds, the oldest
	// question is dropped.
	var sessions []*Session
	for index := range maxDesktopClipboardPrompts + 1 {
		view := newDesktopView(remote, true)
		state.sessions = append(state.sessions, Session{ID: uint32(200 + index), Address: fmt.Sprintf("queue-%d.test:3389", index), desk: view})
		sessions = append(sessions, &state.sessions[len(state.sessions)-1])
	}
	for _, bound := range sessions {
		state.receiveDesktopFiles(bound.desk, desktop.ReceivedFiles{Paths: []string{"/staged/file.bin"}, Files: 1})
	}
	if len(state.desktopClipboard) != maxDesktopClipboardPrompts {
		t.Fatalf("the queue kept %d questions, want %d", len(state.desktopClipboard), maxDesktopClipboardPrompts)
	}
	for index, prompt := range state.desktopClipboard {
		if prompt.sessionID == sessions[0].ID {
			t.Fatal("the oldest question was not dropped")
		}
		if index > 0 && prompt.sessionID == state.desktopClipboard[index-1].sessionID {
			t.Fatal("the same question is queued twice")
		}
	}
}

// TestARefusedPullLeavesTheNextOneWorking: a pull whose request could not be
// sent is a failure, not a verdict; the next announcement's pull still works
// and its content is applied.
func TestARefusedPullLeavesTheNextOneWorking(t *testing.T) {
	var writes []string
	options := testOptions(t)
	options.SetClipboardText = func(value string) error {
		writes = append(writes, value)
		return nil
	}
	remote := newPullingDesktop()
	remote.pullErr = true
	state, session := newConfirmDesktopState(t, options, remote, true)

	remote.announce(true, false)
	state.pumpDesktop(session)
	allowDesktopClipboard(t, state)
	if len(writes) != 0 {
		t.Fatalf("a failed pull delivered content anyway: %q", writes)
	}
	// The next announcement pulls afresh, and succeeds.
	remote.pullErr = false
	remote.announce(true, false)
	state.pumpDesktop(session)
	allowDesktopClipboard(t, state)
	remote.deliverText("after the failure")
	state.pumpDesktop(session)
	if !slices.Equal(writes, []string{"after the failure"}) {
		t.Fatalf("writes = %q, want the content of the next pull", writes)
	}
}

// TestAVersionedListFallsBackToADownloadAndUpdatesTheClipboard: where the
// promise cannot be installed, the allowed list is downloaded under the
// generation it was read for, and the downloaded files reach the local
// clipboard.
func TestAVersionedListFallsBackToADownloadAndUpdatesTheClipboard(t *testing.T) {
	var put [][]string
	options := testOptions(t)
	options.ClipboardFilePromises = func() bool { return true }
	options.SetClipboardFilePromises = func([]app.FilePromise, func()) error {
		return errors.New("the shell cannot take this tree")
	}
	options.SetClipboardFiles = func(paths []string) error {
		put = append(put, append([]string(nil), paths...))
		return nil
	}
	remote := newPullingDesktop()
	state, session := newConfirmDesktopState(t, options, remote, true)

	remote.announce(false, true)
	state.pumpDesktop(session)
	allowDesktopClipboard(t, state)
	// The list arrives; the promise is refused, so the list is downloaded.
	remote.deliverList(desktop.ClipboardFileList{Version: 6, Files: []desktop.FileListing{{Name: "a.bin", Size: 2}}})
	state.pumpDesktop(session)
	if got := remote.downloadedVersions(); len(got) != 1 || got[0] != 6 {
		t.Fatalf("downloaded %v releases %v, want the list's version", got, remote.releasedVersions())
	}
	// The download belongs to the announcement the pull was allowed for.
	generations := remote.downloadedGenerations()
	if len(generations) != 1 || generations[0] == 0 || generations[0] != state.sessions[0].desk.announcementVersion {
		t.Fatalf("the download carries generations %v, want the pull's", generations)
	}
	remote.deliverFiles(desktop.ReceivedFiles{Paths: []string{"/staged/a.bin"}, Files: 1})
	state.pumpDesktop(session)
	if len(put) != 1 || put[0][0] != "/staged/a.bin" {
		t.Fatalf("put = %v, want the downloaded file", put)
	}
}

// waitSupplyFinished waits for the offer goroutine to finish without waking
// the window, so its result stays unpicked up: the window a paste press binds
// to.
func waitSupplyFinished(t *testing.T, session *Session) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for session.desk.files.runningForTest() && time.Now().Before(deadline) {
		time.Sleep(time.Millisecond)
	}
	if session.desk.files.runningForTest() {
		t.Fatal("the supply never finished")
	}
}

// supplyFinishedButUnshown offers the files named key without a paste and
// returns with its result not yet picked up.
func supplyFinishedButUnshown(t *testing.T, state *State, session *Session, clipboard *[]string, name string) {
	t.Helper()
	*clipboard = copiedFiles(t, name)
	state.ClipboardChanged()
	state.syncClipboard(session.desk)
	allowDesktopClipboard(t, state)
	waitForOffer(t, remoteOf(t, session))
	waitSupplyFinished(t, session)
}

// remoteOf finds the fake the session was built with.
func remoteOf(t *testing.T, session *Session) *fileDesktop {
	t.Helper()
	if remote, ok := session.desk.session.(*fileDesktop); ok {
		return remote
	}
	t.Fatal("the session does not hold the expected desktop")
	return nil
}

// TestAPasteBoundToAFinishedSupplyPressesOnce: a paste pressed while a supply's
// result has not been picked up yet follows that supply, and presses once its
// result lands. A later supply takes the remote clipboard without pressing
// again.
func TestAPasteBoundToAFinishedSupplyPressesOnce(t *testing.T) {
	remote := newFileDesktop()
	var clipboard []string
	state, session := fileDesktopState(t, remote, true, Options{
		ClipboardFiles: func() ([]string, error) { return clipboard, nil },
		ClipboardText:  func() (string, error) { return "", nil },
	})

	supplyFinishedButUnshown(t, state, session, &clipboard, "a.txt")
	if !state.physicalPaste(session.desk, false, "v") {
		t.Fatal("the paste was not taken over")
	}
	if session.desk.files.pendingPasteSeq == 0 {
		t.Fatal("the paste was not bound to the finished supply")
	}
	state.Wake()
	if chords := pasteChords(remote.keys); chords != 1 {
		t.Fatalf("the paste pressed %d chords, want one: %+v", chords, remote.keys)
	}
	if got := session.desk.files.readyKey; got != filesKey(clipboard) {
		t.Fatalf("readyKey = %q, want the supply's", got)
	}

	// Copying something else supplies it in its own turn, without a chord.
	clipboard = copiedFiles(t, "b.txt")
	state.ClipboardChanged()
	state.syncClipboard(session.desk)
	allowDesktopClipboard(t, state)
	waitForOffer(t, remote)
	waitUntil(t, state, "the newer supply to finish", func() bool { return !session.desk.files.busy() })
	if chords := pasteChords(remote.keys); chords != 1 {
		t.Fatalf("the newer supply pressed another chord: %+v", remote.keys)
	}
	if got := session.desk.files.readyKey; got != filesKey(clipboard) {
		t.Fatalf("readyKey = %q, want the newer supply's", got)
	}
	if session.desk.files.sentKey != filesKey(clipboard) {
		t.Fatalf("sentKey = %q, want the newer supply's key", session.desk.files.sentKey)
	}
}

// TestAPasteIsRevokedWhenANewerSupplyOverridesIt: a paste bound to a supply
// whose result is superseded, in the same batch, by a newer successful supply
// is revoked instead of pasting what the remote clipboard no longer holds.
func TestAPasteIsRevokedWhenANewerSupplyOverridesIt(t *testing.T) {
	remote := newFileDesktop()
	var clipboard []string
	state, session := fileDesktopState(t, remote, true, Options{
		ClipboardFiles: func() ([]string, error) { return clipboard, nil },
		ClipboardText:  func() (string, error) { return "", nil },
	})

	supplyFinishedButUnshown(t, state, session, &clipboard, "a.txt")
	if !state.physicalPaste(session.desk, false, "v") {
		t.Fatal("the paste was not taken over")
	}
	// A newer supply succeeds before the bound result is picked up, so one
	// batch carries both.
	remote.hold, remote.release = true, make(chan struct{})
	clipboard = copiedFiles(t, "b.txt")
	state.ClipboardChanged()
	state.syncClipboard(session.desk)
	allowDesktopClipboard(t, state)
	waitForOffer(t, remote)
	close(remote.release)
	// Both results land in one batch: the paste is consumed with the bound
	// supply's result only after the newer one is known to have succeeded.
	deadline := time.Now().Add(5 * time.Second)
	for (session.desk.files.pendingResultsForTest() < 2 || session.desk.files.runningForTest()) && time.Now().Before(deadline) {
		time.Sleep(time.Millisecond)
	}
	waitUntil(t, state, "both offers to finish", func() bool { return !session.desk.files.busy() })
	if chords := pasteChords(remote.keys); chords != 0 {
		t.Fatalf("an overridden paste pressed %d chords: %+v", chords, remote.keys)
	}
	if got := session.desk.files.readyKey; got != filesKey(clipboard) {
		t.Fatalf("readyKey = %q, want the newer supply's", got)
	}
	if session.desk.files.sentKey != filesKey(clipboard) {
		t.Fatalf("sentKey = %q, want the newer supply's key", session.desk.files.sentKey)
	}
}

// TestAPlainVIsTypedAndReleased: an ordinary v is not a paste chord; its press
// and its release both reach the remote, which is left with no key held.
func TestAPlainVIsTypedAndReleased(t *testing.T) {
	remote := newFileDesktop()
	state, _ := fileDesktopState(t, remote, true, Options{})
	hit := state.activeTerminalFocusHit()
	state.Key(gfx.KeyEvent{Text: "v", Target: hit})
	state.Key(gfx.KeyEvent{Text: "v", Release: true, Target: hit})
	want := []desktop.KeyEvent{{Rune: 'v', Down: true}, {Rune: 'v', Down: false}}
	if !slices.Equal(remote.keys, want) {
		t.Fatalf("keys = %+v, want a plain v press and release", remote.keys)
	}
}

// TestAForwardedPasteReleaseReachesTheRemote: the key-up of a paste the remote
// performs itself is not swallowed with a taken-over chord's.
func TestAForwardedPasteReleaseReachesTheRemote(t *testing.T) {
	remote := newFileDesktop()
	clipboard := "shared text"
	state, _ := fileDesktopState(t, remote, true, Options{
		ClipboardText: func() (string, error) { return clipboard, nil },
	})
	hit := state.activeTerminalFocusHit()
	state.ClipboardChanged()
	state.Key(gfx.KeyEvent{Key: gfx.KeyControlLeft, Modifiers: gfx.ModifierControl, Target: hit})
	state.Key(gfx.KeyEvent{Text: "v", Modifiers: gfx.ModifierControl, Target: hit})
	state.Key(gfx.KeyEvent{Text: "v", Release: true, Target: hit})
	state.Key(gfx.KeyEvent{Key: gfx.KeyControlLeft, Release: true, Target: hit})
	want := []desktop.KeyEvent{
		{Key: desktop.KeyControl, Down: true},
		{Rune: 'v', Down: true},
		{Rune: 'v', Down: false},
		{Key: desktop.KeyControl, Down: false},
	}
	if !slices.Equal(remote.keys, want) {
		t.Fatalf("keys = %+v, want the forwarded paste chord with its release", remote.keys)
	}
}

// TestTheDirectMetaPasteOfTextPressesRemoteControlV: a Cmd+V whose text this
// side supplied is consumed, and one remote Ctrl+V is pressed, so the remote
// never sees a pasted Meta+V.
func TestTheDirectMetaPasteOfTextPressesRemoteControlV(t *testing.T) {
	remote := newFileDesktop()
	clipboard := "meta paste"
	state, _ := fileDesktopState(t, remote, true, Options{
		ClipboardText: func() (string, error) { return clipboard, nil },
	})
	hit := state.activeTerminalFocusHit()
	state.ClipboardChanged()
	state.Key(gfx.KeyEvent{Key: gfx.KeyMetaLeft, Modifiers: gfx.ModifierMeta, Target: hit})
	state.Key(gfx.KeyEvent{Text: "v", Modifiers: gfx.ModifierMeta, Target: hit})
	state.Key(gfx.KeyEvent{Text: "v", Release: true, Target: hit})
	state.Key(gfx.KeyEvent{Key: gfx.KeyMetaLeft, Release: true, Target: hit})
	if offered := remote.sentTexts(); len(offered) != 1 || offered[0] != clipboard {
		t.Fatalf("the text was not supplied: %v", offered)
	}
	if chords := pasteChords(remote.keys); chords != 1 {
		t.Fatalf("the paste sent %d chords, want one remote Ctrl+V: %+v", chords, remote.keys)
	}
}

// TestAModifierReleasedEarlyStillTypesAndReleases: a chord whose modifier went
// up before the key arrives is a plain key on the remote, press and release
// both, and nothing is swallowed.
func TestAModifierReleasedEarlyStillTypesAndReleases(t *testing.T) {
	remote := newFileDesktop()
	state, _ := fileDesktopState(t, remote, true, Options{})
	hit := state.activeTerminalFocusHit()
	state.Key(gfx.KeyEvent{Key: gfx.KeyControlLeft, Modifiers: gfx.ModifierControl, Target: hit})
	state.Key(gfx.KeyEvent{Key: gfx.KeyControlLeft, Release: true, Target: hit})
	state.Key(gfx.KeyEvent{Text: "v", Modifiers: gfx.ModifierControl, Target: hit})
	state.Key(gfx.KeyEvent{Text: "v", Release: true, Target: hit})
	want := []desktop.KeyEvent{
		{Key: desktop.KeyControl, Down: true},
		{Key: desktop.KeyControl, Down: false},
		{Rune: 'v', Down: true},
		{Rune: 'v', Down: false},
	}
	if !slices.Equal(remote.keys, want) {
		t.Fatalf("keys = %+v, want the plain key press and release", remote.keys)
	}
}

// TestThePasteKeyWaitsForItsSupplyToSucceed: the paste key goes out only
// after the supply it belongs to reached the remote clipboard, never before.
func TestThePasteKeyWaitsForItsSupplyToSucceed(t *testing.T) {
	remote := newFileDesktop()
	remote.hold, remote.release = true, make(chan struct{})
	var clipboard []string
	state, session := fileDesktopState(t, remote, true, Options{
		ClipboardFiles: func() ([]string, error) { return clipboard, nil },
		ClipboardText:  func() (string, error) { return "", nil },
	})
	clipboard = copiedFiles(t, "a.txt")

	// The supply is in flight; the paste is pressed for it.
	state.ClipboardChanged()
	state.syncClipboard(session.desk)
	allowDesktopClipboard(t, state)
	waitForOffer(t, remote)
	if !state.physicalPaste(session.desk, false, "v") {
		t.Fatal("the paste was not handled")
	}
	if chords := pasteChords(remote.keys); chords != 0 {
		t.Fatalf("the paste key went out before the supply succeeded: %+v", remote.keys)
	}
	// The supply succeeds: the paste key follows it.
	close(remote.release)
	waitUntil(t, state, "the paste", func() bool { return pasteChords(remote.keys) == 1 })
	if chords := pasteChords(remote.keys); chords != 1 {
		t.Fatalf("the paste pressed %d chords, want one: %+v", chords, remote.keys)
	}
}

// TestAPasteIsRevokedWhenANewerSupplyStartsAfterIt: a paste bound to a supply
// is revoked when a newer supply starts before the key goes out.
func TestAPasteIsRevokedWhenANewerSupplyStartsAfterIt(t *testing.T) {
	remote := newFileDesktop()
	var clipboard []string
	state, session := fileDesktopState(t, remote, true, Options{
		ClipboardFiles: func() ([]string, error) { return clipboard, nil },
		ClipboardText:  func() (string, error) { return "", nil },
	})
	supplyFinishedButUnshown(t, state, session, &clipboard, "a.txt")
	if !state.physicalPaste(session.desk, false, "v") {
		t.Fatal("the paste was not handled")
	}
	if session.desk.files.pendingPasteSeq == 0 {
		t.Fatal("the paste was not bound to the finished supply")
	}

	// A newer supply is queued: it takes over before the chord goes out.
	remote.hold, remote.release = true, make(chan struct{})
	clipboard = copiedFiles(t, "b.txt")
	state.ClipboardChanged()
	state.syncClipboard(session.desk)
	allowDesktopClipboard(t, state)
	waitForOffer(t, remote)
	if session.desk.files.pendingPasteSeq != 0 {
		t.Fatalf("the paste survived the newer supply: seq %d", session.desk.files.pendingPasteSeq)
	}
	close(remote.release)
	waitUntil(t, state, "both offers to finish", func() bool { return !session.desk.files.busy() })
	if chords := pasteChords(remote.keys); chords != 0 {
		t.Fatalf("a revoked paste went out: %+v", remote.keys)
	}
}

// TestAMenuPasteDoesNotClaimTheNextPhysicalPaste: a paste that came from the
// menu or the platform's own paste event is not a physical chord, so the next
// physical Ctrl+V is a fresh request and is not swallowed as a repeat.
func TestAMenuPasteDoesNotClaimTheNextPhysicalPaste(t *testing.T) {
	remote := newFileDesktop()
	var clipboard []string
	state, session := fileDesktopState(t, remote, true, Options{
		ClipboardFiles: func() ([]string, error) { return clipboard, nil },
		ClipboardText:  func() (string, error) { return "", nil },
	})
	clipboard = copiedFiles(t, "a.txt")

	// The menu's paste: the files are offered and the remote pastes them.
	state.desktopText(session.ID, pasteEvent(app.TextPaste, ""))
	waitForOffer(t, remote)
	waitUntil(t, state, "the menu paste", func() bool { return pasteChords(remote.keys) == 1 })
	if session.desk.pasteTakenOverKey != "" {
		t.Fatalf("the menu paste claimed the physical key %q", session.desk.pasteTakenOverKey)
	}

	// The next physical chord is a fresh request, not a repeat of the menu's.
	hit := state.activeTerminalFocusHit()
	state.Key(gfx.KeyEvent{Key: gfx.KeyControlLeft, Modifiers: gfx.ModifierControl, Target: hit})
	state.Key(gfx.KeyEvent{Text: "v", Modifiers: gfx.ModifierControl, Target: hit})
	state.Key(gfx.KeyEvent{Text: "v", Release: true, Target: hit})
	state.Key(gfx.KeyEvent{Key: gfx.KeyControlLeft, Release: true, Target: hit})
	if chords := pasteChords(remote.keys); chords != 2 {
		t.Fatalf("the physical paste after the menu paste pressed %d chords, want two: %+v", chords, remote.keys)
	}
}

// TestThePasteKeyIsBoundBeforeTheWorkerCanAdvance: the binding of a pressed
// paste to its supply happens in one locked step with the target selection, so
// a worker that advances to a newer supply cannot slip between the two — the
// chord for the older supply is revoked instead of going out.
func TestThePasteKeyIsBoundBeforeTheWorkerCanAdvance(t *testing.T) {
	remote := newFileDesktop()
	var clipboard []string
	state, session := fileDesktopState(t, remote, true, Options{
		ClipboardFiles: func() ([]string, error) { return clipboard, nil },
		ClipboardText:  func() (string, error) { return "", nil },
	})

	// A supply finishes without its result being picked up; the paste binds to
	// it. The binding and the commit are one locked boundary, so the chord goes
	// out before the worker can take a newer supply.
	supplyFinishedButUnshown(t, state, session, &clipboard, "a.txt")
	if !state.physicalPaste(session.desk, false, "v") {
		t.Fatal("the paste was not handled")
	}
	bound := session.desk.files.pendingPasteSeq
	if bound == 0 {
		t.Fatal("the paste was not bound to the finished supply")
	}
	state.Wake()
	if chords := pasteChords(remote.keys); chords != 1 {
		t.Fatalf("the paste pressed %d chords, want one: %+v", chords, remote.keys)
	}
	if session.desk.files.pendingPasteSeq != 0 {
		t.Fatalf("the binding survived the chord: seq %d", session.desk.files.pendingPasteSeq)
	}
	_ = bound

	// Copying something new supplies it and takes the remote clipboard without
	// pressing another chord.
	clipboard = copiedFiles(t, "b.txt")
	state.ClipboardChanged()
	state.syncClipboard(session.desk)
	allowDesktopClipboard(t, state)
	waitForOffer(t, remote)
	waitUntil(t, state, "the newer supply to finish", func() bool { return !session.desk.files.busy() })
	if chords := pasteChords(remote.keys); chords != 1 {
		t.Fatalf("the newer supply pressed another chord: %+v", remote.keys)
	}
}

// TestRevokedPasteWithSuppliesInFlight: turning sharing off, switching sessions
// and ending the connection revoke a paste that waits for a supply even while
// that supply runs and a newer one is queued behind it — under the same lock
// the worker advances under.
func TestRevokedPasteWithSuppliesInFlight(t *testing.T) {
	for _, tc := range []struct {
		name   string
		revoke func(state *State, session *Session)
		setup  bool // whether sharing must be restored after the revocation
	}{
		{"sharing off", func(state *State, session *Session) {
			state.setDesktopQuality(session, func(host *Host) { host.Clipboard = false })
		}, false},
		{"window deactivation", func(state *State, session *Session) {
			cfg := state.WindowConfig(app.Config{})
			cfg.OnDeactivate()
			cfg.OnActivate()
		}, true},
		{"session switch", func(state *State, session *Session) {
			state.setActiveSession(999)
		}, true},
		{"disconnect", func(state *State, session *Session) {
			state.endDesktop(session)
		}, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			remote := newFileDesktop()
			remote.hold, remote.release = true, make(chan struct{})
			var clipboard []string
			state, session := fileDesktopState(t, remote, true, Options{
				ClipboardFiles: func() ([]string, error) { return clipboard, nil },
				ClipboardText:  func() (string, error) { return "", nil },
			})
			clipboard = copiedFiles(t, "a.txt")

			// The paste is pressed for a supply that is in flight, and a newer
			// supply is queued behind it.
			hit := state.activeTerminalFocusHit()
			state.Key(gfx.KeyEvent{Key: gfx.KeyControlLeft, Modifiers: gfx.ModifierControl, Target: hit})
			state.Key(gfx.KeyEvent{Text: "v", Modifiers: gfx.ModifierControl, Target: hit})
			state.Key(gfx.KeyEvent{Text: "v", Release: true, Target: hit})
			state.Key(gfx.KeyEvent{Key: gfx.KeyControlLeft, Release: true, Target: hit})
			waitForOffer(t, remote)
			if session.desk.files.pendingPasteSeq == 0 {
				t.Fatal("the paste was not bound to the running supply")
			}
			clipboard = copiedFiles(t, "b.txt")
			state.ClipboardChanged()
			state.syncClipboard(session.desk)
			allowDesktopClipboard(t, state)
			if len(remote.offered()) != 1 {
				t.Fatalf("the newer supply was not queued behind the first")
			}

			tc.revoke(state, session)
			if session.desk.files.pendingPasteSeq != 0 || session.desk.files.pendingPasteShare != 0 {
				t.Fatalf("the paste survived the %s: seq %d", tc.name, session.desk.files.pendingPasteSeq)
			}
			close(remote.release)
			waitUntil(t, state, "both offers to finish", func() bool { return !session.desk.files.busy() })
			if chords := pasteChords(remote.keys); chords != 0 {
				t.Fatalf("a revoked paste went out after the %s: %+v", tc.name, remote.keys)
			}
		})
	}
}

// TestReadyKeyFastPathRefusesASupersededSupply: a paste pressed for files the
// remote clipboard held before a newer supply started does not press the key
// for the newer supply's content, and the older files are offered again once
// the newer supply's result has been consumed.
func TestReadyKeyFastPathRefusesASupersededSupply(t *testing.T) {
	remote := newFileDesktop()
	var clipboard []string
	state, session := fileDesktopState(t, remote, true, Options{
		ClipboardFiles: func() ([]string, error) { return clipboard, nil },
		ClipboardText:  func() (string, error) { return "", nil },
	})
	hit := state.activeTerminalFocusHit()
	pressPhysicalPaste := func() {
		state.Key(gfx.KeyEvent{Key: gfx.KeyControlLeft, Modifiers: gfx.ModifierControl, Target: hit})
		state.Key(gfx.KeyEvent{Text: "v", Modifiers: gfx.ModifierControl, Target: hit})
		state.Key(gfx.KeyEvent{Text: "v", Release: true, Target: hit})
		state.Key(gfx.KeyEvent{Key: gfx.KeyControlLeft, Release: true, Target: hit})
	}

	// A is offered and succeeds: the remote clipboard holds A.
	clipboard = copiedFiles(t, "a.txt")
	state.ClipboardChanged()
	state.syncClipboard(session.desk)
	allowDesktopClipboard(t, state)
	waitForOffer(t, remote)
	waitUntil(t, state, "the supply to finish", func() bool { return !session.desk.files.busy() })
	if session.desk.files.readyKey != filesKey(clipboard) {
		t.Fatalf("readyKey = %q, want A", session.desk.files.readyKey)
	}

	// B starts and publishes on the wire while its result is not yet consumed.
	remote.hold, remote.release = true, make(chan struct{})
	clipboard = copiedFiles(t, "b.txt")
	state.ClipboardChanged()
	state.syncClipboard(session.desk)
	allowDesktopClipboard(t, state)
	waitForOffer(t, remote)
	if session.desk.files.readyKey == filesKey(clipboard) {
		t.Fatal("readyKey spoke for a supply that has not been consumed")
	}

	// Pasting A while B is published-but-unconsumed must not press the key for
	// B, and nothing goes out until A has been offered again.
	clipboard = copiedFiles(t, "a.txt")
	pressPhysicalPaste()
	if chords := pasteChords(remote.keys); chords != 0 {
		t.Fatalf("the key went out for the superseded content: %+v", remote.keys)
	}
	// A is offered again behind B, and the chord follows A's own success.
	close(remote.release)
	waitForOffer(t, remote)
	waitUntil(t, state, "the re-offer to finish", func() bool { return !session.desk.files.busy() })
	if chords := pasteChords(remote.keys); chords != 1 {
		t.Fatalf("the re-offered A pressed %d chords, want one: %+v", chords, remote.keys)
	}
}

// TestAnOlderSuccessConsumedLateDoesNotReArmReadiness: A succeeds while B is
// queued and started; consuming A's success after B started must not re-arm
// readiness for content B has replaced — and when B's offer fails, a paste
// pressed for A sends nothing until A has been offered again.
func TestAnOlderSuccessConsumedLateDoesNotReArmReadiness(t *testing.T) {
	remote := newFileDesktop()
	var clipboard []string
	state, session := fileDesktopState(t, remote, true, Options{
		ClipboardFiles: func() ([]string, error) { return clipboard, nil },
		ClipboardText:  func() (string, error) { return "", nil },
	})
	hit := state.activeTerminalFocusHit()
	pressPhysicalPaste := func() {
		state.Key(gfx.KeyEvent{Key: gfx.KeyControlLeft, Modifiers: gfx.ModifierControl, Target: hit})
		state.Key(gfx.KeyEvent{Text: "v", Modifiers: gfx.ModifierControl, Target: hit})
		state.Key(gfx.KeyEvent{Text: "v", Release: true, Target: hit})
		state.Key(gfx.KeyEvent{Key: gfx.KeyControlLeft, Release: true, Target: hit})
	}

	// A is offered and succeeds while its result is still unconsumed.
	clipboard = copiedFiles(t, "a.txt")
	state.ClipboardChanged()
	state.syncClipboard(session.desk)
	allowDesktopClipboard(t, state)
	waitForOffer(t, remote)

	// B is queued (invalidating A's readiness) and started before A's result is
	// consumed, and its offer fails.
	remote.err = desktop.ErrClipboardNotReady
	remote.hold, remote.release = true, make(chan struct{})
	clipboard = copiedFiles(t, "b.txt")
	state.ClipboardChanged()
	state.syncClipboard(session.desk)
	allowDesktopClipboard(t, state)
	if session.desk.files.readyKey != "" {
		t.Fatalf("readyKey = %q, want it invalidated by B", session.desk.files.readyKey)
	}
	state.Wake() // consume A's success while B has already started
	if session.desk.files.readyKey != "" {
		t.Fatalf("the older success re-armed readiness: %q", session.desk.files.readyKey)
	}

	// B's offer fails and is consumed: nothing may resurrect A's readiness.
	close(remote.release)
	waitUntil(t, state, "both offers to finish", func() bool { return !session.desk.files.busy() })
	if session.desk.files.readyKey != "" {
		t.Fatalf("readiness survived the newer supply's failure: %q", session.desk.files.readyKey)
	}

	// A paste pressed now sends nothing for B (whose snapshot the server holds)
	// until A has been offered again.
	remote.err = nil
	clipboard = copiedFiles(t, "a.txt")
	pressPhysicalPaste()
	if chords := pasteChords(remote.keys); chords != 0 {
		t.Fatalf("the key went out for the superseded content: %+v", remote.keys)
	}
	if session.desk.files.readyKey != "" {
		t.Fatalf("readiness was reused after the failure: %q", session.desk.files.readyKey)
	}
	// A is offered again and succeeds: the chord follows its own success.
	allowDesktopClipboard(t, state)
	waitForOffer(t, remote)
	waitUntil(t, state, "the re-offer to finish", func() bool { return !session.desk.files.busy() })
	if chords := pasteChords(remote.keys); chords != 1 {
		t.Fatalf("the re-offer pressed %d chords, want one: %+v", chords, remote.keys)
	}
}

// TestADropReuseIsInvalidatedByANewerSupply: a paste that would reuse a dropped
// selection is refused once a newer supply has started — it never pastes the
// newer supply's content under the drop's identity.
func TestADropReuseIsInvalidatedByANewerSupply(t *testing.T) {
	remote := newFileDesktop()
	state, session := fileDesktopState(t, remote, true, Options{
		ClipboardFiles: func() ([]string, error) { return nil, app.ErrNoFiles },
		ClipboardText:  func() (string, error) { return "", nil },
	})
	remote.offer = desktop.FileOffer{Files: 1}
	dropped := copiedFiles(t, "dropped.txt")
	x, y := dropPoint(t, state, session)
	state.FileDrop(gfx.FileDropEvent{Phase: gfx.FileDropDrop, X: x, Y: y, Paths: dropped})
	waitForOffer(t, remote)
	waitUntil(t, state, "the drop to be reported", func() bool { return session.desk.files.dropped })

	// A newer supply starts and stays in flight: the drop no longer describes
	// the remote clipboard.
	remote.hold, remote.release = true, make(chan struct{})
	newer := copiedFiles(t, "b.txt")
	state.offerDesktopFiles(session.desk, fileOfferRequest{
		paths: newer, key: filesKey(newer),
	})
	waitForOffer(t, remote)
	if session.desk.files.dropped {
		t.Fatal("the drop survived a newer supply starting")
	}

	// The paste can no longer reuse the drop for the newer content: the
	// shortcut pastes nothing and no key goes out for the newer supply.
	paste := gfx.KeyEvent{Target: state.activeTerminalFocusHit(), Modifiers: keymap.Primary, Text: "v"}
	_ = state.Shortcut(paste)
	if chords := pasteChords(remote.keys); chords != 0 {
		t.Fatalf("the drop reuse pasted the newer supply: %+v", remote.keys)
	}
	if session.desk.files.dropped {
		t.Fatal("the drop was reused after a newer supply started")
	}
	close(remote.release)
}

// TestAKeyedSuccessConsumedAfterADropStartsDoesNotReArm: a keyed success whose
// result is consumed after a drop supply started must not re-arm readiness or
// the drop reuse; when the drop fails, a paste pressed for the keyed files
// sends nothing until they have been offered again.
func TestAKeyedSuccessConsumedAfterADropStartsDoesNotReArm(t *testing.T) {
	remote := newFileDesktop()
	state, session := fileDesktopState(t, remote, true, Options{
		ClipboardFiles: func() ([]string, error) { return nil, app.ErrNoFiles },
		ClipboardText:  func() (string, error) { return "", nil },
	})

	// The keyed supply A is offered and succeeds while its result is
	// unconsumed.
	keyed := copiedFiles(t, "a.txt")
	state.options.ClipboardFiles = func() ([]string, error) { return keyed, nil }
	state.ClipboardChanged()
	state.syncClipboard(session.desk)
	allowDesktopClipboard(t, state)
	waitForOffer(t, remote)

	// The drop supply B starts before A's result is consumed, and fails.
	remote.err = desktop.ErrClipboardNotReady
	dropped := copiedFiles(t, "dropped.txt")
	x, y := dropPoint(t, state, session)
	state.FileDrop(gfx.FileDropEvent{Phase: gfx.FileDropDrop, X: x, Y: y, Paths: dropped})
	waitForOffer(t, remote)
	if session.desk.files.readyKey != "" {
		t.Fatalf("readyKey survived the drop starting: %q", session.desk.files.readyKey)
	}

	// A's success is consumed: the drop has superseded it, so readiness and the
	// drop reuse stay invalid.
	state.Wake()
	if session.desk.files.readyKey != "" || session.desk.files.dropped {
		t.Fatalf("the older keyed success re-armed state: ready %q dropped %v",
			session.desk.files.readyKey, session.desk.files.dropped)
	}
	waitUntil(t, state, "the drop offer to finish", func() bool { return !session.desk.files.busy() })

	// A paste pressed for the keyed files sends nothing for the drop's content:
	// the drop superseded the keyed supply and then failed, so no key goes out.
	hit := state.activeTerminalFocusHit()
	state.Key(gfx.KeyEvent{Key: gfx.KeyControlLeft, Modifiers: gfx.ModifierControl, Target: hit})
	state.Key(gfx.KeyEvent{Text: "v", Modifiers: gfx.ModifierControl, Target: hit})
	state.Key(gfx.KeyEvent{Text: "v", Release: true, Target: hit})
	state.Key(gfx.KeyEvent{Key: gfx.KeyControlLeft, Release: true, Target: hit})
	if chords := pasteChords(remote.keys); chords != 0 {
		t.Fatalf("the key went out for the drop's content: %+v", remote.keys)
	}
	if session.desk.files.readyKey != "" || session.desk.files.dropped {
		t.Fatalf("readiness or drop reuse was reused after the failure: ready %q dropped %v",
			session.desk.files.readyKey, session.desk.files.dropped)
	}
}

// TestADropFailureLetsAnExplicitPasteRetryTheSameFiles: a drop whose supply
// fails leaves the seen key in place, so the automatic sync stays quiet — but
// an explicit paste of the same files offers them again, and the chord is
// pressed exactly once, after the retry succeeded.
func TestADropFailureLetsAnExplicitPasteRetryTheSameFiles(t *testing.T) {
	remote := newFileDesktop()
	remote.err = desktop.ErrClipboardNotReady // the drop's supply will fail
	var clipboard []string
	state, session := fileDesktopState(t, remote, true, Options{
		ClipboardFiles: func() ([]string, error) { return clipboard, nil },
		ClipboardText:  func() (string, error) { return "", nil },
	})
	clipboard = copiedFiles(t, "a.txt")

	// The user drops the files the clipboard holds: the drop entry records them
	// as seen, and the drop's supply fails.
	x, y := dropPoint(t, state, session)
	state.FileDrop(gfx.FileDropEvent{Phase: gfx.FileDropDrop, X: x, Y: y, Paths: clipboard})
	waitForOffer(t, remote)
	waitUntil(t, state, "the drop offer to finish", func() bool { return !session.desk.files.busy() })
	if session.desk.files.readyKey != "" || session.desk.files.dropped {
		t.Fatalf("the failed drop claims success: ready %q dropped %v",
			session.desk.files.readyKey, session.desk.files.dropped)
	}

	// An explicit paste of the same files retries them: the offer goes out
	// again, and no chord is pressed while the retry is in flight.
	pressPhysicalPaste := func() {
		hit := state.activeTerminalFocusHit()
		state.Key(gfx.KeyEvent{Key: gfx.KeyControlLeft, Modifiers: gfx.ModifierControl, Target: hit})
		state.Key(gfx.KeyEvent{Text: "v", Modifiers: gfx.ModifierControl, Target: hit})
		state.Key(gfx.KeyEvent{Text: "v", Release: true, Target: hit})
		state.Key(gfx.KeyEvent{Key: gfx.KeyControlLeft, Release: true, Target: hit})
	}
	remote.err = nil
	remote.hold, remote.release = true, make(chan struct{})
	pressPhysicalPaste()
	waitForOffer(t, remote)
	if chords := pasteChords(remote.keys); chords != 0 {
		t.Fatalf("the retry pasted before its supply succeeded: %+v", remote.keys)
	}
	// The retry succeeds: the chord is pressed exactly once.
	close(remote.release)
	waitUntil(t, state, "the retry to finish", func() bool { return !session.desk.files.busy() })
	if chords := pasteChords(remote.keys); chords != 1 {
		t.Fatalf("the retry pressed %d chords, want one: %+v", chords, remote.keys)
	}
	// The automatic sync does not offer the same files again.
	offered := len(remote.offered())
	state.Wake()
	if len(remote.offered()) != offered {
		t.Fatalf("the automatic sync offered the files again after the retry")
	}
}

// TestAnOldDropSuccessDoesNotSurviveANewerSupplyFailure: an old drop's success
// consumed after a keyed supply started does not restore the drop reuse; when
// the keyed supply fails, pasting the dropped files sends nothing for the keyed
// supply's content.
func TestAnOldDropSuccessDoesNotSurviveANewerSupplyFailure(t *testing.T) {
	remote := newFileDesktop()
	state, session := fileDesktopState(t, remote, true, Options{
		ClipboardFiles: func() ([]string, error) { return nil, app.ErrNoFiles },
		ClipboardText:  func() (string, error) { return "", nil },
	})
	remote.offer = desktop.FileOffer{Files: 1}

	// The user drops files: the drop succeeds while its result is unconsumed.
	dropped := copiedFiles(t, "dropped.txt")
	x, y := dropPoint(t, state, session)
	state.FileDrop(gfx.FileDropEvent{Phase: gfx.FileDropDrop, X: x, Y: y, Paths: dropped})
	waitForOffer(t, remote)

	// A keyed supply B starts before the drop's success is consumed, and fails.
	remote.err = desktop.ErrClipboardNotReady
	keyed := copiedFiles(t, "b.txt")
	if !state.requestFilePaste(session.desk, keyed) {
		t.Fatal("the paste was not handled")
	}
	waitForOffer(t, remote)

	// The old drop's success is consumed after B started: the drop reuse is not
	// restored, and B's failure does not resurrect it either.
	state.Wake()
	waitUntil(t, state, "B to finish", func() bool { return !session.desk.files.busy() })
	if session.desk.files.dropped {
		t.Fatal("the old drop's success restored the drop reuse after B started")
	}

	// Pasting the dropped files re-offers them (never B's content); the chord
	// follows their own retry success.
	remote.err = nil
	if !state.requestFilePaste(session.desk, dropped) {
		t.Fatal("the paste was not handled")
	}
	if chords := pasteChords(remote.keys); chords != 0 {
		t.Fatalf("the key went out for B's content under the old drop: %+v", remote.keys)
	}
	waitForOffer(t, remote)
	waitUntil(t, state, "the re-offer to finish", func() bool { return !session.desk.files.busy() })
	if chords := pasteChords(remote.keys); chords != 1 {
		t.Fatalf("the retry pressed %d chords, want one: %+v", chords, remote.keys)
	}
}

// TestARetryFailureKeepsTheSeenKeySoTheSyncStaysQuiet: an explicit paste retry
// of the same files that also fails keeps the seen key, so the automatic sync
// neither questions nor offers the files again — while a further explicit
// paste still retries them, pressing the chord only after that supply
// succeeds.
func TestARetryFailureKeepsTheSeenKeySoTheSyncStaysQuiet(t *testing.T) {
	remote := newFileDesktop()
	remote.err = desktop.ErrClipboardNotReady // every supply fails until cleared
	var clipboard []string
	state, session := fileDesktopState(t, remote, true, Options{
		ClipboardFiles: func() ([]string, error) { return clipboard, nil },
		ClipboardText:  func() (string, error) { return "", nil },
	})
	clipboard = copiedFiles(t, "a.txt")

	// The drop entry records the files as seen, and the drop's supply fails.
	x, y := dropPoint(t, state, session)
	state.FileDrop(gfx.FileDropEvent{Phase: gfx.FileDropDrop, X: x, Y: y, Paths: clipboard})
	waitForOffer(t, remote)
	waitUntil(t, state, "the drop offer to finish", func() bool { return !session.desk.files.busy() })

	// The first explicit paste retries the files; the retry also fails.
	hit := state.activeTerminalFocusHit()
	pressPhysicalPaste := func() {
		state.Key(gfx.KeyEvent{Key: gfx.KeyControlLeft, Modifiers: gfx.ModifierControl, Target: hit})
		state.Key(gfx.KeyEvent{Text: "v", Modifiers: gfx.ModifierControl, Target: hit})
		state.Key(gfx.KeyEvent{Text: "v", Release: true, Target: hit})
		state.Key(gfx.KeyEvent{Key: gfx.KeyControlLeft, Release: true, Target: hit})
	}
	pressPhysicalPaste()
	waitForOffer(t, remote)
	waitUntil(t, state, "the first retry to finish", func() bool { return !session.desk.files.busy() })
	if chords := pasteChords(remote.keys); chords != 0 {
		t.Fatalf("a failed retry pasted: %+v", remote.keys)
	}

	// The seen key survives the failed retry: the automatic sync neither
	// questions nor offers the files again.
	syncs := len(remote.offered())
	state.syncClipboard(session.desk)
	if len(remote.offered()) != syncs {
		t.Fatalf("the automatic sync offered the failed files again: %+v", remote.offered())
	}
	if state.modal != modalNone {
		t.Fatalf("the automatic sync raised the confirmation dialog: modal %d", state.modal)
	}

	// A further explicit paste retries again; only its own success presses the
	// chord, exactly once.
	remote.err = nil
	remote.hold, remote.release = true, make(chan struct{})
	pressPhysicalPaste()
	waitForOffer(t, remote)
	if chords := pasteChords(remote.keys); chords != 0 {
		t.Fatalf("the second retry pasted before its supply succeeded: %+v", remote.keys)
	}
	close(remote.release)
	waitUntil(t, state, "the second retry to finish", func() bool { return !session.desk.files.busy() })
	if chords := pasteChords(remote.keys); chords != 1 {
		t.Fatalf("the second retry pressed %d chords, want one: %+v", chords, remote.keys)
	}
}

func TestHostEditorAppliesClipboardSwitchToLiveDesktop(t *testing.T) {
	remote := &syncedTestDesktop{fileDesktop: newFileDesktop(), ready: true}
	text := "initial"
	state, session := fileDesktopState(t, remote, true, Options{ClipboardText: func() (string, error) { return text, nil }})
	text = "first"
	state.ClipboardChanged()
	state.Wake()
	if state.currentDesktopClipboard() == nil {
		t.Fatal("missing clipboard question")
	}
	state.Click(clipboardHostAllowID(state))

	toggle := func(id gfx.ID) {
		t.Helper()
		state.openEditHostID(session.HostID)
		state.Click(id)
		state.Click(hitDialogSubmit)
		if state.modal != modalNone || state.dialogError != "" {
			t.Fatalf("host edit: %v %q", state.modal, state.dialogError)
		}
	}
	toggle(hitDialogClipboard)
	saved := state.hosts[state.hostIndex(session.HostID)]
	if saved.Clipboard || !saved.ClipboardAllow {
		t.Fatal("the sharing preference and saved grant must remain independent")
	}
	if session.desk.clipboard || session.desk.desktopClipboardGranted() || !slices.Equal(remote.sharing, []bool{false}) {
		t.Fatalf("sharing still enabled: view=%v grant=%v remote=%v", session.desk.clipboard, session.desk.desktopClipboardGranted(), remote.sharing)
	}
	text = "while disabled"
	state.ClipboardChanged()
	state.Wake()
	if state.currentDesktopClipboard() != nil || slices.Contains(remote.sentTexts(), text) {
		t.Fatal("the disabled clipboard offered a transfer")
	}

	toggle(hitDialogClipboardAllow)
	toggle(hitDialogClipboard)
	if !session.desk.clipboard || session.desk.desktopClipboardGranted() || !slices.Equal(remote.sharing, []bool{false, true}) {
		t.Fatal("sharing restarted with an obsolete grant or unexpected backend changes")
	}
	text = "after re-enable"
	state.ClipboardChanged()
	state.Wake()
	if state.currentDesktopClipboard() == nil || slices.Contains(remote.sentTexts(), text) {
		t.Fatal("a revoked host grant skipped confirmation")
	}
}

func TestClipboardSwitchUpdatesEveryMatchingDesktop(t *testing.T) {
	for _, protocol := range []hostProtocol{protocolRDP, protocolVNC} {
		state := newTestState(t, testOptions(t))
		host := Host{ID: 71, Label: "example", Address: "desktop.example", Protocol: protocol, Clipboard: true}
		state.hosts = append(state.hosts, host)
		var backends []*syncedTestDesktop
		for i := range 3 {
			h := host
			if i == 2 {
				h.ID++
			}
			r := &syncedTestDesktop{fileDesktop: newFileDesktop(), ready: true}
			backends = append(backends, r)
			s := Session{ID: uint32(40 + i), HostID: h.ID, host: h, desk: newDesktopView(r, true)}
			s.desk.sessionID = s.ID
			s.desk.clipboardSessionAllowed = i == 0
			state.sessions = append(state.sessions, s)
		}
		state.modal = modalHostKey
		cleaned := false
		state.askDesktopClipboard(desktopClipboardPrompt{sessionID: 41, cleanup: func() { cleaned = true }})
		state.setDesktopQuality(&state.sessions[0], func(h *Host) { h.Clipboard = false })
		if !cleaned || state.currentDesktopClipboard() != nil {
			t.Fatal("pending transfer on another tab survived")
		}
		for i := range 2 {
			view := state.sessions[i].desk
			if view.clipboard || view.clipboardSessionAllowed || view.clipboardVersion != 1 || !slices.Equal(backends[i].sharing, []bool{false}) {
				t.Fatalf("protocol %v: tab %d did not revoke sharing exactly once", protocol, i)
			}
		}
		if !state.sessions[2].desk.clipboard || len(backends[2].sharing) != 0 {
			t.Fatal("unrelated host changed")
		}
	}
}
