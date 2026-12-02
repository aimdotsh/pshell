//go:build darwin || windows || linux

package workbench

import (
	"testing"

	"github.com/vivaui/viva/app"
)

func TestHeadlessSSHLogSettingsUseDirectoryPickerAndSaveName(t *testing.T) {
	state, view := openIdleKeepAliveForm(t, protocolSSH)
	dir := t.TempDir()
	state.options.OpenDirectory = func(options app.OpenDirectoryOptions) (string, error) {
		if options.Title != state.messages.SessionLogs.SSHLogBrowse {
			t.Fatalf("unexpected picker title: %q", options.Title)
		}
		return dir, nil
	}
	clickFormHit(t, view, hitDialogAdvanced)
	focusFormHit(t, state, view, hitDialogAutoSSHLog)
	clickFormHit(t, view, hitDialogAutoSSHLog)
	focusFormHit(t, state, view, hitDialogSSHLogBrowse)
	clickFormHit(t, view, hitDialogSSHLogBrowse)
	focusFormHit(t, state, view, hitDialogSSHLogName)
	if err := view.Type("maintenance.log"); err != nil {
		t.Fatal(err)
	}
	host := state.editor.host(0)
	if !host.AutoSSHLog || host.SSHLogDir != dir || host.SSHLogName != "maintenance.log" {
		t.Fatalf("log settings from controls: %v %q %q", host.AutoSSHLog, host.SSHLogDir, host.SSHLogName)
	}
}
