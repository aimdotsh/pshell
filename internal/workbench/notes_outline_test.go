package workbench

import (
	"strings"
	"testing"
	"unicode/utf8"
)

func TestNoteOutlineLevels(t *testing.T) {
	source := "中文🙂\r\n"
	for level := 1; level <= 6; level++ {
		source += "  " + strings.Repeat("#", level) + "\t标题 C# ###\r\n"
	}
	rows, limited := parseNoteOutline(source)
	if limited || len(rows) != 6 {
		t.Fatalf("rows %v limited %v", rows, limited)
	}
	for i, h := range rows {
		if h.level != i+1 || h.line != i+2 || h.label != "标题 C#" || !strings.HasPrefix(source[h.offset:], strings.Repeat("#", i+1)+"\t") {
			t.Errorf("row %d = %+v", i, h)
		}
	}
}

func TestNoteOutlineFencesAndEmpty(t *testing.T) {
	for _, source := range []string{"", "plain\n#tag\n####### seven\n    # code\n#   ###", "  ````go\n# hidden\n```\n# hidden\n```` text\n# hidden", "~~~\n# hidden\n```\n# hidden"} {
		if rows, limited := parseNoteOutline(source); len(rows) != 0 || limited {
			t.Fatalf("expected empty, got %v", rows)
		}
	}
	rows, _ := parseNoteOutline("```go\r\n# hidden\r\n ````\r\n~~~txt\n## hidden\n~~~\n# visible")
	if len(rows) != 1 || rows[0].line != 7 || rows[0].label != "visible" {
		t.Fatalf("rows %v", rows)
	}
}

func TestNoteOutlineBounds(t *testing.T) {
	source := "# ok\n# " + strings.Repeat("界", noteOutlineBytes/3) + "\n# late"
	rows, limited := parseNoteOutline(source)
	if !limited || len(rows) != 1 || rows[0].label != "ok" {
		t.Fatal("partial line or text beyond byte limit included")
	}
	rows, limited = parseNoteOutline(strings.Repeat("# "+strings.Repeat("界", 110)+"\n", noteOutlineRows+1))
	if !limited || len(rows) != noteOutlineRows || utf8.RuneCountInString(rows[0].label) != noteOutlineLabelRunes+1 || !utf8.ValidString(rows[0].label) {
		t.Fatal("row or label limit")
	}
}

func TestNoteOutlineRefreshAndJump(t *testing.T) {
	s := newTestState(t, freshOptions(t))
	s.Click(hitNotes)
	s.Click(hitNoteAdd)
	n := &s.notes
	n.view.mode = noteSource
	prefix := "# Same\n" + strings.Repeat("中文🙂\n", 80)
	n.body.Insert(prefix)
	paintNotesPage(s, 800)
	s.Click(hitNoteOutline)
	paintNotesPage(s, 800)
	if n.view.outline == nil || len(n.view.outline.headings) != 1 {
		t.Fatal("outline did not open")
	}
	n.body.Insert("## Same")
	paintNotesPage(s, 800)
	if n.view.outline == nil || len(n.view.outline.headings) != 2 {
		t.Fatal("outline did not refresh")
	}
	offset := n.view.outline.headings[1].offset
	s.jumpToNoteHeading(n, offset)
	if offset != len(prefix) || n.body.Caret() != utf8.RuneCountInString(prefix) || n.body.String() != prefix+"## Same" || n.view.focus != hitNoteBody || n.code.ScrollY() <= 0 {
		t.Fatalf("jump offset %d caret %d scroll %v", offset, n.body.Caret(), n.code.ScrollY())
	}
}
