//go:build darwin || windows || linux

package workbench

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/vivaui/viva/app"
	"pshell/internal/i18n"
)

func TestHostKeyPathPasteAndPin(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	key := filepath.Join(home, ".ssh", "18", ".ssh", "id_rsa")
	if err := os.MkdirAll(filepath.Dir(key), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(key, identityPEM(t, ""), 0600); err != nil {
		t.Fatal(err)
	}

	options := freshOptions(t)
	options.OpenFiles = func(app.OpenFileOptions) ([]string, error) {
		t.Fatal("path entry opened the file picker")
		return nil, nil
	}
	state := newTestState(t, options)
	state.setLanguage(i18n.Chinese)
	state.openHostDialog()
	state.editor.auth = authPrivateKey
	state.editor.address.Insert("example.test")
	state.editor.user.Insert("ops")
	state.editor.label.Insert("Test host")
	view := hostFormEditMenuView(t, state)
	hostFilterContextClick(t, view, hitDialogIdentity, false)
	hostFilterContextShot(t, view, "key-menu")
	hostFilterContextClick(t, view, hitDialogIdentityPath, false)
	if state.modal != modalForm {
		t.Fatal("missing path dialog")
	}
	view.Driver().SetClipboard("~/.ssh/18/.ssh/id_rsa")
	hostFilterContextClick(t, view, hitFormFieldList.At(0), true)
	if err := view.Driver().ChooseTextMenu(app.TextMenuPaste); err != nil {
		t.Fatal(err)
	}
	hostFilterContextShot(t, view, "key-path")
	if state.form.value(0) != "~/.ssh/18/.ssh/id_rsa" || len(state.identities) != 0 {
		t.Fatal("pasting should only edit the path before confirmation")
	}
	hostFilterContextClick(t, view, hitFormSubmit, false)
	if state.modal != modalNewHost || len(state.identities) != 1 || !state.identities[0].Stored || state.editor.identity == "" || state.editor.identity != state.identities[0].Fingerprint {
		t.Fatalf("key not imported and pinned: modal %d, error %q", state.modal, state.form.dialogError)
	}
	hostFilterContextShot(t, view, "key-selected")
	hostFilterContextClick(t, view, hitDialogIdentity, false)
	hostFilterContextClick(t, view, hitDialogIdentityPath, false)
	if err := view.Keys("Escape"); err != nil {
		t.Fatal(err)
	}
	if err := view.Rest(); err != nil {
		t.Fatal(err)
	}
	if state.modal != modalNewHost || state.editor.identity != state.identities[0].Fingerprint {
		t.Fatal("Escape should return to the host without changing the selected key")
	}
	hostFilterContextClick(t, view, hitDialogSubmit, false)
	if len(state.hosts) != 1 || state.hosts[0].Identity != state.identities[0].Fingerprint || state.hosts[0].Address != "example.test" || state.hosts[0].User != "ops" {
		t.Fatalf("host did not retain the chosen key or draft fields: %s", state.dialogError)
	}
	if err := os.Remove(key); err != nil {
		t.Fatal(err)
	}
	restored := newTestState(t, options)
	if len(restored.hosts) != 1 || len(restored.identities) != 1 || restored.hosts[0].Identity != restored.identities[0].Fingerprint || restored.identities[0].Error != "" {
		t.Fatal("host lost its imported key after restart")
	}
}

func TestHostKeyPathRetryReuseAndCancel(t *testing.T) {
	s := newTestState(t, testOptions(t))
	s.openEditHostID(s.hosts[0].ID)
	s.editor.auth = authPrivateKey
	address := s.editor.address.String()
	one := writeWorkbenchIdentity(t, "key with space", "secret")
	two := writeWorkbenchIdentity(t, "id_second", "other")
	s.importKeyFiles([]string{one, two})
	open := func() {
		s.Click(hitDialogIdentity)
		s.Click(hitDialogIdentityPath)
	}
	open()
	invalid := filepath.Join(t.TempDir(), "bad")
	if err := os.WriteFile(invalid, []byte("not a key"), 0600); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{"", "id_rsa", "~/a\n~/b", filepath.Dir(one), invalid, one + ".missing"} {
		s.form.set(0, path)
		s.Click(hitFormSubmit)
		if s.modal != modalForm || s.form.dialogError == "" || s.form.value(0) != path || s.editor.identity != "" || len(s.identities) != 2 {
			t.Fatal("invalid input changed the key or closed the editor")
		}
	}
	s.form.set(0, `"`+one+`"`)
	s.Click(hitFormSubmit)
	if s.modal != modalNewHost || len(s.identities) != 2 || s.editor.identity != s.identities[0].Fingerprint || !s.hostAsksKeyPassphrase() {
		t.Fatal("duplicate import must select the existing encrypted key")
	}
	s.editor.passphrase.Insert("secret")
	open()
	s.form.set(0, two)
	s.Click(hitFormCancel)
	if s.modal != modalNewHost || s.editor.identity != s.identities[0].Fingerprint || s.editor.passphrase.String() != "secret" || s.editor.address.String() != address || s.hostDialogMode != hostDialogEdit {
		t.Fatal("cancel lost the current host draft")
	}
	open()
	s.form.set(0, two)
	s.Click(hitFormSubmit)
	if s.editor.identity != s.identities[1].Fingerprint || s.editor.passphrase.String() != "" {
		t.Fatal("selecting another key carried the previous passphrase")
	}
}
