// Modified for pshell in 2026 under the Apache License, Version 2.0.

package gate

import (
	"context"
	"encoding/json"

	"pshell/internal/ai/risk"
	"pshell/internal/ai/tools"
)

// NotesBackend is optional: a backend that has no note library (or was not
// given access to one) leaves the note tools unavailable.
type NotesBackend interface {
	QueryNote(context.Context, tools.NoteQueryArgs) (string, error)
	EditNote(context.Context, tools.NoteEditArgs) (string, error)
}

func (g Gate) runNotesTool(ctx context.Context, name string, raw json.RawMessage) Result {
	b, ok := g.Backend.(NotesBackend)
	if !g.NotesEnabled || !ok {
		return Result{Text: "note tools are unavailable", IsError: true}
	}
	if name == tools.NameNoteEdit && g.NotesWriteFullAccess && g.Mode != ModeAllowAll {
		return Result{Text: "note_edit requires full access", IsError: true, Denied: true}
	}
	var value string
	var err error
	if name == tools.NameNoteQuery {
		a, e := tools.DecodeNoteQuery(raw)
		if e != nil {
			return notesFailure("validation_error", e)
		}
		value, err = b.QueryNote(ctx, a)
	} else {
		a, e := tools.DecodeNoteEdit(raw)
		if e != nil {
			return notesFailure("validation_error", e)
		}
		// A write can update a linked file. Terminal auto-approval never
		// grants note access. External full-access servers opt in separately.
		if !g.NotesWriteFullAccess {
			if g.Approver == nil || ctx.Err() != nil {
				return Result{Text: "note edit requires approval", IsError: true, Denied: true}
			}
			approved, _, approveErr := g.Approver(ctx, Request{
				Tool: name, Kind: tools.NoteWrite, NoteEdit: &a, Summary: "Local note change: " + a.Action,
				Assessment: risk.Assessment{Level: risk.High},
			})
			if approveErr != nil || !approved || ctx.Err() != nil {
				return Result{Text: "note edit was not approved", IsError: true, Denied: true}
			}
		}
		value, err = b.EditNote(ctx, a)
	}
	var status struct {
		Status string `json:"status"`
	}
	_ = json.Unmarshal([]byte(value), &status)
	// Domain failures carry their precise status even alongside a Go error.
	// Only transport failures without a structured result need a fallback.
	if err != nil && status.Status == "" {
		return notesFailure("storage_error", err)
	}
	return Result{Text: value, IsError: err != nil || status.Status != "" && status.Status != "saved"}
}

func notesFailure(status string, err error) Result {
	raw, _ := json.Marshal(map[string]any{"status": status, "library_saved": false, "message": err.Error()})
	return Result{Text: string(raw), IsError: true}
}
