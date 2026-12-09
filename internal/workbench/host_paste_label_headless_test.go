//go:build darwin || windows || linux

package workbench

import (
	"strings"
	"testing"

	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/headless"
)

// pasteClipboard delivers the clipboard to the focused field the way the
// keyboard does.
func pasteClipboard(t *testing.T, view *headless.Session, value string) {
	t.Helper()
	view.Driver().SetClipboard(value)
	handled, err := view.Driver().ShortcutChord(gfx.ModifierControl, 'v')
	if err != nil || !handled {
		t.Fatalf("paste %q handled=%t, err=%v", value, handled, err)
	}
	if err := view.Rest(); err != nil {
		t.Fatal(err)
	}
}

// A pasted endpoint fills the new host form from the name field, and the name
// becomes the endpoint's derived name.
func TestSmartHostPasteNameFieldFillsTheForm(t *testing.T) {
	for _, tc := range []struct {
		name    string
		paste   string
		kind    hostConnectionType
		address string
		user    string
		port    string
		label   string
	}{
		{"scheme", "ssh://user@host:2222", connectionSSH, "host", "user", "2222", "user@host"},
		{"user", "user@192.168.1.10", connectionSSH, "192.168.1.10", "user", "22", "user@192.168.1.10"},
		{"rdp", "rdp://host:3389", connectionRDP, "host", "", "3389", "host"},
		{"hostport", "host:2222", connectionSSH, "host", "", "2222", "host"},
		{"ipv4", "192.168.1.10", connectionSSH, "192.168.1.10", "", "22", "192.168.1.10"},
		{"ipv6", "[::1]", connectionSSH, "::1", "", "22", "::1"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			state := newTestState(t, testOptions(t))
			state.openHostDialog()
			editor := &state.editor
			view := hostFormEditMenuView(t, state)
			hostFilterContextClick(t, view, hitDialogLabel, false)
			pasteClipboard(t, view, tc.paste)
			if editor.connectionType() != tc.kind || editor.address.String() != tc.address ||
				editor.user.String() != tc.user || editor.port.String() != tc.port || editor.label.String() != tc.label {
				t.Fatalf("form = %v %q %q %q %q, want %v %q %q %q %q", editor.connectionType(),
					editor.address.String(), editor.user.String(), editor.port.String(), editor.label.String(),
					tc.kind, tc.address, tc.user, tc.port, tc.label)
			}
			if focused := view.Snapshot().Focused; focused != hitDialogLabel {
				t.Fatalf("focus after paste = %s, want the name field", view.Snapshot().Tree.Text(focused))
			}
		})
	}
}

// A plain name pasted into the name field stays a name: it changes no other
// field, whatever it is spelled in.
func TestSmartHostPasteNameFieldKeepsPlainNames(t *testing.T) {
	for _, name := range []string{
		"生产服务器", "myserver", "prod-web-01", "example.com", "My connection",
		"生产:主库", "prod:web", "host:bad", "host:0", "host:65536", "server:",
	} {
		t.Run(name, func(t *testing.T) {
			state := newTestState(t, testOptions(t))
			state.openHostDialog()
			editor := &state.editor
			view := hostFormEditMenuView(t, state)
			hostFilterContextClick(t, view, hitDialogLabel, false)
			pasteClipboard(t, view, name)
			if editor.label.String() != name {
				t.Fatalf("label = %q, want the pasted name %q", editor.label.String(), name)
			}
			if editor.address.String() != "" || editor.user.String() != "" ||
				editor.port.String() != "22" || editor.connectionType() != connectionSSH {
				t.Fatalf("plain name changed the form: %v %q %q %q", editor.connectionType(),
					editor.address.String(), editor.user.String(), editor.port.String())
			}
		})
	}
}

// A name the user typed is theirs: a pasted endpoint fills the rest of the
// form but leaves the name alone.
func TestSmartHostPasteNameFieldKeepsCustomName(t *testing.T) {
	state := newTestState(t, testOptions(t))
	state.openHostDialog()
	editor := &state.editor
	editor.label.Insert("我的服务器")
	view := hostFormEditMenuView(t, state)
	hostFilterContextClick(t, view, hitDialogLabel, false)
	pasteClipboard(t, view, "ssh://user@host:2222")
	if editor.label.String() != "我的服务器" {
		t.Fatalf("label = %q, want the typed name", editor.label.String())
	}
	if editor.address.String() != "host" || editor.user.String() != "user" || editor.port.String() != "2222" {
		t.Fatalf("form = %q %q %q, want host user 2222", editor.address.String(), editor.user.String(), editor.port.String())
	}
}

// A bare address pasted over part of the name is a fragment edit, not a new
// endpoint: the form stays as it was.
func TestSmartHostPasteNameFieldPartialSelectionKeepsText(t *testing.T) {
	state := newTestState(t, testOptions(t))
	state.openHostDialog()
	editor := &state.editor
	editor.label.Insert("prod-web-01")
	view := hostFormEditMenuView(t, state)
	hostFilterContextClick(t, view, hitDialogLabel, false)
	if err := view.Driver().SelectText(5, 8); err != nil {
		t.Fatal(err)
	}
	pasteClipboard(t, view, "192.168.1.10")
	if editor.label.String() != "prod-192.168.1.10-01" {
		t.Fatalf("label = %q, want the pasted text in place of the selection", editor.label.String())
	}
	if editor.address.String() != "" || editor.user.String() != "" ||
		editor.port.String() != "22" || editor.connectionType() != connectionSSH {
		t.Fatalf("fragment paste changed the form: %v %q %q %q", editor.connectionType(),
			editor.address.String(), editor.user.String(), editor.port.String())
	}
}

// The address field keeps its own rules: a bare host pasted there still fills
// the form, and the name field's rule does not narrow it.
func TestSmartHostPasteAddressFieldUnchanged(t *testing.T) {
	state := newTestState(t, testOptions(t))
	state.openHostDialog()
	editor := &state.editor
	view := hostFormEditMenuView(t, state)
	hostFilterContextClick(t, view, hitDialogAddress, false)
	pasteClipboard(t, view, "example.com")
	if editor.address.String() != "example.com" || editor.label.String() != "example.com" ||
		editor.port.String() != "22" {
		t.Fatalf("form = %q %q %q, want example.com example.com 22",
			editor.address.String(), editor.label.String(), editor.port.String())
	}
}

// Only the new host dialog's add mode fills the form: editing or copying a
// saved host leaves a pasted endpoint as plain text.
func TestSmartHostPasteNameFieldOutsideAddModeStaysPlain(t *testing.T) {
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
			address, user, port, kind := editor.address.String(), editor.user.String(), editor.port.String(), editor.connectionType()
			view := hostFormEditMenuView(t, state)
			hostFilterContextClick(t, view, hitDialogLabel, false)
			pasteClipboard(t, view, "ssh://user@host:2222")
			if !strings.Contains(editor.label.String(), "ssh://user@host:2222") {
				t.Fatalf("label = %q, want the pasted text", editor.label.String())
			}
			if editor.address.String() != address || editor.user.String() != user ||
				editor.port.String() != port || editor.connectionType() != kind {
				t.Fatalf("paste outside add mode changed the form: %v %q %q %q", editor.connectionType(),
					editor.address.String(), editor.user.String(), editor.port.String())
			}
		})
	}
}
