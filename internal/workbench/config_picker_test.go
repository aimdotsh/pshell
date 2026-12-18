package workbench

import (
	"testing"

	"github.com/vivaui/viva/app"
)

func TestConfigImportPickerScope(t *testing.T) {
	options := freshOptions(t)
	options.OpenFiles = func(app.OpenFileOptions) ([]string, error) {
		t.Fatal("configuration import used the ordinary file picker")
		return nil, app.ErrCanceled
	}
	options.OpenDirectory = func(app.OpenDirectoryOptions) (string, error) {
		t.Fatal("session import used the ordinary folder picker")
		return "", app.ErrCanceled
	}
	var files, folders int
	options.openConfigFiles = func(app.OpenFileOptions) ([]string, error) {
		files++
		return nil, app.ErrCanceled
	}
	options.openConfigDirectory = func(app.OpenDirectoryOptions) (string, error) {
		folders++
		return "", app.ErrCanceled
	}
	state := newTestState(t, options)
	state.Click(hitImportSSHConfig)
	state.clickSSHSync(hitSettingsSSHSyncFile)
	state.importKeys()
	state.Click(hitImportSessions)
	state.Click(hitImportTabby)
	state.Click(hitImportSessions)
	state.Click(hitImportXshell)
	state.Click(hitImportSessions)
	state.Click(hitImportSecureCRT)
	if files != 5 || folders != 1 || state.sshSync.file.Path != "" || len(state.hosts) != 0 || len(state.identities) != 0 {
		t.Fatalf("canceled imports: files=%d folders=%d sync path=%q hosts=%d keys=%d", files, folders, state.sshSync.file.Path, len(state.hosts), len(state.identities))
	}
}
