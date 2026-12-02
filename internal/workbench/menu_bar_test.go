package workbench

import (
	"testing"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/keymap"
	"pshell/internal/i18n"
)

// The macOS File menu shows each action's chord. Rebinding one must rebuild the
// menu, or it keeps showing and running the old chord.
func TestRebindingAShortcutRebuildsTheMenuBar(t *testing.T) {
	options := testOptions(t)
	var menus [][]app.Menu
	options.SetMenuBar = func(menu []app.Menu) error {
		menus = append(menus, menu)
		return nil
	}
	state := newTestState(t, options)
	state.SyncMenuBar()
	if len(menus) != 1 {
		t.Fatalf("initial menu installs = %d, want 1", len(menus))
	}

	chord := keymap.Chord{Modifiers: keymap.Primary | gfx.ModifierAlt | gfx.ModifierShift, Char: 'q'}
	if conflict, ok := state.shortcuts.bind(shortcutSettings, chord); !ok {
		t.Fatalf("rebinding Settings conflicted with %v", conflict)
	}
	state.SyncMenuBar()
	if len(menus) != 2 {
		t.Fatalf("menu installs after rebinding = %d, want a rebuild", len(menus))
	}
	found := false
	for _, menu := range menus[1] {
		for _, item := range menu.Items {
			if item.Shortcut == chord {
				found = true
			}
		}
	}
	if !found {
		t.Fatalf("the rebuilt menu does not carry the new Settings chord %v", chord)
	}
}

func TestHelpMenu(t *testing.T) {
	options := testOptions(t)
	var installed []app.Menu
	options.SetMenuBar = func(menus []app.Menu) error {
		installed = menus
		return nil
	}
	var opened []string
	options.OpenURL = func(url string) error {
		opened = append(opened, url)
		return nil
	}
	state := newTestState(t, options)
	for _, test := range []struct {
		language i18n.Language
		help     string
		about    string
	}{
		{i18n.English, "Help", "About"},
		{i18n.Chinese, "帮助", "关于"},
		{i18n.TraditionalChinese, "幫助", "關於"},
	} {
		state.setLanguage(test.language)
		state.SyncMenuBar()
		if len(installed) != 4 {
			t.Fatalf("%s menu count = %d, want 4", test.language, len(installed))
		}
		for index, want := range []string{state.messages.MenuFile, state.messages.MenuEdit, state.messages.MenuView, test.help} {
			if installed[index].Title != want {
				t.Errorf("%s menu %d = %q, want %q", test.language, index, installed[index].Title, want)
			}
		}
		items := installed[3].Items
		if len(items) != 2 || items[0].Title != test.about || items[1].Title != test.help {
			t.Fatalf("%s Help menu items do not match About and Help in order", test.language)
		}
	}

	items := installed[3].Items
	for _, item := range items {
		if item.Disabled {
			t.Fatalf("%q is disabled in an unlocked workbench", item.Title)
		}
	}
	if got := items[0].OnSelect(); !got.Handled || !got.Repaint || !state.settingsTab || state.settingsCategory != settingsAbout {
		t.Fatalf("About returned %+v, settings open = %t, category = %v", got, state.settingsTab, state.settingsCategory)
	}
	if got := items[1].OnSelect(); !got.Handled || !got.Repaint || len(opened) != 1 || opened[0] != "https://pshell.liups.com/zh/docs/" {
		t.Fatalf("Help returned %+v and opened %v", got, opened)
	}

	state.selectSettingsCategory(settingsGeneral)
	state.appProtection.locked.Store(true)
	defer state.appProtection.locked.Store(false)
	state.SyncMenuBar()
	for index, item := range installed[3].Items {
		if !item.Disabled {
			t.Errorf("%q is enabled while locked", item.Title)
		}
		for _, callback := range []func() gfx.EventResult{item.OnSelect, items[index].OnSelect} {
			if got := callback(); got.Handled || got.Repaint {
				t.Errorf("locked %q returned %+v", item.Title, got)
			}
		}
	}
	if state.settingsCategory != settingsGeneral || len(opened) != 1 {
		t.Fatalf("locked callbacks changed the category to %v or opened %v", state.settingsCategory, opened)
	}
}
