// Modified for pshell in 2026 under the Apache License, Version 2.0.

package workbench

import (
	"github.com/vivaui/viva/gfx"
)

// The Host list group of Settings chooses which columns the hosts list shows.
// Every column is on until the user turns it off, so the list reads as it
// always has on a fresh install.

var (
	hitSettingsHostColumnAddress  = tree.ID(settingsHits, "host-column-address")
	hitSettingsHostColumnNotes    = tree.ID(settingsHits, "host-column-notes")
	hitSettingsHostColumnProtocol = tree.ID(settingsHits, "host-column-protocol")
	hitSettingsHostColumnTags     = tree.ID(settingsHits, "host-column-tags")
	hitSettingsHostColumnStatus   = tree.ID(settingsHits, "host-column-status")
)

// hostColumnSwitches pairs each column's switch with its key.
var hostColumnSwitches = [...]struct {
	id  gfx.ID
	key hostColumnKey
}{
	{hitSettingsHostColumnAddress, hostColumnAddress},
	{hitSettingsHostColumnNotes, hostColumnNotes},
	{hitSettingsHostColumnProtocol, hostColumnProtocol},
	{hitSettingsHostColumnTags, hostColumnTags},
	{hitSettingsHostColumnStatus, hostColumnStatus},
}

// clickHostColumnSettings handles the group's switches. It reports whether the
// press was one of this group's, so the click pass can stop looking.
func (state *State) clickHostColumnSettings(id gfx.ID) bool {
	for _, entry := range hostColumnSwitches {
		if id != entry.id {
			continue
		}
		if state.hostColumns.setEnabled(entry.key, !state.hostColumns.enabled(entry.key)) {
			state.save()
		}
		return true
	}
	return false
}

// paintHostColumnSettings is the Host list group of Settings.
func (state *State) paintHostColumnSettings(page *settingsPage) {
	m := state.messages.HostList
	page.group(m.Group, func() {
		for _, entry := range hostColumnSwitches {
			page.toggleRow(state.hostColumnLabel(entry.key), m.ColumnsDescription,
				state.hostColumns.enabled(entry.key), entry.id)
		}
	})
}

// hostColumnLabel is the column's name as the settings row shows it.
func (state *State) hostColumnLabel(key hostColumnKey) string {
	m := state.messages.HostList
	switch key {
	case hostColumnAddress:
		return m.ColumnAddress
	case hostColumnNotes:
		return m.ColumnNotes
	case hostColumnProtocol:
		return m.ColumnProtocol
	case hostColumnTags:
		return m.ColumnTags
	case hostColumnStatus:
		return m.ColumnStatus
	}
	return ""
}
