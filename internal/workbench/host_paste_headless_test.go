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
