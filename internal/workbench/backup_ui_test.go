// Modified for pshell in 2026 under the Apache License, Version 2.0.

package workbench

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/keymap"
	"pshell/internal/backup"
	"pshell/internal/configstore"
)

const testBackupPassword = "correct horse battery"

func backupTestState(t *testing.T) (*State, Options, string) {
	t.Helper()
	_, options := newWorld(t)
	saved := filepath.Join(t.TempDir(), "out.pshellbak")
	options.SaveFile = func(app.SaveFileOptions) (string, error) { return saved, nil }
	options.OpenFiles = func(app.OpenFileOptions) ([]string, error) { return []string{saved}, nil }
	state := newTestState(t, options)
	state.activeSection, state.settingsCategory = sectionSettings, settingsBackup
	return state, options, saved
}

func fillForm(state *State, values ...string) {
	for index, value := range values {
		typeInto(state, hitFormFieldList.At(index), value)
	}
}

func exportBackup(t *testing.T, state *State) {
	t.Helper()
	state.Click(hitBackupExport)
	if state.modal != modalForm {
		t.Fatal("the export form did not open")
	}
	fillForm(state, testBackupPassword, testBackupPassword)
	state.Click(hitFormSubmit)
	if state.modal != modalNone {
		t.Fatalf("export refused: %q", state.form.dialogError)
	}
}

func restoreTestBackup(t *testing.T, target, source *State) {
	t.Helper()
	document, err := source.backupDocument()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := target.applyBackup(document); err != nil {
		t.Fatal(err)
	}
}

func TestLegacyCloudBackupSettingsHaveNoSyncEntryPoints(t *testing.T) {
	var requests atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		requests.Add(1)
		w.WriteHeader(http.StatusNotFound)
	}))
	defer server.Close()

	options := freshOptions(t)
	options.StatePath = filepath.Join(filepath.Dir(options.KnownHostsPath), "config.db")
	config, err := configstore.Open(options.StatePath, configFormat)
	if err != nil {
		t.Fatal(err)
	}
	local, err := json.Marshal(map[string]any{
		"sync":          map[string]any{"url": server.URL, "user": "fixture"},
		"sync_excluded": []string{"notes"},
	})
	if err != nil {
		t.Fatal(err)
	}
	_, commitErr := config.Commit(configstore.Change{Local: map[string][]byte{localKey: local}})
	closeErr := config.Close()
	if commitErr != nil || closeErr != nil {
		t.Fatalf("save legacy fixture: %v, %v", commitErr, closeErr)
	}

	state := newTestState(t, options)
	state.Wake()
	for _, control := range []string{"sync-configure", "sync-configure-s3", "sync-configure-gist", "sync-configure-gitee", "sync-now", "sync-restore", "sync-auto"} {
		if state.clickBackupSettings(tree.ID(backupUiHits, control)) {
			t.Errorf("legacy cloud control %q is still active", control)
		}
	}
	state.terminalScrollback = 999
	state.save()
	state.Wake()
	snapshot, err := json.Marshal(state.snapshot())
	if err != nil {
		t.Fatal(err)
	}
	if state.terminalScrollback != 999 || strings.Contains(string(snapshot), server.URL) || requests.Load() != 0 {
		t.Fatalf("legacy cloud settings affected local storage or attempted a network request")
	}
}

func TestABackupFileCarriesHostsSettingsKeysAndPasswordsToAnotherComputer(t *testing.T) {
	source, sourceOptions, file := backupTestState(t)
	if err := source.secrets.vault.Set("aikey:deploy@prod.example.com:22", "hunter2"); err != nil {
		t.Fatal(err)
	}
	const keyLine = "prod.example.com ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIPlaceholderKeyForTheTest"
	if err := os.WriteFile(sourceOptions.KnownHostsPath, []byte(keyLine+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	source.terminalScrollback = 10000
	source.save()
	exportBackup(t, source)
	sealed, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(sealed), "prod.example.com") || strings.Contains(string(sealed), "hunter2") {
		t.Fatal("the backup is readable without its password")
	}

	_, targetOptions := newWorld(t)
	targetOptions.OpenFiles = func(app.OpenFileOptions) ([]string, error) { return []string{file}, nil }
	if err := saveState(targetOptions.StatePath, savedState{Hosts: []savedHost{{Label: "Old", Address: "old.example.com", User: "me", Port: 22}}}); err != nil {
		t.Fatal(err)
	}
	target := newTestState(t, targetOptions)
	target.activeSection, target.settingsCategory = sectionSettings, settingsBackup
	if len(target.hosts) != 1 {
		t.Fatalf("the target starts with %d hosts", len(target.hosts))
	}
	if err := os.WriteFile(targetOptions.KnownHostsPath, []byte("other.example.com ssh-ed25519 AAAAOther\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	target.Click(hitBackupRestore)
	if target.modal != modalForm {
		t.Fatal("the restore form did not open")
	}
	fillForm(target, "not the password")
	target.Click(hitFormSubmit)
	if target.modal != modalForm || target.form.dialogError != target.messages.Tools.BackupErrWrong || len(target.hosts) != 1 {
		t.Fatalf("a wrong password: modal %d, error %q, hosts %d", target.modal, target.form.dialogError, len(target.hosts))
	}
	target.form.set(0, "")
	fillForm(target, testBackupPassword)
	target.Click(hitFormSubmit)
	if target.modal != modalNone {
		t.Fatalf("restore refused: %q", target.form.dialogError)
	}
	if len(target.hosts) != len(sampleHosts) || target.hosts[0].Label != "Production" || target.terminalScrollback != 10000 {
		t.Fatalf("restored %d hosts, first %q, scrollback %d", len(target.hosts), target.hosts[0].Label, target.terminalScrollback)
	}
	if value, found, err := target.secrets.vault.Get("aikey:deploy@prod.example.com:22"); err != nil || !found || value != "hunter2" {
		t.Fatalf("saved password: %q %v %v", value, found, err)
	}
	known, _ := os.ReadFile(targetOptions.KnownHostsPath)
	if !strings.Contains(string(known), keyLine) || !strings.Contains(string(known), "other.example.com") {
		t.Fatalf("known_hosts after the merge:\n%s", known)
	}
	before, err := os.ReadFile(targetOptions.StatePath + beforeRestoreSuffix)
	if err != nil || !strings.Contains(string(before), "old.example.com") {
		t.Fatalf("the safety copy: %v\n%s", err, before)
	}
	reloaded, _, err := loadState(targetOptions.StatePath)
	if err != nil || len(reloaded.Hosts) != len(sampleHosts) {
		t.Fatalf("the restored state was not saved: %d hosts, %v", len(reloaded.Hosts), err)
	}
	if !strings.Contains(target.status, strconv.Itoa(len(sampleHosts))) {
		t.Fatalf("status %q", target.status)
	}
}

func TestBackupRestoresCustomPasteShortcutOnANewDevice(t *testing.T) {
	source, _, file := backupTestState(t)
	want := keymap.Chord{Modifiers: gfx.ModifierAlt | gfx.ModifierShift, Char: 'v'}
	source.shortcuts.unbind(shortcutPaste)
	if _, ok := source.shortcuts.bind(shortcutPaste, want); !ok {
		t.Fatal("cannot configure a custom paste shortcut")
	}
	source.save()
	exportBackup(t, source)

	_, options := newWorld(t)
	options.OpenFiles = func(app.OpenFileOptions) ([]string, error) { return []string{file}, nil }
	target := newTestState(t, options)
	target.activeSection, target.settingsCategory = sectionSettings, settingsBackup
	target.Click(hitBackupRestore)
	fillForm(target, testBackupPassword)
	target.Click(hitFormSubmit)
	if target.modal != modalNone {
		t.Fatalf("restore refused: %q", target.form.dialogError)
	}
	if got := target.shortcuts.chords.Chord(shortcutPaste); got != want {
		t.Fatalf("restored paste shortcut = %+v, want %+v", got, want)
	}
	reopened := newTestState(t, options)
	if got := reopened.shortcuts.chords.Chord(shortcutPaste); got != want {
		t.Fatalf("paste shortcut after restart = %+v, want %+v", got, want)
	}
}

func TestOldBackupLeavesDeviceShortcutsUntouched(t *testing.T) {
	source, _, _ := backupTestState(t)
	document, err := source.backupDocument()
	if err != nil {
		t.Fatal(err)
	}
	document.ShortcutPreferences = nil
	target, _, _ := backupTestState(t)
	want := keymap.Chord{Modifiers: gfx.ModifierAlt | gfx.ModifierShift, Char: 'v'}
	target.shortcuts.unbind(shortcutPaste)
	if _, ok := target.shortcuts.bind(shortcutPaste, want); !ok {
		t.Fatal("cannot configure a custom paste shortcut")
	}
	target.save()
	if _, err := target.applyBackup(document); err != nil {
		t.Fatal(err)
	}
	if got := target.shortcuts.chords.Chord(shortcutPaste); got != want {
		t.Fatalf("old backup changed this device's paste shortcut: %+v", got)
	}
}

func TestABackupDoesNotCarryTheLoginsToTheBackupItself(t *testing.T) {
	state, _, _ := backupTestState(t)
	for _, name := range []string{legacyWebDAVSecret, legacyBackupSecret, "aikey:a@b:22", forwardProxySecretName("fwd_1234")} {
		if err := state.secrets.vault.Set(name, "value-"+name); err != nil {
			t.Fatal(err)
		}
	}
	document, err := state.backupDocument()
	if err != nil {
		t.Fatal(err)
	}
	if len(document.Secrets) != 1 || document.Secrets[0].Name != "aikey:a@b:22" || document.Secrets[0].Value == "" || document.Secrets[0].Stamp == "" {
		t.Fatalf("secrets in the backup: %v", document.Secrets)
	}
}

func TestExportNeedsAMatchingLongPassword(t *testing.T) {
	state, _, file := backupTestState(t)
	state.Click(hitBackupExport)
	fillForm(state, "short", "short")
	state.Click(hitFormSubmit)
	if state.form.dialogError != state.messages.Tools.BackupErrPasswordShort {
		t.Fatalf("a short password: %q", state.form.dialogError)
	}
	state.form.set(0, "")
	state.form.set(1, "")
	fillForm(state, testBackupPassword, testBackupPassword+"x")
	state.Click(hitFormSubmit)
	if state.form.dialogError != state.messages.Tools.BackupErrPasswordMismatch {
		t.Fatalf("mismatched passwords: %q", state.form.dialogError)
	}
	if _, err := os.Stat(file); err == nil {
		t.Fatal("a refused export wrote a file")
	}
}

func TestRestoreIsRefusedWhileSessionsAreOpen(t *testing.T) {
	state, _, file := backupTestState(t)
	exportBackup(t, state)
	state.activeSection = sectionHosts
	openHost(state)
	state.activeSection = sectionSettings
	if len(state.sessions) == 0 {
		t.Fatal("no session opened")
	}
	state.Click(hitBackupRestore)
	if state.modal == modalForm || state.status != state.messages.Tools.BackupErrSessions {
		t.Fatalf("modal %d, status %q", state.modal, state.status)
	}
	if _, err := os.Stat(file); err != nil {
		t.Fatal(err)
	}
}

func TestAFileRestoreThatCannotWriteTheSavedPasswordsDoesNotClaimSuccess(t *testing.T) {
	source, _, file := backupTestState(t)
	if err := source.secrets.vault.Set("aikey:deploy@prod.example.com:22", "hunter2"); err != nil {
		t.Fatal(err)
	}
	exportBackup(t, source)

	target, _, _ := backupTestState(t)
	target.options.OpenFiles = func(app.OpenFileOptions) ([]string, error) { return []string{file}, nil }
	if err := target.secrets.vault.Set("aikey:other@example.com:22", "x"); err != nil {
		t.Fatal(err)
	}
	vaultFile := filepath.Join(filepath.Dir(target.options.StatePath), "vault.json")
	if err := os.Remove(vaultFile); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(vaultFile, 0o700); err != nil {
		t.Fatal(err)
	}
	target.Click(hitBackupRestore)
	fillForm(target, testBackupPassword)
	target.Click(hitFormSubmit)
	if target.status == fmt.Sprintf(target.messages.Tools.BackupRestoredFmt, len(sampleHosts)) || !strings.HasPrefix(target.status, strings.SplitN(target.messages.Tools.BackupSecretsFailedFmt, "%", 2)[0]) {
		t.Fatalf("status %q", target.status)
	}
}

func TestTheBackupPageAndTheFormPaintTheirControls(t *testing.T) {
	state, _, _ := backupTestState(t)
	var canvas gfx.Canvas
	size := gfx.Size{Width: 1280, Height: 800}
	state.Paint(&canvas, size)
	for _, id := range []gfx.ID{hitBackupExport, hitBackupRestore} {
		if hit, ok := hitByID(&canvas, id); !ok || hit.Disabled {
			t.Fatalf("control %d: found %v", id, ok)
		}
	}
	state.Click(hitBackupExport)
	canvas = gfx.Canvas{}
	state.Paint(&canvas, size)
	for _, id := range []gfx.ID{hitFormFieldList.At(0), hitFormFieldList.At(1), hitFormSubmit, hitFormCancel} {
		if _, ok := hitByID(&canvas, id); !ok {
			t.Fatalf("form control %d is not painted", id)
		}
	}
	if canvas.InitialFocus() != hitFormFieldList.At(0) {
		t.Fatalf("initial focus %d", canvas.InitialFocus())
	}
	state.form.dialogError = "a problem"
	canvas = gfx.Canvas{}
	state.Paint(&canvas, size)
}

func TestABackupDoesNotCarryTheLocalProxyCredential(t *testing.T) {
	state, _, _ := backupTestState(t)
	addSOCKS5ForwardRule(t, state, "Proxy", freePort(t))
	if len(state.forwards) != 1 || state.forwards[0].AuthSecret == "" {
		t.Fatalf("forwards = %+v", state.forwards)
	}
	secretName := forwardProxySecretName(state.forwards[0].AuthSecret)
	if _, found, err := state.secrets.vault.Get(secretName); err != nil || !found {
		t.Fatalf("secret in the vault: found=%t err=%v", found, err)
	}
	document, err := state.backupDocument()
	if err != nil {
		t.Fatal(err)
	}
	for _, secret := range document.Secrets {
		if secret.Name == secretName {
			t.Fatalf("the proxy credential is in the backup document: %v", secret.Name)
		}
	}
	// The exported file is what leaves this computer: open the sealed backup and
	// look for the credential there too.
	sealed, err := backup.Seal(document, testBackupPassword)
	if err != nil {
		t.Fatal(err)
	}
	opened, err := backup.Open(sealed, testBackupPassword)
	if err != nil {
		t.Fatal(err)
	}
	for _, secret := range opened.Secrets {
		if secret.Name == secretName {
			t.Fatalf("the proxy credential is in the sealed backup: %v", secret.Name)
		}
	}
}
