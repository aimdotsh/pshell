// Modified for pshell in 2026 under the Apache License, Version 2.0.

package workbench

import (
	"testing"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
)

// Use the same generic text provider as the desktop entry point. No field-specific
// shortcut handlers: host, settings, and secure fields must all work in Viva.
func formEditingDriver(t *testing.T, state *State) *app.Driver {
	t.Helper()
	var input app.TextInput
	config := app.Config{
		// 1204 keeps the whole host form, the notes row included, on screen:
		// the OTP field and its buttons sit past the fold of a 1100px window.
		Title: "form editing", Width: 1400, Height: 1204, Tree: Tree(),
		Paint: state.Paint, OnPointer: state.Pointer, OnKey: state.Key,
		OnShortcut: state.Shortcut, OnResize: state.Resize,
		TextInput: func(context app.TextInputContext) *app.TextInput {
			if context.Terminal {
				return state.TerminalInput(context)
			}
			if special := state.TerminalFindInput(context); special != nil {
				return special
			}
			if special := state.AIPanelInput(context); special != nil {
				return special
			}
			editor := state.EditorFor(context.ID)
			if editor == nil {
				return nil
			}
			input = app.TextInput{Editor: editor}
			return &input
		},
	}
	driver, err := app.NewDriver(state.WindowConfig(config), nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(driver.Close)
	return driver
}

func focusFormField(t *testing.T, driver *app.Driver, id gfx.ID) {
	t.Helper()
	for _, hit := range driver.Snapshot().Hits {
		if hit.ID != id || hit.IsLabel || (hit.Role != gfx.RoleTextField && hit.Role != gfx.RoleCombobox) {
			continue
		}
		if err := driver.Click(hit.Bounds.X+hit.Bounds.Width/2, hit.Bounds.Y+hit.Bounds.Height/2); err != nil {
			t.Fatal(err)
		}
		if driver.Snapshot().Focused != id {
			t.Fatalf("field %s did not receive focus", tree.Text(id))
		}
		return
	}
	t.Fatalf("field %s was not painted", tree.Text(id))
}

func formChord(t *testing.T, driver *app.Driver, mods gfx.Modifiers, key rune) {
	t.Helper()
	if handled, err := driver.ShortcutChord(mods, key); err != nil || !handled {
		t.Fatalf("%c handled=%v err=%v", key, handled, err)
	}
}
