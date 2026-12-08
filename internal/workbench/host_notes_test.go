// Modified for pshell in 2026 under the Apache License, Version 2.0.

package workbench

import (
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"

	"github.com/vivaui/viva/gfx"
)

const (
	testNotesFirstLine = "rack B4, port 12"
	testNotesFull      = "rack B4, port 12\n维护窗口 周三 22:00–23:00"
)

// A host's notes are written in the dialog and read back on the host, and they
// survive a restart.
func TestHostDialogWritesAndKeepsMultiLineNotes(t *testing.T) {
	state := newTestState(t, testOptions(t))
	host := state.hosts[0]
	state.selectedHostID = host.ID
	state.openEditHost()
	typeInto(state, hitDialogNotes, testNotesFull)
	state.Click(hitDialogSubmit)
	if state.modal != modalNone {
		t.Fatalf("the dialog stayed open: %q", state.dialogError)
	}
	saved, ok := state.hostByID(host.ID)
	if !ok || saved.Notes != testNotesFull {
		t.Fatalf("the host's notes = %+v, want %q", saved, testNotesFull)
	}

	again := New(state.options)
	defer again.Close()
	restored, ok := again.hostByID(host.ID)
	if !ok || restored.Notes != testNotesFull {
		t.Fatalf("the notes did not survive a restart: %+v", restored)
	}
}

// The form offers the notes field to a host being created, too.
func TestHostDialogOffersNotesToANewHost(t *testing.T) {
	state := newTestState(t, testOptions(t))
	state.openHostDialog()
	if state.EditorFor(hitDialogNotes) == nil {
		t.Fatal("the new-host dialog has no notes field")
	}
	typeInto(state, hitDialogLabel, "noted")
	typeInto(state, hitDialogAddress, "noted.example.com")
	typeInto(state, hitDialogNotes, testNotesFull)
	state.Click(hitDialogSubmit)
	if state.modal != modalNone {
		t.Fatalf("the dialog stayed open: %q", state.dialogError)
	}
	host, ok := state.hostByLabel("noted")
	if !ok || host.Notes != testNotesFull {
		t.Fatalf("the new host = %+v, want notes %q", host, testNotesFull)
	}
}

// Notes survive a real save to disk and come back through decodeHosts.
func TestHostNotesSurviveSaveAndReload(t *testing.T) {
	options := freshOptions(t)
	options.StatePath = filepath.Join(filepath.Dir(options.KnownHostsPath), "config.db")
	state := newTestState(t, options)
	host := Host{ID: state.nextHostID, Label: "legacy", Address: "legacy.example.com", Port: 22, Notes: testNotesFull}
	state.nextHostID++
	host.finish()
	state.hosts = append(state.hosts, host)
	state.save()
	saved, _, err := loadState(options.StatePath)
	if err != nil {
		t.Fatalf("loadState: %v", err)
	}
	if len(saved.Hosts) != 1 || saved.Hosts[0].Notes != testNotesFull {
		t.Fatalf("reloaded hosts lost the notes: %+v", saved.Hosts)
	}
	restored, _ := decodeHosts(saved.Hosts, nil, 1)
	if len(restored) != 1 || restored[0].Notes != testNotesFull {
		t.Fatalf("decoded hosts lost the notes: %+v", restored)
	}
}

// A record written before notes existed reads as a host with no note, not as a
// broken one.
func TestHostRecordWithoutNotesFieldStillReads(t *testing.T) {
	entry := savedHost{ID: "old", Label: "old", Address: "old.example.com", Port: 22}
	hosts, _ := decodeHosts([]savedHost{entry}, nil, 1)
	if len(hosts) != 1 || hosts[0].Notes != "" || hosts[0].Address != "old.example.com" {
		t.Fatalf("an old record without notes did not read cleanly: %+v", hosts)
	}
	data := []byte(`[{"id":"old","label":"old","address":"old.example.com","port":22}]`)
	var entries []savedHost
	if err := json.Unmarshal(data, &entries); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	hosts, _ = decodeHosts(entries, nil, 1)
	if len(hosts) != 1 || hosts[0].Notes != "" {
		t.Fatalf("an old JSON record without notes did not read cleanly: %+v", hosts)
	}
}

// A backup carries the notes to another computer, as it carries the rest of
// the host.
func TestBackupCarriesHostNotes(t *testing.T) {
	source, _, _ := backupTestState(t)
	host := source.hosts[0]
	index := source.hostIndex(host.ID)
	if index < 0 {
		t.Fatal("the source host vanished")
	}
	edited := source.hosts[index]
	edited.Notes = testNotesFull
	source.replaceHost(index, host, edited)
	source.save()

	_, options := newWorld(t)
	target := newTestState(t, options)
	restoreTestBackup(t, target, source)
	restored, ok := target.hostByID(host.ID)
	if !ok || restored.Notes != testNotesFull {
		t.Fatalf("the restored host lost the notes: %+v", restored)
	}
}

// The list shows one line of the note in its own column, and hovering that
// line offers the whole remark.
func TestHostListShowsTheNotesColumnWithAHoverTip(t *testing.T) {
	state := newTestState(t, testOptions(t))
	host := state.hosts[0]
	host.Notes = testNotesFull
	state.hosts[0] = host
	canvas, texts := paintedTexts(state)
	if !contains(texts, testNotesFirstLine) {
		t.Fatalf("the list does not show the notes' first line: %v", texts)
	}
	if contains(texts, "维护窗口") {
		t.Fatal("the list shows more than the notes' first line")
	}
	var line gfx.Text
	found := false
	for _, text := range canvas.Texts() {
		if strings.Contains(text.Value, testNotesFirstLine) {
			line, found = text, true
		}
	}
	if !found {
		t.Fatal("the notes line is not painted")
	}
	hint := canvas.HoverHintAt(Tree().Feature(shellPageRoot), line.Bounds.X+line.Bounds.Width/2, line.Bounds.Y+line.Bounds.Height/2)
	if hint.Text != testNotesFull {
		t.Fatalf("hovering the notes line gives %q, want the whole remark %q", hint.Text, testNotesFull)
	}
}

// A first line too long for the column ends in an ellipsis instead of running
// into the tags.
func TestHostListEllipsizesALongNotesLine(t *testing.T) {
	state := newTestState(t, testOptions(t))
	host := state.hosts[0]
	host.Notes = "a very long first line of the note that no reasonable notes column has room for, ending here"
	state.hosts[0] = host
	canvas, _ := paintedTexts(state)
	var line gfx.Text
	found := false
	for _, text := range canvas.Texts() {
		if strings.Contains(text.Value, "a very long first line") {
			line, found = text, true
		}
	}
	if !found {
		t.Fatal("the long notes line is not painted")
	}
	if !strings.HasSuffix(line.Value, "…") {
		t.Fatalf("the notes line %q does not end in an ellipsis", line.Value)
	}
	var status gfx.Text
	for _, text := range canvas.Texts() {
		if strings.Contains(text.Value, "Not connected") {
			status = text
		}
	}
	if status.Bounds.X == 0 {
		t.Fatal("the row has no status")
	}
	if line.Bounds.X+line.Bounds.Width > status.Bounds.X {
		t.Fatalf("the notes line runs under the status: notes %+v status %+v", line.Bounds, status.Bounds)
	}
}

// notesNarrowCase builds a fresh state for one switch combination, so the
// cases never inherit each other's switches.
func notesNarrowCase(t *testing.T, hidden hostColumnKey) *State {
	t.Helper()
	state := newTestState(t, testOptions(t))
	state.hosts[0].Notes = testNotesFull
	switch hidden {
	case hostColumnTags:
		state.Click(hitSettingsHostColumnTags)
	case hostColumnProtocol:
		state.Click(hitSettingsHostColumnProtocol)
	}
	return state
}

// The notes column survives the narrowest window the app supports, with the
// badge columns shown and with each of them switched off, and its hover tip
// still offers the whole remark.
func TestHostListKeepsTheNotesColumnAtTheNarrowestWindow(t *testing.T) {
	narrow := gfx.Size{Width: MinimumWindowWidth, Height: 900}
	for _, hidden := range []hostColumnKey{0, hostColumnTags, hostColumnProtocol} {
		state := notesNarrowCase(t, hidden)
		canvas, texts := paintAt(state, narrow)
		if !contains(texts, testNotesFirstLine) {
			t.Fatalf("the narrow list lost the notes column (hidden switch %v)", hidden)
		}
		var line gfx.Text
		found := false
		for _, text := range canvas.Texts() {
			if strings.Contains(text.Value, testNotesFirstLine) {
				line, found = text, true
			}
		}
		if !found {
			t.Fatalf("the notes line is not painted (hidden switch %v)", hidden)
		}
		hint := canvas.HoverHintAt(Tree().Feature(shellPageRoot), line.Bounds.X+line.Bounds.Width/2, line.Bounds.Y+line.Bounds.Height/2)
		if hint.Text != testNotesFull {
			t.Fatalf("hovering the narrow notes line gives %q, want the whole remark (hidden switch %v)", hint.Text, hidden)
		}
	}
}

// The group tree beside the list takes its widest supported pane at the
// narrowest window: the list's rows are then at their narrowest, and the
// notes column with its hover tip survives them.
func TestHostListKeepsTheNotesColumnBesideTheWidestGroupTree(t *testing.T) {
	state := newTestState(t, testOptions(t))
	state.hosts[0].Group = "Team"
	state.hosts[0].Notes = testNotesFull
	state.hostDataChanged()
	state.hostSide.open = true
	state.hostSide.width = hostSideMaxWidth
	canvas, texts := paintAt(state, gfx.Size{Width: MinimumWindowWidth, Height: 900})
	if !state.hostSide.visible {
		t.Fatal("the group tree pane is not shown")
	}
	if !contains(texts, testNotesFirstLine) {
		t.Fatalf("the narrowest list row lost the notes column: %v", texts)
	}
	var line gfx.Text
	found := false
	for _, text := range canvas.Texts() {
		if strings.Contains(text.Value, testNotesFirstLine) {
			line, found = text, true
		}
	}
	if !found {
		t.Fatal("the notes line is not painted")
	}
	hint := canvas.HoverHintAt(Tree().Feature(shellPageRoot), line.Bounds.X+line.Bounds.Width/2, line.Bounds.Y+line.Bounds.Height/2)
	if hint.Text != testNotesFull {
		t.Fatalf("hovering the notes line gives %q, want the whole remark", hint.Text)
	}
}

// The notes entry survives the narrowest row a three-level group indents: the
// address gives way, the name keeps its least readable width, and the notes
// keep a compact entry whose hover tip still opens the whole remark.
func TestHostListKeepsACompactNotesEntryUnderNestedGroups(t *testing.T) {
	state := newTestState(t, testOptions(t))
	state.hosts[0].Group = "Team/Prod/EU"
	state.hosts[0].Notes = testNotesFull
	state.hostDataChanged()
	state.hostSide.open = true
	state.hostSide.width = hostSideMaxWidth
	canvas, texts := paintAt(state, gfx.Size{Width: MinimumWindowWidth, Height: 900})
	if !state.hostSide.visible {
		t.Fatal("the group tree pane is not shown")
	}
	// The compact entry is ellipsized, so its painted text is a prefix of the
	// remark's first line.
	var line gfx.Text
	found := false
	for _, text := range canvas.Texts() {
		trimmed := strings.TrimSuffix(text.Value, "…")
		if trimmed != "" && strings.HasPrefix(testNotesFull, trimmed) && strings.HasPrefix(trimmed, "rack") {
			line, found = text, true
		}
	}
	if !found {
		t.Fatalf("the nested group's row lost the notes entry: %v", texts)
	}
	hint := canvas.HoverHintAt(Tree().Feature(shellPageRoot), line.Bounds.X+line.Bounds.Width/2, line.Bounds.Y+line.Bounds.Height/2)
	if hint.Text != testNotesFull {
		t.Fatalf("hovering the compact notes entry gives %q, want the whole remark", hint.Text)
	}
}
