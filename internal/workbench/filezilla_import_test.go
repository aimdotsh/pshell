package workbench

import (
	"github.com/vivaui/viva/app"
	"testing"
)

func TestFileZillaImportPreview(t *testing.T) {
	options := freshOptions(t)
	options.OpenFiles = func(request app.OpenFileOptions) ([]string, error) {
		if !request.AllowMultiple || len(request.Filters) != 1 || request.Filters[0].Pattern != "*.xml" {
			t.Fatalf("picker: %+v", request)
		}
		return []string{"../sessionimport/testdata/filezilla/sitemanager.xml"}, nil
	}
	state := newTestState(t, options)
	for attempt := range 2 {
		state.Click(hitImportMenu)
		clickPageMenuRow(t, state, state.messages.Tools.ImportSessions)
		if _, texts := paintedTexts(state); !contains(texts, "FileZilla") {
			t.Fatal("missing FileZilla source")
		}
		state.Click(hitImportFileZilla)
		preview := state.sessionImport
		if state.modal != modalSessionImportPreview || !preview.connectionsOnly || len(preview.passwords) != 0 || preview.plan.duplicateHosts != attempt || len(state.hosts) != attempt {
			t.Fatal("expected connection-only preview with duplicate detection")
		}
		state.clickSessionImportPreview(hitImportConnectionsOnly)
		if _, texts := paintedTexts(state); !contains(texts, state.messages.Tools.ImportFileZillaNotice) {
			t.Fatalf("missing password notice: %v", texts)
		}
		state.Click(hitHostImportDone)
	}
	saved := newTestState(t, options)
	host := mustHostLabel(t, saved, "Stage")
	if len(saved.hosts) != 1 || host.Notes != "Build & test" || host.Group != "Team/测试" {
		t.Fatal("expected one saved site with notes and group")
	}
}
