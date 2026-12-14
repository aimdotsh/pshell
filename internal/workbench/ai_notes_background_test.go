// Copyright 2026 pshell contributors
// SPDX-License-Identifier: Apache-2.0

package workbench

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"pshell/internal/ai/tools"
	"pshell/internal/configstore"
)

func TestAIBackgroundNoteQueryDuringChanges(t *testing.T) {
	for _, mode := range []string{"save", "draft", "cancel", "other window", "lock"} {
		t.Run(mode, func(t *testing.T) {
			_, options := newWorld(t)
			s := newTestState(t, options)
			aiNotesEditTest(t, s, `{"action":"create","title":"demo","body":"before"}`)
			id := s.notes.list[0].ID
			update := func(w *State) {
				aiNotesEditTest(t, w, aiNotesArgs(t, "update", id, aiNotesVersion(w, id), map[string]any{"body": "after"}))
			}
			if mode == "other window" || mode == "cancel" {
				update(newTestState(t, options))
			}
			q := make(chan func(), 4)
			s.SetPost(func(f func()) { q <- f })
			defer s.SetPost(nil)
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			type response struct {
				raw string
				err error
			}
			done := make(chan response, 1)
			go func() {
				raw, err := (&aiBackend{state: s}).QueryNote(ctx, tools.NoteQueryArgs{Action: "search"})
				done <- response{raw, err}
			}()
			nextAIWindowCall(t, q)()
			reconcile := nextAIWindowCall(t, q)
			var want error
			var contains string
			switch mode {
			case "save":
				update(s)
				want = configstore.ErrConflict
			case "draft":
				s.noteBuffer(id).body.Insert("unsaved")
				contains = "unsaved"
			case "cancel":
				cancel()
				want = context.Canceled
			case "other window":
				contains = "after"
			case "lock":
				s.appProtection.locked.Store(true)
				defer s.appProtection.locked.Store(false)
				want = errAppLocked
			}
			reconcile()
			select {
			case result := <-done:
				if !errors.Is(result.err, want) || !strings.Contains(result.raw, contains) {
					t.Fatalf("query returned %q, %v", result.raw, result.err)
				}
				if mode == "save" {
					reply := parseNoteReply(t, result.raw)
					if reply.Status != "version_conflict" || len(reply.Items) != 0 {
						t.Fatalf("unexpected conflict response %q", result.raw)
					}
				} else if want != nil && result.raw != "" {
					t.Fatal("data returned after cancellation or lock")
				}
			case <-time.After(3 * time.Second):
				t.Fatal("query stalled")
			}
			if mode == "save" && s.notes.list[0].Body != "after" {
				t.Fatal("late read replaced a newer save")
			}
			if mode == "cancel" && s.notes.list[0].Body != "before" {
				t.Fatal("cancelled read refreshed the window")
			}
		})
	}
}

func BenchmarkAINoteSearch(b *testing.B) {
	for _, n := range []int{100, 500, 1000, 2000} {
		b.Run(fmt.Sprint(n), func(b *testing.B) {
			path := filepath.Join(b.TempDir(), "config.db")
			fixture := savedState{}
			for i := 0; i < n; i++ {
				id := fmt.Sprintf("%032x", i+1)
				fixture.Notes = append(fixture.Notes, savedNote{ID: id, Revision: id, Title: "local review", Body: strings.Repeat("x", 1024), Order: i})
			}
			if err := saveState(path, fixture); err != nil {
				b.Fatal(err)
			}
			db, ss, base, _, err := openConfig(path, 1)
			if err != nil {
				b.Fatal(err)
			}
			defer db.Close()
			if len(ss.Notes) != n {
				b.Fatal(len(ss.Notes))
			}
			s := &State{config: db, configBase: base, lastSaved: ss}
			s.notes.list = ss.Notes
			s.SetPost(func(fn func()) { fn() })
			backend := &aiBackend{state: s}
			a := tools.NoteQueryArgs{Action: "search", Query: "notpresent", Limit: 10}
			if r, err := backend.QueryNote(b.Context(), a); err != nil || !strings.Contains(r, "\"total\":0") {
				b.Fatal(r, err)
			}
			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				if _, err := backend.QueryNote(b.Context(), a); err != nil {
					b.Fatal(err)
				}
			}
			b.StopTimer()
		})
	}
}
