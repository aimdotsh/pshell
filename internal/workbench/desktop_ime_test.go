package workbench

import (
	"runtime"
	"slices"
	"testing"
	"time"

	"github.com/vivaui/viva/gfx"
	"pshell/internal/desktop"
)

func TestRDPCapsLockFocusAndChords(t *testing.T) {
	remote := newFileDesktop()
	state, session := fileDesktopState(t, remote, false, Options{})
	hit := hitTerminalList.At(int(session.ID))
	state.RDPCapsLock(hit) // off by default
	state.rdpCapsLockShift = true
	state.RDPCapsLock(gfx.ID{})
	state.RDPCapsLock(hitAIInput)
	state.modal = modalDesktopClipboard
	state.RDPCapsLock(hit)
	state.modal = modalNone
	session.desk.released = true
	state.RDPCapsLock(hit)
	session.desk.released = false
	session.host.Protocol = protocolVNC
	state.RDPCapsLock(hit)
	session.host.Protocol = protocolRDP
	if got := remote.sentKeys(); len(got) != 0 {
		t.Fatalf("unfocused or disabled mapping sent %+v", got)
	}
	state.Key(gfx.KeyEvent{Target: hit, Key: gfx.KeyShiftLeft, Modifiers: gfx.ModifierShift})
	state.RDPCapsLock(hit)
	state.Key(gfx.KeyEvent{Target: hit, Key: gfx.KeyShiftLeft, Release: true})
	state.RDPCapsLock(hit)
	want := []desktop.KeyEvent{
		{Key: desktop.KeyShift, Down: true}, {Key: desktop.KeyShift},
		{Key: desktop.KeyShift, Down: true}, {Key: desktop.KeyShift},
	}
	if got := remote.sentKeys(); !slices.Equal(got, want) || len(session.desk.held) != 0 {
		t.Fatalf("physical Shift and mapped Caps Lock = %+v, want %+v", got, want)
	}
}

func TestRDPSwitchInputMenu(t *testing.T) {
	size := gfx.Size{Width: 1400, Height: 900}
	state, session, server, _, screen := followState(t, 1, false, size)
	remote := &keyRecorder{followingDesktop: server}
	session.desk.session = remote
	open := func() {
		rightClickTab(state, hitTabList.At(int(state.deck.ActiveWorkspace())))
		screen.paint(size, time.Second)
	}
	open()
	if _, ok := menuHit(&screen.canvas, state, hitTabMenuCapsLock); ok != (runtime.GOOS == "darwin") {
		t.Fatalf("Caps Lock option visible = %v on %s", ok, runtime.GOOS)
	}
	chooseMenu(t, state, hitTabMenuSwitchIME)
	want := []desktop.KeyEvent{{Key: desktop.KeyShift, Down: true}, {Key: desktop.KeyShift}}
	if got := remote.take(); !slices.Equal(got, want) {
		t.Fatalf("menu sent %+v, want %+v", got, want)
	}
	if runtime.GOOS == "darwin" {
		open()
		chooseMenu(t, state, hitTabMenuCapsLock)
		saved := state.snapshot()
		if !saved.RDPCapsLockShift {
			t.Fatal("mapping was not saved")
		}
		state.rdpCapsLockShift = false
		state.restoreShared(saved)
		if !state.rdpCapsLockShift {
			t.Fatal("mapping was not restored")
		}
		open()
		chooseMenu(t, state, hitTabMenuCapsLock)
		if state.rdpCapsLockShift || len(remote.take()) != 0 {
			t.Fatal("toggling the mapping must not itself send a key")
		}
	}
}
