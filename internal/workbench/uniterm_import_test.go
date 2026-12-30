package workbench

import (
	"fmt"
	"testing"

	"github.com/vivaui/viva/app"
)

func TestUniTermImportPreview(t *testing.T) {
	options := freshOptions(t)
	options.OpenFiles = func(p app.OpenFileOptions) ([]string, error) {
		if p.AllowMultiple || len(p.Filters) != 1 || p.Filters[0].Pattern != "*.utm" {
			t.Fatal("wrong UniTerm picker")
		}
		return []string{"../sessionimport/testdata/uniterm.utm"}, nil
	}
	state := newTestState(t, options)
	for i := range 2 {
		state.Click(hitImportMenu)
		clickPageMenuRow(t, state, state.messages.Tools.ImportSessions)
		if _, texts := paintedTexts(state); !contains(texts, "UniTerm") {
			t.Fatal("missing source")
		}
		state.Click(hitImportUniTerm)
		pending := state.sessionImport
		if state.modal != modalSessionImportPreview || !pending.connectionsOnly || len(pending.passwords) != 0 || len(state.hosts) != 7*i || pending.plan.duplicateHosts != 7*i {
			t.Fatal("unexpected preview or duplicates")
		}
		if !contains(pending.plan.warnings, state.messages.Tools.UniTermCredentials) || !contains(pending.plan.warnings, fmt.Sprintf(state.messages.Tools.UniTermSkippedFmt, 4)) {
			t.Fatal("missing warnings")
		}
		state.clickSessionImportPreview(hitImportConnectionsOnly)
		state.Click(hitHostImportDone)
	}
	saved := newTestState(t, options)
	if len(saved.hosts) != 7 || mustHostLabel(t, saved, "Build").Notes != "line one\nline two" || mustHostLabel(t, saved, "win.example").Notes != "desktop" {
		t.Fatal("incorrect persisted hosts or notes")
	}
}
