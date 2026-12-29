// Modified for pshell in 2026 under the Apache License, Version 2.0.

package workbench

import (
	"slices"
	"testing"

	"github.com/vivaui/viva/gfx"
	"pshell/internal/desktop"
)

// sentKeys is what the fake remote was given, in order.
func (s *fileDesktop) sentKeys() []desktop.KeyEvent {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]desktop.KeyEvent(nil), s.keys...)
}

// TestAHeldKeyReachesTheDesktopAsARepeat pins the press, the repeat and the
// release of a key held down. An RDP server repeats only a key the client says
// is already down, so the repeat is a press of its own, not silence.
func TestAHeldKeyReachesTheDesktopAsARepeat(t *testing.T) {
	remote := newFileDesktop()
	state, session := fileDesktopState(t, remote, false, Options{})
	hit := hitTerminalList.At(int(session.ID))
	send := func(event gfx.KeyEvent) {
		t.Helper()
		event.Target = hit
		if result := state.Key(event); !result.Handled {
			t.Fatalf("key %+v was not handled", event)
		}
	}
	send(gfx.KeyEvent{Text: "a"})
	send(gfx.KeyEvent{Text: "a", Repeat: true})
	send(gfx.KeyEvent{Text: "a", Repeat: true})
	send(gfx.KeyEvent{Text: "a", Release: true})

	want := []desktop.KeyEvent{
		{Rune: 'a', Down: true},
		{Rune: 'a', Down: true, Repeat: true},
		{Rune: 'a', Down: true, Repeat: true},
		{Rune: 'a'},
	}
	if got := remote.sentKeys(); !slices.Equal(got, want) {
		t.Fatalf("remote keys = %+v, want %+v", got, want)
	}
}

// TestCapsLockReachesTheRemoteDesktop pins that the lock key itself is sent to
// the remote: the remote applies the toggle, so a press that became text or
// disappeared would leave it lowercase however much Shift works.
func TestCapsLockReachesTheRemoteDesktop(t *testing.T) {
	remote := newFileDesktop()
	state, session := fileDesktopState(t, remote, false, Options{})
	hit := hitTerminalList.At(int(session.ID))
	send := func(event gfx.KeyEvent) {
		t.Helper()
		event.Target = hit
		if result := state.Key(event); !result.Handled {
			t.Fatalf("key %+v was not handled", event)
		}
	}
	send(gfx.KeyEvent{Key: gfx.KeyCapsLock})
	send(gfx.KeyEvent{Key: gfx.KeyCapsLock, Release: true})

	want := []desktop.KeyEvent{
		{Key: desktop.KeyCapsLock, Down: true},
		{Key: desktop.KeyCapsLock},
	}
	if got := remote.sentKeys(); !slices.Equal(got, want) {
		t.Fatalf("remote keys = %+v, want %+v", got, want)
	}
}

// A local prompt can take focus between a press and its release. Viva still
// addresses that release to the original desktop. Dropping it makes the next
// press look like a duplicate, losing the leading dot in "./xxx.sh" or a Shift tap.
func TestRDPReleaseDuringClipboardPrompt(t *testing.T) {
	for _, first := range []gfx.KeyEvent{{Text: "."}, {Key: gfx.KeyShiftLeft, Modifiers: gfx.ModifierShift}} {
		remote := newFileDesktop()
		text := ""
		state, session := fileDesktopState(t, remote, true, Options{
			ClipboardText: func() (string, error) { return text, nil },
		})
		hit := hitTerminalList.At(int(session.ID))
		first.Target = hit
		state.Key(first)
		text = "local test"
		state.ClipboardChanged()
		state.Wake()
		if state.modal != modalDesktopClipboard {
			t.Fatal("expected a clipboard confirmation")
		}
		state.Key(gfx.KeyEvent{Target: hit, Key: first.Key, Text: first.Text, Release: true})
		state.Key(gfx.KeyEvent{Target: hit, Text: "x"})
		refuseDesktopClipboard(t, state)
		want := []desktop.KeyEvent{{Rune: '.', Down: true}, {Rune: '.'}}
		if first.Key == gfx.KeyShiftLeft {
			want = []desktop.KeyEvent{{Key: desktop.KeyShift, Down: true}, {Key: desktop.KeyShift}}
			state.Key(first)
			state.Key(gfx.KeyEvent{Target: hit, Key: first.Key, Release: true})
			want = append(want, want...)
		}
		for _, r := range "./xxx.sh" {
			state.Key(gfx.KeyEvent{Target: hit, Text: string(r)})
			state.Key(gfx.KeyEvent{Target: hit, Text: string(r), Release: true})
			want = append(want, desktop.KeyEvent{Rune: r, Down: true}, desktop.KeyEvent{Rune: r})
		}
		if got := remote.sentKeys(); !slices.Equal(got, want) {
			t.Errorf("after %+v: got %d events, want %d. First events: %+v", first, len(got), len(want), got[:min(5, len(got))])
		}
	}
}

// If a key-up is lost outside the window, a fresh keyboard snapshot can
// still distinguish a plain dot or Shift tap from a real Ctrl chord.
func TestRDPMissingModifierRelease(t *testing.T) {
	for _, next := range []gfx.KeyEvent{{Text: "."}, {Key: gfx.KeyShiftLeft, Modifiers: gfx.ModifierShift}} {
		remote := newFileDesktop()
		state, session := fileDesktopState(t, remote, false, Options{})
		hit := hitTerminalList.At(int(session.ID))
		state.Key(gfx.KeyEvent{Target: hit, Key: gfx.KeyControlLeft, Modifiers: gfx.ModifierControl})
		next.Target = hit
		state.Key(next)
		state.Key(gfx.KeyEvent{Target: hit, Key: next.Key, Text: next.Text, Release: true})
		state.Key(gfx.KeyEvent{Target: hit, Key: gfx.KeyControlLeft, Release: true})
		want := []desktop.KeyEvent{{Key: desktop.KeyControl, Down: true}, {Key: desktop.KeyControl}}
		if next.Text == "." {
			want = append(want, desktop.KeyEvent{Rune: '.', Down: true}, desktop.KeyEvent{Rune: '.'})
		} else {
			want = append(want, desktop.KeyEvent{Key: desktop.KeyShift, Down: true}, desktop.KeyEvent{Key: desktop.KeyShift})
		}
		if got := remote.sentKeys(); !slices.Equal(got, want) {
			t.Errorf("stale modifier before %+v: got %+v, want %+v", next, got, want)
		}
	}
}

func TestRDPPunctuationWithHeldModifiers(t *testing.T) {
	remote := newFileDesktop()
	state, session := fileDesktopState(t, remote, false, Options{})
	hit := hitTerminalList.At(int(session.ID))
	for _, event := range []gfx.KeyEvent{
		{Key: gfx.KeyControlLeft, Modifiers: gfx.ModifierControl},
		{Text: ".", Modifiers: gfx.ModifierControl},
		{Text: ".", Release: true, Modifiers: gfx.ModifierControl},
		{Key: gfx.KeyControlLeft, Release: true},
		{Key: gfx.KeyShiftLeft, Modifiers: gfx.ModifierShift},
		{Text: ".", Typed: ">", Modifiers: gfx.ModifierShift},
		{Text: ".", Release: true, Modifiers: gfx.ModifierShift},
		{Key: gfx.KeyShiftLeft, Release: true},
	} {
		event.Target = hit
		state.Key(event)
	}
	want := []desktop.KeyEvent{
		{Key: desktop.KeyControl, Down: true}, {Rune: '.', Down: true}, {Rune: '.'}, {Key: desktop.KeyControl},
		{Key: desktop.KeyShift, Down: true}, {Rune: '.', Typed: '>', Down: true}, {Rune: '.', Typed: '>'}, {Key: desktop.KeyShift},
	}
	if got := remote.sentKeys(); !slices.Equal(got, want) {
		t.Fatalf("physical chords: got %+v, want %+v", got, want)
	}
}

// A fresh press after the matching release was lost must start a new stroke.
// A swallowed dot changes ./xxx.sh into /xxx.sh.
func TestRDPPathAfterMissingPeriodRelease(t *testing.T) {
	remote := newFileDesktop()
	state, session := fileDesktopState(t, remote, false, Options{})
	hit := hitTerminalList.At(int(session.ID))
	state.Key(gfx.KeyEvent{Target: hit, Text: "."})
	want := []desktop.KeyEvent{{Rune: '.', Down: true}, {Rune: '.'}}
	for _, r := range "./xxx.sh" {
		state.Key(gfx.KeyEvent{Target: hit, Text: string(r)})
		state.Key(gfx.KeyEvent{Target: hit, Text: string(r), Release: true})
		want = append(want, desktop.KeyEvent{Rune: r, Down: true}, desktop.KeyEvent{Rune: r})
	}
	if got := remote.sentKeys(); !slices.Equal(got, want) || len(session.desk.held) != 0 {
		t.Fatalf("got %d events, want %d, first 5: %+v, held=%d", len(got), len(want), got[:min(5, len(got))], len(session.desk.held))
	}
}
