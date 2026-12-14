// Copyright 2026 pshell contributors
// SPDX-License-Identifier: Apache-2.0

package workbench

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"pshell/internal/ai/tools"
)

func TestAICancelBeforeDispatchSkipsQueuedCommand(t *testing.T) {
	s := &State{}
	q := make(chan func(), 1)
	s.SetPost(func(f func()) { q <- f })
	shell := &fakeShell{done: make(chan struct{})}
	term := newTerminal(80, 24)
	term.shell, term.live = shell, true
	s.sessions = []Session{{ID: 77, term: term}}
	b := &aiBackend{state: s}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	done := make(chan error, 1)
	go func() {
		_, err := b.Exec(ctx, tools.TerminalExecArgs{Session: "77", Command: "echo local-review"})
		done <- err
	}()
	f := nextAIWindowCall(t, q)
	cancel()
	select {
	case err := <-done:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("unexpected return: %v", err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("cancel blocked behind queued command")
	}
	if shell.typed() != "" {
		t.Fatal("fixture wrote before dispatch")
	}
	f()
	if shell.typed() != "" {
		t.Errorf("fake shell received %d bytes after cancellation had returned, exec still pending=%t", len(shell.typed()), term.exec != nil)
	}
}

func nextAIWindowCall(t *testing.T, q <-chan func()) func() {
	t.Helper()
	select {
	case fn := <-q:
		return fn
	case <-time.After(3 * time.Second):
		t.Fatal("missing window callback")
		return nil
	}
}

func TestAICancelDuringDispatchReleasesTerminal(t *testing.T) {
	s := &State{}
	q := make(chan func(), 2)
	s.SetPost(func(f func()) { q <- f })
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	shell := &fakeShell{done: make(chan struct{}), onWrite: func([]byte) { cancel() }}
	term := newTerminal(80, 24)
	term.shell, term.live = shell, true
	s.sessions = []Session{{ID: 77, term: term}}
	b := &aiBackend{state: s}
	finished := make(chan struct{})
	go func() {
		defer close(finished)
		_, _ = b.Exec(ctx, tools.TerminalExecArgs{Session: "77", Command: "echo test"})
	}()
	nextAIWindowCall(t, q)()
	nextAIWindowCall(t, q)()
	select {
	case <-finished:
	case <-time.After(3 * time.Second):
		t.Fatal("exec did not finish")
	}
	if term.exec != nil || !strings.HasSuffix(shell.typed(), "\x03") {
		t.Fatal("started command was not interrupted and released")
	}
}

func TestAICancelBeforePostSkipsWindow(t *testing.T) {
	s := &State{}
	s.SetPost(func(func()) { t.Fatal("posted cancelled call") })
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	_, err := (&aiBackend{state: s}).EditNote(ctx, tools.NoteEditArgs{Action: "create"})
	if !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
}

func TestAICancelBeforeDispatchSkipsQueuedNote(t *testing.T) {
	s := newTestState(t, freshOptions(t))
	q := make(chan func(), 1)
	s.SetPost(func(f func()) { q <- f })
	defer s.SetPost(nil)
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	done := make(chan error, 1)
	go func() {
		_, err := (&aiBackend{state: s}).EditNote(ctx, tools.NoteEditArgs{Action: "create", Title: noteString("cancelled")})
		done <- err
	}()
	fn := nextAIWindowCall(t, q)
	cancel()
	fn()
	if err := <-done; !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	db, err := s.loadNoteStore()
	if err != nil || len(db.notes) != 0 || len(s.notes.list) != 0 {
		t.Fatal("cancelled note was written", err)
	}
}
