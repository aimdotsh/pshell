// Copyright 2026 pshell contributors
// SPDX-License-Identifier: Apache-2.0

package workbench

import (
	"bytes"
	"context"
	"errors"
	"slices"

	"pshell/internal/ai/tools"
	"pshell/internal/configstore"
)

// The window replaces saved payloads, never edits their bytes in place. Copy
// the relevant map entries so a save during the SQL read can be detected
// even when it advances the same configBase in place.
type noteQuerySource struct {
	store      *configstore.Store
	protection *applicationProtection
	records    map[configstore.Key][]byte
	local      []byte
}

func (s *State) noteQuerySource() (noteQuerySource, error) {
	if s.config == nil || s.configBase == nil || s.saveBlocked || s.pauseSave > 0 {
		return noteQuerySource{}, errors.New("note storage is unavailable")
	}
	src := noteQuerySource{store: s.config, protection: s.appProtection, records: make(map[configstore.Key][]byte, len(s.notes.list)), local: s.configBase.local}
	for key, raw := range s.configBase.payloads {
		if key.Kind == "note" || key.Kind == "note-folder" {
			src.records[key] = raw
		}
	}
	return src, nil
}

func (src noteQuerySource) current(s *State) bool {
	if src.store != s.config || s.configBase == nil || s.saveBlocked || s.pauseSave > 0 || !bytes.Equal(src.local, s.configBase.local) {
		return false
	}
	count := 0
	for key, raw := range s.configBase.payloads {
		if key.Kind == "note" || key.Kind == "note-folder" {
			if !bytes.Equal(raw, src.records[key]) {
				return false
			}
			count++
		}
	}
	return count == len(src.records)
}

type noteQueryData struct {
	db         noteStoreSnapshot
	linkedBase map[string][]byte
}

func (src noteQuerySource) load(ctx context.Context) (noteQueryData, error) {
	entries, local, err := src.store.LoadContext(ctx)
	if err != nil {
		return noteQueryData{}, err
	}
	db, err := decodeNoteStore(entries, local[localKey])
	if err != nil {
		return noteQueryData{}, err
	}
	linkedBase := db.linkedRaw
	if !bytes.Equal(src.local, db.local) {
		base, err := decodeNoteStore(nil, src.local)
		if err != nil {
			return noteQueryData{}, err
		}
		linkedBase = base.linkedRaw
	}
	return noteQueryData{db, linkedBase}, nil
}

// Both the agent and the window-backed MCP server call this from a worker.
// Only guard capture and reconciliation need access to live window state.
func (s *State) queryNotesInBackground(ctx context.Context, a tools.NoteQueryArgs) (string, error) {
	src, err := aiCall(s, ctx, s.noteQuerySource)
	if err != nil {
		return noteQueryFailure(ctx, err)
	}
	data, err := src.load(ctx)
	if err != nil {
		return noteQueryFailure(ctx, err)
	}
	lib, err := aiCall(s, ctx, func() (noteLibrary, error) {
		if !src.current(s) {
			return noteLibrary{}, configstore.ErrConflict
		}
		return s.prepareNoteQuery(a, data)
	})
	if err != nil {
		return noteQueryFailure(ctx, err)
	}
	if err := ctx.Err(); err != nil {
		return "", err
	}
	result, err := lib.query(a)
	if ctx.Err() != nil {
		return "", ctx.Err()
	}
	if s.callbacksClosed.Load() {
		return "", errAIClosed
	}
	if src.protection != nil && src.protection.locked.Load() {
		return "", errAppLocked
	}
	return result, err
}

func noteQueryFailure(ctx context.Context, err error) (string, error) {
	if ctx.Err() != nil {
		return "", ctx.Err()
	}
	if errors.Is(err, errAppLocked) || errors.Is(err, errAIClosed) {
		return "", err
	}
	return noteStorageError(err)
}

// Reconcile on the window thread, including edits made during the read.
// Return detached values only. No editor, watcher or State callback may
// escape into the worker performing search, versioning and JSON encoding.
func (s *State) prepareNoteQuery(a tools.NoteQueryArgs, data noteQueryData) (noteLibrary, error) {
	db := data.db
	if a.Action == "read" || a.Action == "search" || a.Action == "tags" {
		id := ""
		if a.Action == "read" {
			id = a.ID
		}
		if err := s.refreshNoteQuery(id, db, data.linkedBase); err != nil {
			return noteLibrary{}, err
		}
	}
	if a.Action == "search" || a.Action == "read" || a.Action == "folders" {
		if err := s.refreshNoteFolders(db); err != nil {
			return noteLibrary{}, err
		}
	}
	lib := noteLibrary{baseline: db.notePayload, loadSnapshot: func() (noteStoreSnapshot, error) { return db, nil }}
	if a.Action == "read" || a.Action == "search" || a.Action == "tags" {
		if a.Action != "read" {
			lib.notes = make([]savedNote, 0, len(s.notes.list))
		}
		for _, n := range s.notes.list {
			if a.Action == "read" && a.ID != n.ID {
				continue
			}
			n = s.noteBrowserNote(n)
			n.Tags = slices.Clone(n.Tags)
			n.Ancestors = slices.Clone(n.Ancestors)
			if n.Link != nil {
				link := *n.Link
				n.Link = &link
			}
			lib.notes = append(lib.notes, n)
		}
	}
	lib.folders = slices.Clone(s.notes.folders)
	for i, f := range lib.folders {
		if f.Link != nil {
			link := *f.Link
			link.Hidden = slices.Clone(link.Hidden)
			lib.folders[i].Link = &link
		}
	}
	return lib, nil
}
