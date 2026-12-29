package workbench

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/vivaui/viva/app"
)

func TestMRemoteNGImportPreviewAndDuplicates(t *testing.T) {
	options := freshOptions(t)
	options.OpenFiles = func(p app.OpenFileOptions) ([]string, error) {
		if !strings.Contains(p.Title, "confCons.xml") || len(p.Filters) != 1 || p.Filters[0].Pattern != "*.xml" {
			t.Fatal("missing mRemoteNG file filter")
		}
		return []string{filepath.Join("..", "sessionimport", "testdata", "confCons.xml")}, nil
	}
	state := newTestState(t, options)
	for i := 0; i < 3; i++ {
		state.Click(hitImportMenu)
		clickPageMenuRow(t, state, state.messages.Tools.ImportSessions)
		if _, texts := paintedTexts(state); !contains(texts, "mRemoteNG") {
			t.Fatal("missing source")
		}
		state.Click(hitImportMRemoteNG)
		preview := state.sessionImport
		if state.modal != modalSessionImportPreview || !preview.connectionsOnly || len(preview.passwords) != 0 || !contains(preview.plan.warnings, state.messages.Tools.ImportMRemoteNGPasswords) {
			t.Fatal("missing connections-only preview or password warning")
		}
		if i == 0 {
			state.Click(hitImportPreviewCancel)
			if len(newTestState(t, options).hosts) != 0 {
				t.Fatal("cancel saved hosts")
			}
			continue
		}
		if i == 2 && len(preview.plan.hosts) != 0 {
			t.Fatal("duplicate hosts in preview")
		}
		state.Click(hitImportConnectionsOnly)
		state.Click(hitHostImportDone)
	}
	saved := newTestState(t, options)
	shell := mustHostLabel(t, saved, "Shell")
	desktop := mustHostLabel(t, saved, "Desktop")
	if len(saved.hosts) != 3 || shell.Group != "实验室/Linux" || shell.Notes != "A & B" || desktop.Protocol != protocolRDP || desktop.Notes != "Windows" || mustHostLabel(t, saved, "Screen").Protocol != protocolVNC {
		t.Fatal("unexpected saved hosts")
	}
}
