// Modified for pshell in 2026 under the Apache License, Version 2.0.

package workbench

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
)

// A path is just an input to the local importer. Never expand shell commands,
// variables or relative paths using the application's working directory.
func hostKeyFilePath(input string) string {
	path := strings.TrimSpace(input)
	if len(path) >= 2 && (path[0] == '"' || path[0] == '\'') && path[len(path)-1] == path[0] {
		path = path[1 : len(path)-1]
	}
	if strings.ContainsAny(path, "\x00\r\n") {
		return ""
	}
	if len(path) > 1 && path[0] == '~' && os.IsPathSeparator(path[1]) {
		home, err := os.UserHomeDir()
		if err != nil {
			return ""
		}
		path = filepath.Join(home, path[2:])
	}
	if !filepath.IsAbs(path) {
		return ""
	}
	return filepath.Clean(path)
}

func (state *State) openHostKeyPath() {
	m := state.messages
	state.openForm(formDialog{
		title: m.KeyImportTitle, description: m.KeyPathHint, submit: m.KeyPathSubmit,
		cancel: func(s *State) { s.modal = modalNewHost },
		run: func(s *State, form *formDialog) string {
			return s.submitHostKeyPath(form.value(0))
		},
	}, formField{label: m.KeyPathLabel, placeholder: "~/.ssh/id_ed25519"})
}

func (state *State) submitHostKeyPath(input string) string {
	m := state.messages
	path := hostKeyFilePath(input)
	if path == "" {
		return m.KeyPathInvalid
	}
	if state.secrets.vault == nil {
		return m.VaultUnavailable
	}
	if state.secrets.vault.NeedsConversion() {
		return m.Autofill.ErrorVaultLocked
	}
	// Check before opening so a pasted directory or FIFO never blocks the UI.
	file, err := os.Stat(path)
	if errors.Is(err, os.ErrNotExist) {
		return m.ActionFeedback.FileMissing
	}
	if err != nil {
		return m.ActionFeedback.ReadDenied
	}
	if !file.Mode().IsRegular() {
		return m.KeyPathInvalid
	}
	result, err := state.importKeyFile(path, true)
	if err != nil {
		return result.problem
	}
	if result.identity.Error != "" || result.identity.Fingerprint == "" {
		return m.AuthKeyUnavailable
	}
	state.selectedIdentityID = result.identity.ID
	if result.added {
		state.finishKeyImport(1)
	}
	state.closeModal()
	state.modal = modalNewHost
	state.chooseHostKey(result.identity.Fingerprint)
	state.prefillKeyPassphrase()
	state.dialogError = ""
	return ""
}
