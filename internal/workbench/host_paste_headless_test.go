//go:build darwin || windows || linux

package workbench

import (
	"testing"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/text"
)

func TestSmartHostPasteForm(t *testing.T) {
	state := newTestState(t, testOptions(t))
	state.openHostDialog()
	editor := &state.editor
	editor.address.Insert("old")
	view := hostFormEditMenuView(t, state)

	hostFilterContextClick(t, view, hitDialogAddress, true)
	view.Driver().SetClipboard("rdp://admin@desktop:bad")
	if err := view.Driver().ChooseTextMenu(app.TextMenuPaste); err != nil {
		t.Fatal(err)
	}
	check := func(kind hostConnectionType, address, user, port, label string) {
		t.Helper()
		if err := view.Rest(); err != nil {
			t.Fatal(err)
		}
		if editor.connectionType() != kind || editor.address.String() != address ||
			editor.user.String() != user || editor.port.String() != port || editor.label.String() != label {
			t.Fatalf("form = %v %q %q %q %q, want %v %q %q %q %q", editor.connectionType(),
				editor.address.String(), editor.user.String(), editor.port.String(), editor.label.String(),
				kind, address, user, port, label)
		}
		if view.Snapshot().Focused != hitDialogAddress {
			t.Fatal("address lost focus")
		}
	}
	check(connectionRDP, "desktop", "admin", "22", "admin@desktop")

	paste := func(value string) {
		t.Helper()
		view.Driver().SetClipboard(value)
		handled, err := view.Driver().ShortcutChord(gfx.ModifierControl, 'v')
		if err != nil || !handled {
			t.Fatalf("paste handled=%t, err=%v", handled, err)
		}
	}
	if err := view.Driver().SelectText(1, 3); err != nil {
		t.Fatal(err)
	}
	paste("ssh root@server")
	check(connectionSSH, "server", "root", "22", "root@server")

	hostFilterContextClick(t, view, hitDialogLabel, false)
	if _, err := view.Driver().ShortcutChord(gfx.ModifierControl, 'a'); err != nil {
		t.Fatal(err)
	}
	paste("My connection")
	hostFilterContextClick(t, view, hitDialogAddress, false)
	paste("mosh root@other:60000")
	check(connectionMosh, "other", "root", "60000", "My connection")

	editor.address.SetSelection(text.Range{Start: 1, End: 4})
	paste("bad value")
	check(connectionMosh, "obad valuer", "root", "60000", "My connection")
}

func TestSmartHostPasteLeavesEditAndCopyAsPlainText(t *testing.T) {
	for _, tc := range []struct {
		name string
		open func(*State, uint32)
	}{
		{"edit", (*State).openEditHostID},
		{"copy", (*State).openCopyHostID},
	} {
		t.Run(tc.name, func(t *testing.T) {
			state := newTestState(t, testOptions(t))
			tc.open(state, state.hosts[0].ID)
			editor := &state.editor
			label, port, kind := editor.label.String(), editor.port.String(), editor.connectionType()
			view := hostFormEditMenuView(t, state)
			hostFilterContextClick(t, view, hitDialogAddress, true)
			editor.address.SetSelection(text.Range{End: editor.address.RuneCount()})
			view.Driver().SetClipboard("vnc://remote:5901")
			if err := view.Driver().ChooseTextMenu(app.TextMenuPaste); err != nil {
				t.Fatal(err)
			}
			if err := view.Rest(); err != nil {
				t.Fatal(err)
			}
			if editor.address.String() != "vnc://remote:5901" || editor.label.String() != label ||
				editor.port.String() != port || editor.connectionType() != kind {
				t.Fatal("ordinary paste changed other host fields")
			}
		})
	}
}

func TestSmartHostPasteInfersVNC(t *testing.T) {
	state := newTestState(t, testOptions(t))
	state.openHostDialog()
	view := hostFormEditMenuView(t, state)
	hostFilterContextClick(t, view, hitDialogAddress, true)
	view.Driver().SetClipboard("49.233.87.45:5901")
	if err := view.Driver().ChooseTextMenu(app.TextMenuPaste); err != nil {
		t.Fatal(err)
	}
	if err := view.Rest(); err != nil {
		t.Fatal(err)
	}
	editor := &state.editor
	if editor.connectionType() != connectionVNC || editor.address.String() != "49.233.87.45" ||
		editor.port.String() != "5901" || editor.label.String() != "49.233.87.45" {
		t.Fatalf("form = %v %q %q %q", editor.connectionType(), editor.address.String(),
			editor.port.String(), editor.label.String())
	}
	if view.Snapshot().Focused != hitDialogAddress {
		t.Fatal("address lost focus after VNC paste")
	}
}

func TestSmartHostPastePreservesPartialUnicodeSelection(t *testing.T) {
	state := newTestState(t, testOptions(t))
	state.openHostDialog()
	view := hostFormEditMenuView(t, state)
	hostFilterContextClick(t, view, hitDialogAddress, false)
	driver := view.Driver()
	if err := driver.Type("前旧值后"); err != nil {
		t.Fatal(err)
	}
	chord := func(key rune) {
		t.Helper()
		handled, err := driver.ShortcutChord(gfx.ModifierControl, key)
		if err != nil || !handled {
			t.Fatalf("Ctrl+%c handled=%t, err=%v", key, handled, err)
		}
	}
	check := func(address, label string) {
		t.Helper()
		if got := state.editor.address.String(); got != address {
			t.Fatalf("address = %q, want %q", got, address)
		}
		if got := state.editor.label.String(); got != label {
			t.Fatalf("label = %q, want %q", got, label)
		}
	}
	if err := driver.SelectText(1, 3); err != nil {
		t.Fatal(err)
	}
	driver.SetClipboard("中文主机")
	chord('v')
	check("前中文主机后", "")
	chord('z')
	check("前旧值后", "")
	if selected := state.editor.address.Selection(); selected != (text.Range{Start: 1, End: 3}) {
		t.Fatalf("undo restored selection %+v, want [1,3)", selected)
	}
	chord('y')
	check("前中文主机后", "")

	chord('a')
	chord('v')
	check("中文主机", "中文主机")
}

func TestSmartHostPasteSSHPort(t *testing.T) {
	for name, field := range map[string]gfx.ID{"label": hitDialogLabel, "address": hitDialogAddress} {
		t.Run(name, func(t *testing.T) {
			state := newTestState(t, testOptions(t))
			state.openHostDialog()
			view := hostFormEditMenuView(t, state)
			hostFilterContextClick(t, view, field, false)
			pasteClipboard(t, view, "ssh -p 1007 f007@landan.heiyu.space")
			editor := &state.editor
			if editor.connectionType() != connectionSSH || editor.user.String() != "f007" ||
				editor.address.String() != "landan.heiyu.space" || editor.port.String() != "1007" {
				t.Fatalf("form = %v %q %q %q", editor.connectionType(), editor.user.String(),
					editor.address.String(), editor.port.String())
			}
		})
	}
}
