package workbench

import (
	"pshell/internal/snippetimport"
	"testing"
)

func TestXshellQuickCommandPreviewAndDedup(t *testing.T) {
	s := newTestState(t, testOptions(t))
	s.activeSection = sectionSnippets
	s.previewXshellCommands(snippetimport.Result{Entries: []snippetimport.Entry{{Name: "List", Command: "ls", Group: "ops", Run: true}, {Command: "ls"}}})
	if len(s.snippets.list) != 0 || len(s.snippets.incoming) != 1 || s.snippets.skipped != 1 {
		t.Fatal("preview changed saved commands or failed to deduplicate")
	}
	s.applyXshellCommands()
	if len(s.snippets.list) != 1 || s.snippets.list[0].Run || s.snippets.list[0].Group != "ops" {
		t.Fatal("unsafe import")
	}
}
