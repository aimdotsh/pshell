package workbench

import (
	"fmt"
	"path/filepath"
	"testing"

	"github.com/vivaui/viva/app"
)

func TestXftpImportPreviewAndDuplicates(t *testing.T) {
	root := filepath.Join("..", "sessionimport", "testdata", "Sessions")
	options := freshOptions(t)
	options.OpenFiles = func(p app.OpenFileOptions) ([]string, error) {
		if !p.AllowMultiple || len(p.Filters) != 1 || p.Filters[0].Pattern != "*.xfp;*.xts" {
			t.Fatalf("unexpected Xftp picker: %+v", p)
		}
		return []string{filepath.Join(root, "Lab", "East", "demo.xfp"), filepath.Join(root, "legacy.xfp")}, nil
	}
	state := newTestState(t, options)
	m := state.messages.Tools
	for i := range 2 {
		state.Click(hitImportMenu)
		clickPageMenuRow(t, state, m.ImportSessions)
		if _, texts := paintedTexts(state); !contains(texts, "Xftp (.xfp, .xts)") || !contains(texts, m.ImportXftpFolder) {
			t.Fatal("missing Xftp picker")
		}
		state.Click(hitImportXftp)
		if state.modal != modalSessionImportPreview || !state.sessionImport.connectionsOnly || len(state.sessionImport.passwords) != 0 || len(state.hosts) != i {
			t.Fatal("expected connections-only preview before saving")
		}
		state.clickSessionImportPreview(hitImportConnectionsOnly)
		if _, texts := paintedTexts(state); !contains(texts, fmt.Sprintf(m.ImportXftpSummaryFmt, 1, 0)) || !contains(texts, "FTP · legacy.xfp") {
			t.Fatalf("missing Xftp warnings: %v", texts)
		}
		state.Click(hitHostImportDone)
	}
	restarted := newTestState(t, options)
	host := mustHostLabel(t, restarted, "demo")
	if len(restarted.hosts) != 1 || host.Notes != "Lab\nEast" || host.Address != "demo.example" || host.Port != 2222 || host.User != "ops" {
		t.Fatalf("unexpected imported hosts: %+v", restarted.hosts)
	}
}
