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
	value := "address:1,notes:0,protocol:1,tags:1,status:0"
	got := restoreHostColumnPreferences(value)
	if got.String() != value {
		t.Fatalf("restore(%q).String() = %q", value, got.String())
	}
	// A column the value does not mention stays visible, as it always was.
	if got := restoreHostColumnPreferences("notes:0"); !got.enabled(hostColumnAddress) || got.enabled(hostColumnNotes) ||
		!got.enabled(hostColumnProtocol) || !got.enabled(hostColumnTags) || !got.enabled(hostColumnStatus) {
		t.Fatalf("restore(%q) = %+v, want only notes off", "notes:0", got)
	}
	// Unknown, duplicate and unreadable tokens are ignored.
	if got := restoreHostColumnPreferences("notes:0,notes:1,color:1,size:yes"); got.String() != "address:1,notes:0,protocol:1,tags:1,status:1" {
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
	if !state.hostColumns.enabled(hostColumnNotes) || !state.hostColumns.enabled(hostColumnAddress) ||
		!state.hostColumns.enabled(hostColumnProtocol) || !state.hostColumns.enabled(hostColumnStatus) {
		t.Fatal("the tags switch moved another column")
	}
	// The settings group offers one switch per column, named as the columns are.
	m := state.messages.HostList
	if state.hostColumnLabel(hostColumnAddress) != m.ColumnAddress || state.hostColumnLabel(hostColumnNotes) != m.ColumnNotes ||
		state.hostColumnLabel(hostColumnProtocol) != m.ColumnProtocol || state.hostColumnLabel(hostColumnTags) != m.ColumnTags ||
		state.hostColumnLabel(hostColumnStatus) != m.ColumnStatus {
		t.Fatal("a column switch is named by another column")
	}
}

// Turning the address column off takes the destination out of the rows, keeps
// the name, and the choice survives a restart.
func TestHostColumnSwitchHidesTheAddressColumn(t *testing.T) {
	state := newTestState(t, testOptions(t))
	if _, texts := paintedTexts(state); !contains(texts, "prod.example.com") {
		t.Fatal("the address column is off by default")
	}

	state.Click(hitSettingsHostColumnAddress)
	if state.hostColumns.enabled(hostColumnAddress) {
		t.Fatal("the switch did not turn the address column off")
	}
	_, texts := paintedTexts(state)
	if contains(texts, "prod.example.com") {
		t.Fatal("the list still shows the address after the switch turned it off")
	}
	if !contains(texts, "Production") {
		t.Fatal("hiding the address lost the host's name")
	}

	again := New(state.options)
	defer again.Close()
	if again.hostColumns.enabled(hostColumnAddress) {
		t.Fatal("the switch did not survive a restart")
	}
	if _, texts := paintedTexts(again); contains(texts, "prod.example.com") {
		t.Fatal("the restarted list still shows the address")
	}
}

// Turning the tags column off takes the tags out of the rows; the protocol
// badge follows its own switch.
func TestHostColumnSwitchHidesTheTagsColumn(t *testing.T) {
	state := newTestState(t, testOptions(t))
	host := state.hosts[0]
	host.Tags = "db"
	state.hosts[0] = host
	if _, texts := paintedTexts(state); !contains(texts, "db") {
		t.Fatalf("the tags column is off by default: %v", texts)
	}

	state.Click(hitSettingsHostColumnTags)
	_, texts := paintedTexts(state)
	if contains(texts, "db") {
		t.Fatal("the list still shows the tags after the switch turned them off")
	}
	if !contains(texts, "Production") {
		t.Fatal("hiding the tags lost the host's name")
	}
}

// Turning the status column off takes the session state out of the rows.
func TestHostColumnSwitchHidesTheStatusColumn(t *testing.T) {
	state := newTestState(t, testOptions(t))
	if _, texts := paintedTexts(state); !contains(texts, "Not connected") {
		t.Fatal("the status column is off by default")
	}

	state.Click(hitSettingsHostColumnStatus)
	_, texts := paintedTexts(state)
	if contains(texts, "Not connected") {
		t.Fatal("the list still shows the status after the switch turned it off")
	}
	if !contains(texts, "Production") {
		t.Fatal("hiding the status lost the host's name")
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
		state.messages.HostList.ColumnProtocol, state.messages.HostList.ColumnTags, state.messages.HostList.ColumnStatus} {
		if !contains(texts, label) {
			t.Fatalf("the settings page has no %q row", label)
		}
	}
}

// The protocol badge follows its own switch: turning it off keeps the tags,
// and turning the tags off keeps the badge. The choice survives a restart.
func TestHostColumnSwitchHidesTheProtocolBadgeIndependentlyOfTheTags(t *testing.T) {
	state := newTestState(t, testOptions(t))
	host := state.hosts[0]
	host.Tags = "db"
	state.hosts[0] = host
	protocolLabel := state.hostProtocolTagLabel(state.hosts[0])
	if _, texts := paintedTexts(state); !contains(texts, "db") {
		t.Fatal("the tags column is off by default")
	}
	if _, texts := paintedTexts(state); !contains(texts, protocolLabel) {
		t.Fatalf("the protocol badge is off by default: %v", texts)
	}

	// Turning the protocol badge off takes the badge out of the row and leaves
	// the tags; the choice survives a restart.
	state.Click(hitSettingsHostColumnProtocol)
	if state.hostColumns.enabled(hostColumnProtocol) {
		t.Fatal("the switch did not turn the protocol badge off")
	}
	if _, texts := paintedTexts(state); contains(texts, protocolLabel) {
		t.Fatal("the list still shows the protocol badge after the switch turned it off")
	}
	if _, texts := paintedTexts(state); !contains(texts, "db") {
		t.Fatal("hiding the protocol badge lost the tags")
	}
	again := New(state.options)
	defer again.Close()
	if again.hostColumns.enabled(hostColumnProtocol) {
		t.Fatal("the switch did not survive a restart")
	}
	if _, texts := paintedTexts(again); contains(texts, protocolLabel) {
		t.Fatal("the restarted list still shows the protocol badge")
	}

	// Turning the tags off leaves the badge on, and the tags stay hidden after
	// a restart.
	again.Click(hitSettingsHostColumnProtocol)
	if !again.hostColumns.enabled(hostColumnProtocol) {
		t.Fatal("turning the protocol badge back on failed")
	}
	again.Click(hitSettingsHostColumnTags)
	if _, texts := paintedTexts(again); contains(texts, "db") {
		t.Fatal("the list still shows the tags after the switch turned them off")
	}
	if !again.hostColumns.enabled(hostColumnProtocol) {
		t.Fatal("turning the tags off moved the protocol switch")
	}
	if _, texts := paintedTexts(again); !contains(texts, protocolLabel) {
		t.Fatalf("hiding the tags lost the protocol badge: %v", texts)
	}
	restarted := New(state.options)
	defer restarted.Close()
	if restarted.hostColumns.enabled(hostColumnTags) {
		t.Fatal("the tags switch did not survive a restart")
	}
	if _, texts := paintedTexts(restarted); contains(texts, "db") {
		t.Fatal("the restarted list still shows the tags")
	}
	if _, texts := paintedTexts(restarted); !contains(texts, protocolLabel) {
		t.Fatalf("the restart lost the protocol badge: %v", texts)
	}
}
