// Modified for pshell in 2026 under the Apache License, Version 2.0.

package workbench

import (
	"testing"
)

// A fresh install shows every column, and the persisted form restores exactly
// the choice it saved.
func TestRestoreHostColumnPreferences(t *testing.T) {
	if got := restoreHostColumnPreferences(""); got != defaultHostColumnPreferences() {
		t.Fatalf("an empty value = %+v, want every column on", got)
	}
	value := "address:1,notes:0,tags:1,status:0"
	got := restoreHostColumnPreferences(value)
	if got.String() != value {
		t.Fatalf("restore(%q).String() = %q", value, got.String())
	}
	// A column the value does not mention stays visible, as it always was.
	if got := restoreHostColumnPreferences("notes:0"); !got.enabled(hostColumnAddress) || got.enabled(hostColumnNotes) ||
		!got.enabled(hostColumnTags) || !got.enabled(hostColumnStatus) {
		t.Fatalf("restore(%q) = %+v, want only notes off", "notes:0", got)
	}
	// Unknown, duplicate and unreadable tokens are ignored.
	if got := restoreHostColumnPreferences("notes:0,notes:1,color:1,size:yes"); got.String() != "address:1,notes:0,tags:1,status:1" {
		t.Fatalf("restore with stray tokens = %q", got.String())
	}
	// A value nothing in it can be read restores the defaults rather than
	// hiding the list's columns.
	if got := restoreHostColumnPreferences("garbage"); got != defaultHostColumnPreferences() {
		t.Fatalf("restore(%q) = %+v, want the defaults", "garbage", got)
	}
	if got := restoreHostColumnPreferences("address,notes,tags"); got != defaultHostColumnPreferences() {
		t.Fatalf("restore without states = %+v, want every column on", got)
	}
}

// Turning a column off takes it out of the list and out of the next start.
func TestHostColumnSwitchPersistsAndHidesTheNotesColumn(t *testing.T) {
	state := newTestState(t, testOptions(t))
	state.hosts[0].Notes = testNotesFull
	if _, texts := paintedTexts(state); !contains(texts, testNotesFirstLine) {
		t.Fatal("the notes column is off by default")
	}

	state.Click(hitSettingsHostColumnNotes)
	if state.hostColumns.enabled(hostColumnNotes) {
		t.Fatal("the switch did not turn the column off")
	}
	if _, texts := paintedTexts(state); contains(texts, testNotesFirstLine) {
		t.Fatal("the list still shows notes after the switch turned them off")
	}

	again := New(state.options)
	defer again.Close()
	if again.hostColumns.enabled(hostColumnNotes) {
		t.Fatal("the switch did not survive a restart")
	}
	if _, texts := paintedTexts(again); contains(texts, testNotesFirstLine) {
		t.Fatal("the restarted list still shows notes")
	}

	again.Click(hitSettingsHostColumnNotes)
	if _, texts := paintedTexts(again); !contains(texts, testNotesFirstLine) {
		t.Fatal("turning the column back on lost the notes")
	}
}

// The other columns' switches leave the notes column alone.
func TestHostColumnSwitchesAreIndependent(t *testing.T) {
	state := newTestState(t, testOptions(t))
	state.Click(hitSettingsHostColumnTags)
	if state.hostColumns.enabled(hostColumnTags) {
		t.Fatal("the tags switch did not turn the column off")
	}
	if !state.hostColumns.enabled(hostColumnNotes) || !state.hostColumns.enabled(hostColumnAddress) || !state.hostColumns.enabled(hostColumnStatus) {
		t.Fatal("the tags switch moved another column")
	}
	// The settings group offers one switch per column, named as the columns are.
	m := state.messages.HostList
	if state.hostColumnLabel(hostColumnAddress) != m.ColumnAddress || state.hostColumnLabel(hostColumnNotes) != m.ColumnNotes ||
		state.hostColumnLabel(hostColumnTags) != m.ColumnTags || state.hostColumnLabel(hostColumnStatus) != m.ColumnStatus {
		t.Fatal("a column switch is named by another column")
	}
}

// The settings page offers the switches in a group of its own, named as the
// columns they switch.
func TestHostColumnSettingsGroupIsOnTheConnectionPage(t *testing.T) {
	state := newTestState(t, testOptions(t))
	state.activeSection = sectionSettings
	state.settingsCategory = settingsConnection
	_, texts := paintedTexts(state)
	if !contains(texts, state.messages.HostList.Group) {
		t.Fatalf("the settings page has no %q group: %v", state.messages.HostList.Group, texts)
	}
	for _, label := range []string{state.messages.HostList.ColumnAddress, state.messages.HostList.ColumnNotes,
		state.messages.HostList.ColumnTags, state.messages.HostList.ColumnStatus} {
		if !contains(texts, label) {
			t.Fatalf("the settings page has no %q row", label)
		}
	}
}
