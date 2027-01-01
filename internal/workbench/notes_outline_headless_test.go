//go:build darwin || windows || linux

package workbench

import (
	"strings"
	"testing"
)

func TestNoteOutlineMenuClick(t *testing.T) {
	s, v := openNotesRenameSession(t, "Outline", false)
	n := &s.notes
	n.view.mode = noteSource
	n.body.Insert("\n# Destination\n中文")
	source := n.body.String()
	label, _, _ := s.noteOutlineLabels()
	if err := v.ClickLabel(label); err != nil {
		t.Fatal(err)
	}
	if err := v.ClickLabel("Destination"); err != nil {
		t.Fatal(err)
	}
	if n.body.ByteOffset(n.body.Caret()) != strings.Index(source, "#") || n.body.String() != source || n.view.menu != "" {
		t.Fatal("menu did not navigate to heading")
	}
}
