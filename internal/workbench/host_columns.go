// Modified for pshell in 2026 under the Apache License, Version 2.0.

package workbench

import (
	"strconv"
	"strings"
)

// hostColumnKey is one column of the hosts list the user can switch off. The
// name is always shown and has no key of its own.
type hostColumnKey uint8

const (
	hostColumnAddress hostColumnKey = iota
	hostColumnNotes
	hostColumnProtocol
	hostColumnTags
	hostColumnStatus
	hostColumnCount
)

type hostColumnEntry struct {
	Key     hostColumnKey
	Enabled bool
}

// hostColumnPreferences keeps which columns the hosts list shows. Every column
// is visible until the user turns it off, so a fresh install reads the list as
// it always has, with the notes column the issue adds.
type hostColumnPreferences struct {
	entries [hostColumnCount]hostColumnEntry
}

func defaultHostColumnPreferences() hostColumnPreferences {
	return hostColumnPreferences{entries: [...]hostColumnEntry{
		{Key: hostColumnAddress, Enabled: true},
		{Key: hostColumnNotes, Enabled: true},
		{Key: hostColumnProtocol, Enabled: true},
		{Key: hostColumnTags, Enabled: true},
		{Key: hostColumnStatus, Enabled: true},
	}}
}

func (prefs *hostColumnPreferences) reset() {
	*prefs = defaultHostColumnPreferences()
}

func (prefs *hostColumnPreferences) enabled(key hostColumnKey) bool {
	for _, entry := range prefs.entries {
		if entry.Key == key {
			return entry.Enabled
		}
	}
	return false
}

// setEnabled turns one column on or off and reports whether anything changed.
func (prefs *hostColumnPreferences) setEnabled(key hostColumnKey, enabled bool) bool {
	for index := range prefs.entries {
		if prefs.entries[index].Key != key {
			continue
		}
		if prefs.entries[index].Enabled == enabled {
			return false
		}
		prefs.entries[index].Enabled = enabled
		return true
	}
	return false
}

// String is the persisted form: address:1,notes:0,tags:1,status:1.
func (prefs hostColumnPreferences) String() string {
	var values [hostColumnCount]string
	for index, entry := range prefs.entries {
		enabled := "0"
		if entry.Enabled {
			enabled = "1"
		}
		values[index] = hostColumnKeyName(entry.Key) + ":" + enabled
	}
	return strings.Join(values[:], ",")
}

func hostColumnKeyName(key hostColumnKey) string {
	switch key {
	case hostColumnAddress:
		return "address"
	case hostColumnNotes:
		return "notes"
	case hostColumnProtocol:
		return "protocol"
	case hostColumnTags:
		return "tags"
	case hostColumnStatus:
		return "status"
	}
	return ""
}

func hostColumnKeyFromName(value string) (hostColumnKey, bool) {
	switch value {
	case "address":
		return hostColumnAddress, true
	case "notes":
		return hostColumnNotes, true
	case "protocol":
		return hostColumnProtocol, true
	case "tags":
		return hostColumnTags, true
	case "status":
		return hostColumnStatus, true
	}
	return 0, false
}

// restoreHostColumnPreferences upgrades the persisted form. Unknown, duplicate
// and unrecognized tokens are ignored; a column the value does not mention
// keeps its default of visible, and a value nothing in it can be read restores
// every column, so a damaged value cannot hide the list's columns.
func restoreHostColumnPreferences(value string) hostColumnPreferences {
	if value == "" {
		return defaultHostColumnPreferences()
	}
	result := defaultHostColumnPreferences()
	seen := [hostColumnCount]bool{}
	recognized := 0
	for _, token := range strings.Split(value, ",") {
		name, state, hasState := strings.Cut(strings.TrimSpace(token), ":")
		key, ok := hostColumnKeyFromName(name)
		if !ok || seen[key] {
			continue
		}
		recognized++
		seen[key] = true
		if !hasState {
			continue
		}
		parsed, err := strconv.ParseBool(strings.TrimSpace(state))
		if err != nil {
			continue
		}
		result.setEnabled(key, parsed)
	}
	if recognized == 0 {
		return defaultHostColumnPreferences()
	}
	return result
}
