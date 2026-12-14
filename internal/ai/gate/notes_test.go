// Modified for pshell in 2026 under the Apache License, Version 2.0.

package gate

import (
	"context"
	"errors"
	"pshell/internal/ai/tools"
	"strings"
	"testing"
)

type noteTestBackend struct {
	fakeBackend
	calls       int
	response    string
	responseErr error
}

func (b *noteTestBackend) QueryNote(context.Context, tools.NoteQueryArgs) (string, error) {
	b.calls++
	if b.response != "" {
		return b.response, b.responseErr
	}
	return `{"items":[]}`, b.responseErr
}
func (b *noteTestBackend) EditNote(context.Context, tools.NoteEditArgs) (string, error) {
	b.calls++
	if b.response != "" {
		return b.response, b.responseErr
	}
	return `{"status":"saved"}`, b.responseErr
}
func TestNotesRequireInAppCapabilityAndRespectReadOnly(t *testing.T) {
	b := &noteTestBackend{}
	approvals := 0
	g := Gate{Backend: b, Approver: func(_ context.Context, r Request) (bool, string, error) {
		approvals++
		if r.Kind != tools.NoteWrite || r.NoteEdit == nil || r.NoteEdit.Action != "create" {
			t.Fatalf("wrong approval: %+v", r)
		}
		return true, "", nil
	}}
	query := []byte(`{"action":"search"}`)
	edit := []byte(`{"action":"create","title":"test","body":"body"}`)
	if r := g.Run(context.Background(), tools.NameNoteQuery, query); !r.IsError || b.calls != 0 {
		t.Fatal("external caller reached notes")
	}
	g.NotesEnabled = true
	if r := g.Run(context.Background(), tools.NameNoteQuery, query); r.IsError {
		t.Fatal(r)
	}
	if r := g.Run(context.Background(), tools.NameNoteEdit, edit); r.IsError {
		t.Fatal(r)
	}
	if approvals != 1 {
		t.Fatalf("got %d approvals, want only the write", approvals)
	}
	g.Mode = ModeObserve
	if r := g.Run(context.Background(), tools.NameNoteEdit, edit); !r.IsError || b.calls != 2 {
		t.Fatal("read-only gate allowed edit")
	}
	if r := g.Run(context.Background(), tools.NameNoteQuery, []byte(`{"action":"invalid"}`)); !r.IsError || b.calls != 2 {
		t.Fatal("invalid query reached backend")
	}
}

func TestNoteQueryPreservesFailureStatusAndRemovesOldName(t *testing.T) {
	b := &noteTestBackend{}
	g := Gate{Backend: b, NotesEnabled: true, Approver: func(context.Context, Request) (bool, string, error) { return true, "", nil }}
	for _, status := range []string{"invalid_reference", "not_found", "version_conflict", "validation_error", "storage_error"} {
		b.response = `{"status":"` + status + `","message":"reason"}`
		b.responseErr = errors.New("domain failure")
		for _, call := range []struct{ name, args string }{
			{tools.NameNoteQuery, `{"action":"search"}`},
			{tools.NameNoteEdit, `{"action":"create","title":"n","body":"b"}`},
		} {
			r := g.Run(context.Background(), call.name, []byte(call.args))
			if !r.IsError || !strings.Contains(r.Text, `"status":"`+status+`"`) {
				t.Fatalf("lost status: %+v", r)
			}
		}
	}
	b.response = ""
	if r := g.Run(context.Background(), tools.NameNoteQuery, []byte(`{"action":"search"}`)); !r.IsError || !strings.Contains(r.Text, `"status":"storage_error"`) {
		t.Fatalf("transport failure lost: %+v", r)
	}
	count := b.calls
	if r := g.Run(context.Background(), "notes_query", []byte(`{"action":"search"}`)); !r.IsError || b.calls != count {
		t.Fatal("old tool executed")
	}
}

func TestNoteWriteRequiresIndependentConsent(t *testing.T) {
	b := &noteTestBackend{}
	g := Gate{Backend: b, NotesEnabled: true, Mode: ModeAuto}
	raw := []byte(`{"action":"create","title":"test","body":"draft"}`)
	run := func(ctx context.Context) Result { return g.Run(ctx, tools.NameNoteEdit, raw) }
	if !run(t.Context()).Denied {
		t.Fatal("missing approver accepted")
	}
	g.Approver = func(context.Context, Request) (bool, string, error) { return false, "", nil }
	if !run(t.Context()).Denied {
		t.Fatal("declined write accepted")
	}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	g.Approver = func(context.Context, Request) (bool, string, error) { cancel(); return true, "", nil }
	if !run(ctx).Denied || b.calls != 0 {
		t.Fatal("cancelled write reached storage")
	}
	g.NotesWriteFullAccess = true
	g.Approver = nil
	if !run(t.Context()).Denied {
		t.Fatal("external server accepted write without full access")
	}
	g.Mode = ModeAllowAll
	if r := run(t.Context()); r.IsError || b.calls != 1 {
		t.Fatal(r)
	}
}
