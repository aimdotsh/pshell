// Copyright 2026 pshell contributors
// SPDX-License-Identifier: Apache-2.0

package workbench

import (
	"context"
	"errors"
	"slices"
	"testing"

	"pshell/internal/ai/tools"
)

type activityDesktop struct {
	*capturableDesktop
	transitions []bool
}

func (d *activityDesktop) SetActive(v bool) { d.transitions = append(d.transitions, v) }

func TestAISharedDesktopPausesAfterCapture(t *testing.T) {
	d := &activityDesktop{capturableDesktop: newCapturableDesktop(80, 60)}
	v := newDesktopView(d, false)
	defer untrackDesktopPicture(v)
	s := &State{}
	s.SetPost(func(f func()) { f() })
	s.winChrome.minimized = true
	s.sessions = []Session{{ID: 77, desk: v, term: newTerminal(80, 24)}}
	b := &aiBackend{state: s}
	s.pumpDesktop(&s.sessions[0])
	if len(d.transitions) != 1 || d.transitions[0] {
		t.Fatal("not initially paused")
	}
	for i := 0; i < 2; i++ {
		if err := b.withDesktopFrame(t.Context(), "77", func(aiDesktopFrame) error { return nil }); err != nil {
			t.Fatal(err)
		}
		s.pumpDesktop(&s.sessions[0])
	}
	b.closeAll()
	s.pumpDesktop(&s.sessions[0])
	if d.transitions[len(d.transitions)-1] {
		t.Errorf("hidden view.active=%t, remote SetActive calls=%v after request closed", v.active, d.transitions)
	}
}

func TestAIScopedDesktopActivity(t *testing.T) {
	for _, stop := range []bool{true, false} {
		d := &activityDesktop{capturableDesktop: newCapturableDesktop(80, 60)}
		v := newDesktopView(d, false)
		defer untrackDesktopPicture(v)
		s := &State{}
		s.SetPost(func(f func()) { f() })
		s.winChrome.minimized = true
		s.sessions = []Session{{ID: 77, desk: v, term: newTerminal(80, 24)}}
		s.pumpDesktop(&s.sessions[0])
		b, err := s.aiTargetBackend(aiSessionInfo(&s.sessions[0]))
		if err != nil {
			t.Fatal(err)
		}
		ctx, cancel := context.WithCancel(t.Context())
		run := &aiRun{backend: b, cancel: cancel}
		s.ai.run = run
		for range 2 {
			if err := b.withDesktopFrame(ctx, "77", func(aiDesktopFrame) error { return nil }); err != nil {
				t.Fatal(err)
			}
		}
		if _, err := b.DesktopKeyboard(ctx, tools.DesktopKeyboardArgs{Session: "77", Action: tools.KeyboardType, Text: "test"}); err != nil {
			t.Fatal(err)
		}
		if stop {
			s.aiCancelRun(run)
			run.stopTimer.Stop()
		} else {
			s.aiFinished(run, nil, errors.New("end request"))
		}
		b.releaseDesktops()
		cancel()
		if v.aiUsers != 0 || !slices.Equal(d.transitions, []bool{false, true, false}) {
			t.Fatalf("stop=%t users=%d transitions=%v", stop, v.aiUsers, d.transitions)
		}
	}
}

func TestAIOverlappingDesktopUsersPreserveVisibility(t *testing.T) {
	d := &activityDesktop{capturableDesktop: newCapturableDesktop(80, 60)}
	v := newDesktopView(d, false)
	defer untrackDesktopPicture(v)
	a, b := &aiBackend{scoped: true}, &aiBackend{scoped: true}
	a.holdDesktop(v)
	b.holdDesktop(v)
	s := &State{}
	s.winChrome.minimized = true
	s.pumpDesktop(&Session{ID: 77, desk: v, term: newTerminal(80, 24)})
	a.releaseDesktops()
	if len(d.transitions) > 0 || v.aiUsers != 1 {
		t.Fatalf("premature pause: %v", d.transitions)
	}
	v.active = true
	b.releaseDesktops()
	if len(d.transitions) > 0 || v.aiUsers != 0 {
		t.Fatal("visible session paused")
	}
}
