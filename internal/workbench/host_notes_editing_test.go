// Modified for pshell in 2026 under the Apache License, Version 2.0.

package workbench

import (
	"testing"

	"github.com/vivaui/viva/gfx"
)

// The notes field edits through the framework's real keyboard path like every
// other host form field: typing, pasting and the undo of both reach the
// multiline editor, a wrapped remark keeps every row, and Enter makes a new
// line instead of submitting the form.
func TestHostNotesFieldEditsWithTheFrameworkKeyboard(t *testing.T) {
	state := newTestState(t, testOptions(t))
	state.Click(hitAddHost)
	driver := formEditingDriver(t, state)

	focusFormField(t, driver, hitDialogNotes)
	editor := state.EditorFor(hitDialogNotes)
	formChord(t, driver, gfx.ModifierControl, 'a')
	if err := driver.Type("rack B4, port 12"); err != nil {
		t.Fatal(err)
	}
	if editor.String() != "rack B4, port 12" {
		t.Fatalf("typing=%q", editor.String())
	}

	// A multiline paste keeps its rows: the notes are the one field that
	// takes them, and the form does not submit.
	driver.SetClipboard("维护窗口 周三 22:00–23:00\n备份后重启")
	formChord(t, driver, gfx.ModifierControl, 'v')
	if got := editor.String(); got != "rack B4, port 12维护窗口 周三 22:00–23:00\n备份后重启" {
		t.Fatalf("paste=%q", got)
	}
	if err := driver.Key(gfx.KeyEnter, 0); err != nil {
		t.Fatal(err)
	}
	if got := editor.String(); got != "rack B4, port 12维护窗口 周三 22:00–23:00\n备份后重启\n" {
		t.Fatalf("enter=%q", got)
	}
	if state.modal != modalNewHost {
		t.Fatalf("Enter in the notes field submitted the form: modal=%d", state.modal)
	}

	formChord(t, driver, gfx.ModifierControl, 'z')
	if editor.String() != "rack B4, port 12维护窗口 周三 22:00–23:00\n备份后重启" {
		t.Fatalf("undo lost the pasted rows: %q", editor.String())
	}
	formChord(t, driver, gfx.ModifierControl, 'y')
	if editor.String() != "rack B4, port 12维护窗口 周三 22:00–23:00\n备份后重启\n" {
		t.Fatalf("redo=%q", editor.String())
	}

	// The remark saves with the host and reads back with its rows.
	state.editor.label.Insert("Noted")
	state.editor.address.Insert("noted.example.com")
	state.Click(hitDialogSubmit)
	if state.modal != modalNone || state.dialogError != "" {
		t.Fatalf("submit: modal=%d error=%q", state.modal, state.dialogError)
	}
	var saved Host
	for _, host := range state.hosts {
		if host.Label == "Noted" {
			saved = host
		}
	}
	if saved.Label == "" {
		t.Fatal("the host was not saved")
	}
	// The saved remark keeps its rows; the save trims the trailing line.
	if saved.Notes != "rack B4, port 12维护窗口 周三 22:00–23:00\n备份后重启" {
		t.Fatalf("saved notes=%q", saved.Notes)
	}
}
