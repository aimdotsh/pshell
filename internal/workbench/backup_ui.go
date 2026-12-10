// Modified for pshell in 2026 under the Apache License, Version 2.0.

package workbench

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"strings"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/components"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/keymap"

	"pshell/internal/backup"
	"pshell/internal/configstore"
	"pshell/internal/vault"
)

// Local backups seal the configuration, trusted host keys and saved passwords
// in a file under a password the user chooses.

// backupUiHits is the place of the controls this file paints.
var backupUiHits = tree.Feature("backup-ui")

var (
	hitBackupExport  = tree.ID(backupUiHits, "backup-export")
	hitBackupRestore = tree.ID(backupUiHits, "backup-restore")
)

const (
	beforeRestoreSuffix = ".before-restore"
	legacyWebDAVSecret  = "webdav:password"
	legacyBackupSecret  = "backup:password"
)

// excludedFromBackup says whether a saved secret stays out of backups:
// credentials used by older versions to connect to backup services, and the
// client credential of a local proxy, which is private to this computer.
func excludedFromBackup(name string) bool {
	switch name {
	case legacyWebDAVSecret, "s3:secret", "gist:token", "gitee:token", legacyBackupSecret:
		return true
	}
	return isForwardProxySecret(name)
}

// backupDocument gathers what a file backup holds: shared records, device-local
// shortcuts, trusted keys and saved passwords. A locked vault is
// reported as vault.ErrNeedsConversion, since the passwords cannot be read.
func (state *State) backupDocument() (backup.Document, error) {
	if state.appAccessBlocked() {
		return backup.Document{}, errAppLocked
	}
	if !state.flushNoteDraft() {
		return backup.Document{}, errors.New(state.noteText("Finish composing or resolve the note save error before backing up.", "请完成输入法输入或处理笔记保存错误后再备份。"))
	}
	state.save()
	if state.hasUnsavedNotes() {
		return backup.Document{}, errors.New(state.notes.error)
	}
	if state.config == nil {
		return backup.Document{}, errors.New(state.messages.Tools.BackupErrNoStore)
	}
	records, err := state.config.Records()
	if err != nil {
		return backup.Document{}, err
	}
	snapshot := state.snapshot()
	toolbarIndex := -1
	for index, record := range records {
		if record.Kind == kindSetting && record.ID == "toolbars" {
			toolbarIndex = index
			break
		}
	}
	if toolbarIndex < 0 || records[toolbarIndex].Deleted {
		data, err := json.Marshal(snapshot.Toolbars)
		if err != nil {
			return backup.Document{}, err
		}
		payload, err := json.Marshal(recordPayload{Data: data})
		if err != nil {
			return backup.Document{}, err
		}
		stamp, err := state.config.NextStamp()
		if err != nil {
			return backup.Document{}, err
		}
		record := configstore.Record{Kind: kindSetting, ID: "toolbars", Stamp: stamp, Payload: payload}
		if toolbarIndex < 0 {
			records = append(records, record)
		} else {
			records[toolbarIndex] = record
		}
	}
	document := backup.Document{Created: state.options.WallNow().UTC(), Device: state.config.Device(), Format: configFormat, Writer: configWriter(), Records: records}
	document.ShortcutPreferences = &backup.ShortcutPreferences{DefaultsGeneration: snapshot.ShortcutDefaultsGeneration, Shortcuts: make([]backup.Shortcut, 0, len(snapshot.Shortcuts))}
	for _, entry := range snapshot.Shortcuts {
		document.ShortcutPreferences.Shortcuts = append(document.ShortcutPreferences.Shortcuts, backup.Shortcut{Action: entry.Action, Key: entry.Key, Modifiers: entry.Modifiers})
	}
	if data, err := os.ReadFile(state.options.KnownHostsPath); err == nil {
		document.KnownHosts = string(data)
	}
	if opened := state.secrets.vault; opened != nil {
		secrets, err := opened.Export()
		if err != nil {
			return backup.Document{}, err
		}
		for _, secret := range secrets {
			if !excludedFromBackup(secret.Name) {
				document.Secrets = append(document.Secrets, secret)
			}
		}
	}
	return document, nil
}

// backupErrorText says why a backup could not be made or opened.
func (state *State) backupErrorText(err error) string {
	m := state.messages.Tools
	switch {
	case errors.Is(err, backup.ErrWeakPassword):
		return m.BackupErrPasswordShort
	case errors.Is(err, backup.ErrWrongPassword):
		return m.BackupErrWrong
	case errors.Is(err, backup.ErrNotBackup):
		return m.BackupErrNotBackup
	case errors.Is(err, backup.ErrTooNew):
		return m.BackupErrTooNew
	case errors.Is(err, vault.ErrNeedsConversion):
		return m.BackupErrVault
	case errors.Is(err, vault.ErrTooLarge):
		return state.messages.VaultTooLarge

	}
	return err.Error()
}

// partialRestoreError says a restore replaced the hosts and settings but not
// everything: a trusted key or a saved password could not be written. Message is
// what to show; the restore is not to be reported as a success.
type partialRestoreError struct{ message string }

func (err *partialRestoreError) Error() string { return err.message }

// applyBackup replaces the shared configuration, host keys and saved passwords
// with a backup's, keeping what was there in a safety copy. It returns an error
// before changing anything when the restore cannot go through, and a
// *partialRestoreError, with the hosts restored, when part of it could not.
func (state *State) applyBackup(document backup.Document) (hosts int, err error) {
	if state.appAccessBlocked() {
		return 0, errAppLocked
	}
	m := state.messages.Tools
	if len(state.sessions) > 0 {
		return 0, errors.New(m.BackupErrSessions)
	}
	if state.config == nil {
		return 0, errors.New(m.BackupErrNoStore)
	}
	if document.Format > configFormat {
		return 0, backup.ErrTooNew
	}
	opened := state.secrets.vault
	if len(document.Secrets) > 0 && opened != nil && opened.NeedsConversion() {
		return 0, vault.ErrNeedsConversion
	}

	if _, refused := holdableRecords(document.Records); refused > 0 {
		return 0, backup.ErrNotBackup
	}
	var entries []configstore.Entry
	seen := map[configstore.Key]bool{}
	hasCLICollection := false
	for _, record := range document.Records {
		hasCLICollection = hasCLICollection || record.Kind == kindAICLIProvider
		key := configstore.Key{Kind: record.Kind, ID: record.ID}
		if seen[key] {
			return 0, backup.ErrNotBackup
		}
		seen[key] = true
		if !record.Deleted {
			entry := configstore.Entry{Kind: record.Kind, ID: record.ID, Payload: record.Payload}
			entries = append(entries, entry)
		}
	}
	_, _, err = joinState(entries, state.configBase.local)
	if err != nil {
		return 0, backup.ErrNotBackup
	}
	data, err := state.config.Snapshot()
	if err != nil {
		return 0, err
	}
	if err := keepBeforeRestore(state.options.StatePath, data); err != nil {
		return 0, err
	}
	current, _, err := state.config.Load()
	if err != nil {
		return 0, err
	}
	live := map[configstore.Key]bool{}
	for _, entry := range entries {
		live[configstore.Key{Kind: entry.Kind, ID: entry.ID}] = true
	}
	change := configstore.Change{Writer: configWriter(), Put: entries}
	for _, entry := range current {
		key := configstore.Key{Kind: entry.Kind, ID: entry.ID}
		if key.Kind == kindAICLIProvider && !hasCLICollection {
			continue // legacy backups predate the independent CLI collection
		}
		if key.Kind == kindSetting && key.ID == "toolbars" && !seen[key] {
			// Earlier backups never carried these device-local preferences.
			// Absence keeps the destination's layout; an explicit toolbar
			// record, including a reset, is still applied.
			continue
		}
		if !live[key] {
			change.Delete = append(change.Delete, key)
		}
	}
	if _, err := state.config.Commit(change); err != nil {
		return 0, err
	}
	if err := state.reloadShared(); err != nil {
		return 0, &partialRestoreError{fmt.Sprintf(m.BackupFailedFmt, err)}
	}
	if preferences := document.ShortcutPreferences; preferences != nil {
		saved := make([]savedShortcut, 0, len(preferences.Shortcuts))
		for _, entry := range preferences.Shortcuts {
			saved = append(saved, savedShortcut{Action: entry.Action, Key: entry.Key, Modifiers: entry.Modifiers})
		}
		state.shortcuts = restoreShortcuts(saved, state.snippets.list...)
		if preferences.DefaultsGeneration < shortcutDefaultsGeneration && len(saved) > 0 {
			state.shortcuts.migrateChangedDefaults(func(chord keymap.Chord) bool { return state.snippetNamed(chord) != "" })
		}
		if err := state.saveWithResultMode(false); err != nil {
			return len(state.hosts), &partialRestoreError{fmt.Sprintf(m.BackupFailedFmt, err)}
		}
	}
	state.reloadOtherWindows()

	var incomplete error
	if err := state.mergeKnownHosts(document.KnownHosts); err != nil {
		incomplete = &partialRestoreError{fmt.Sprintf(m.BackupFailedFmt, err)}
	}
	if opened != nil {
		for _, secret := range document.Secrets {
			if secret.Deleted || excludedFromBackup(secret.Name) {
				continue
			}
			if err := opened.Set(secret.Name, secret.Value); err != nil {
				return len(state.hosts), &partialRestoreError{fmt.Sprintf(state.messages.Tools.BackupSecretsFailedFmt, state.vaultErrorText(err))}
			}
		}
		// Older backups stored host secrets under login names.
		state.migrateSecretsToHosts(true)
	}
	return len(state.hosts), incomplete
}

// keepBeforeRestore writes the state file as it was to <state>.before-restore.
// A copy already there is the state before an earlier restore, which a second
// restore must not destroy (the second copy is the first restore's result), so
// it is moved aside under the time it was written.
func keepBeforeRestore(statePath string, data []byte) error {
	target := statePath + beforeRestoreSuffix
	if info, err := os.Stat(target); err == nil {
		aside := target + "." + info.ModTime().UTC().Format("20060102T150405.000000")
		if err := os.Rename(target, aside); err != nil {
			return err
		}
	}
	return writeFileAtomic(target, data)
}

// mergeKnownHosts adds the backup's trusted keys that this computer lacks;
// what it already trusts stays.
func (state *State) mergeKnownHosts(incoming string) error {
	if strings.TrimSpace(incoming) == "" {
		return nil
	}
	current, err := os.ReadFile(state.options.KnownHostsPath)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	have := map[string]bool{}
	for _, line := range strings.Split(string(current), "\n") {
		have[strings.TrimSpace(line)] = true
	}
	merged := strings.TrimRight(string(current), "\n")
	added := false
	for _, line := range strings.Split(incoming, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || have[line] {
			continue
		}
		if merged != "" {
			merged += "\n"
		}
		merged += line
		have[line], added = true, true
	}
	if added {
		return writeFileAtomic(state.options.KnownHostsPath, []byte(merged+"\n"))
	}
	return nil
}

// --- file backup ---------------------------------------------------------

func (state *State) openExportBackup() {
	m := state.messages.Tools
	state.openForm(formDialog{
		title: m.BackupExportTitle, description: m.BackupExportDialogDescription, submit: m.BackupExportSave,
		run: (*State).runExportBackup,
	},
		formField{label: m.BackupPassword, placeholder: m.BackupPasswordPlaceholder, secure: true},
		formField{label: m.BackupPasswordConfirm, secure: true},
	)
}

func (state *State) runExportBackup(form *formDialog) string {
	m := state.messages.Tools
	password := form.value(0)
	switch {
	case backup.ValidateNewPassword(password) != nil:
		return m.BackupErrPasswordShort
	case password != form.value(1):
		return m.BackupErrPasswordMismatch
	}
	document, err := state.backupDocument()
	if err != nil {
		return state.backupErrorText(err)
	}
	sealed, err := backup.Seal(document, password)
	if err != nil {
		return state.backupErrorText(err)
	}
	path, err := state.options.SaveFile(app.SaveFileOptions{
		Title:            m.BackupSaveTitle,
		SuggestedName:    "pshell-" + state.options.WallNow().Format("20060102") + ".pshellbak",
		DefaultExtension: "pshellbak",
		Filters:          []app.FileFilter{{Name: "pshell backup", Pattern: "*.pshellbak"}},
	})
	if errors.Is(err, app.ErrCanceled) || err == nil && path == "" {
		return ""
	}
	if err == nil {
		err = writePrivateAtomic(path, sealed)
	}
	if err != nil {
		return fmt.Sprintf(m.BackupFailedFmt, err)
	}
	state.status = fmt.Sprintf(m.BackupSavedFmt, path)
	return ""
}

func (state *State) openRestoreBackup() {
	m := state.messages.Tools
	if len(state.sessions) > 0 {
		state.showActionWarning(m.BackupRestoreTitle, m.BackupErrSessions)
		return
	}
	paths, err := state.options.OpenFiles(app.OpenFileOptions{
		Title:   m.BackupPickerTitle,
		Filters: []app.FileFilter{{Name: "pshell backup", Pattern: "*.pshellbak;*.mottybak"}},
	})
	if errors.Is(err, app.ErrCanceled) || err == nil && len(paths) == 0 {
		return
	}
	if err != nil {
		state.showActionFailure(m.BackupRestoreTitle, err, state.messages.ActionFeedback.FilePickerFailed)
		return
	}
	info, err := os.Stat(paths[0])
	if err == nil && info.Size() > backup.MaxSize {
		err = backup.ErrTooLarge
	}
	var data []byte
	if err == nil {
		data, err = os.ReadFile(paths[0])
	}
	if err != nil {
		detail := state.messages.ActionFeedback.ReadFailed
		if errors.Is(err, backup.ErrTooLarge) {
			detail = state.messages.ActionFeedback.BackupTooLarge
		}
		state.showFileReadFailure(m.BackupRestoreTitle, err, detail)
		return
	}
	state.openForm(formDialog{
		title: m.BackupRestoreTitle, description: m.BackupRestoreDescription, submit: m.BackupRestoreConfirm, danger: true,
		run: func(state *State, form *formDialog) string {
			document, err := backup.Open(data, form.value(0))
			if err != nil {
				return state.backupErrorText(err)
			}
			hosts, err := state.applyBackup(document)
			var partial *partialRestoreError
			switch {
			case errors.As(err, &partial):
				state.status = partial.message
			case err != nil:
				return state.backupErrorText(err)
			default:
				state.status = fmt.Sprintf(state.messages.Tools.BackupRestoredFmt, hosts)
			}
			return ""
		},
	}, formField{label: m.BackupPassword, secure: true})
}

func (state *State) clickBackupSettings(id gfx.ID) bool {
	switch id {
	case hitBackupExport:
		state.openExportBackup()
	case hitBackupRestore:
		state.openRestoreBackup()
	default:
		return false
	}
	return true
}

func (state *State) paintBackupSettings(page *settingsPage) {
	m := state.messages.Tools
	page.groups(func() {
		page.group(m.BackupGroupFile, func() {
			page.actionRow(m.BackupExportRow, m.BackupExportDescription, false,
				components.ButtonAction{ID: hitBackupExport, Label: m.BackupExport, Variant: components.ButtonOutline},
				components.ButtonAction{ID: hitBackupRestore, Label: m.BackupRestore, Variant: components.ButtonOutline},
			)
		})
	})
}
