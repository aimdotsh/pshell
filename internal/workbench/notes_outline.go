// Adapted from t8y2/motty internal/workbench/notes_outline.go (Apache-2.0).
// Modified for pshell: bounded ATX parsing, live refresh, current section,
// localized labels and integration with the pinned Viva API.

package workbench

import (
	"strings"

	"github.com/vivaui/viva/ui"
	"pshell/internal/i18n"
	"pshell/internal/workbench/icons"
)

const (
	noteOutlineBytes      = 1 << 20
	noteOutlineRows       = 512
	noteOutlineLabelRunes = 100
)

type noteHeading struct {
	label               string
	level, line, offset int // one-based line, zero-based byte offset of the first #
}

func parseNoteOutline(source string) ([]noteHeading, bool) {
	limited := len(source) > noteOutlineBytes
	if limited {
		// Never turn a partial final line into a heading.
		source = source[:strings.LastIndexByte(source[:noteOutlineBytes], '\n')+1]
	}
	var headings []noteHeading
	var fence byte
	var width int
	for line, start := 1, 0; start < len(source); line++ {
		raw, _, _ := strings.Cut(source[start:], "\n")
		offset := start
		start += len(raw) + 1
		body := strings.TrimLeft(raw, " ")
		indent := len(raw) - len(body)
		if indent > 3 || body == "" {
			continue
		}
		marker := body[0]
		run := 1
		if marker == '#' || marker == '~' || marker == '`' {
			for run < len(body) && body[run] == marker {
				run++
			}
		}
		rest := body[run:]
		if fence != 0 {
			if marker == fence && run >= width && strings.Trim(rest, " \t\r") == "" {
				fence = 0
			}
			continue
		}
		if (marker == '~' || marker == '`') && run >= 3 {
			if marker != '`' || !strings.ContainsRune(rest, '`') {
				fence, width = marker, run
			}
			continue
		}
		if marker != '#' || run > 6 || len(rest) == 0 || (rest[0] != ' ' && rest[0] != '\t') {
			continue
		}
		title := strings.TrimRight(rest, " \t\r")
		if prefix := strings.TrimRight(title, "#"); len(prefix) > 0 && (prefix[len(prefix)-1] == ' ' || prefix[len(prefix)-1] == '\t') {
			title = prefix
		}
		title = strings.TrimSpace(title)
		if title == "" {
			continue
		}
		if len(headings) == noteOutlineRows {
			return headings, true
		}
		runes := 0
		for i := range title {
			if runes == noteOutlineLabelRunes {
				title = title[:i] + "…"
				break
			}
			runes++
		}
		headings = append(headings, noteHeading{title, run, line, offset + indent})
	}
	return headings, limited
}

var hitNoteOutline = tree.ID(notesHits, "outline")

type noteOutline struct {
	source   string
	headings []noteHeading
	limited  bool
}

func (s *State) noteOutlineLabels() (string, string, string) {
	switch s.language {
	case i18n.Chinese:
		return "笔记大纲", "暂无标题", "仅显示前 1 MiB 内的前 512 个标题"
	case i18n.TraditionalChinese:
		return "筆記大綱", "暫無標題", "僅顯示前 1 MiB 內的前 512 個標題"
	default:
		return "Note outline", "No headings", "First 512 headings within 1 MiB only"
	}
}

func (s *State) declareNoteOutlineButton(c ui.C, n *notesUI) {
	label, _, _ := s.noteOutlineLabels()
	button := s.declareNoteToolbarButton(c, hitNoteOutline, label, icons.ListTree, false)
	n.page.captureAnchor(c, n, hitNoteOutline, button)
}

func (n *notesUI) openNoteOutline() {
	if n.noteDraft == nil || n.selected == "" {
		return
	}
	v := &n.view
	v.menu, v.menuID = "outline", n.selected
	v.overlayFrom, v.returnFocus = hitNoteOutline, hitNoteOutline
}

func (s *State) declareNoteOutline(c ui.C, n *notesUI) {
	v := &n.view
	if v.menu != "outline" {
		v.outline = nil
		return
	}
	anchor, ok := n.page.anchorBox(n)
	if !ok || n.noteDraft == nil || v.menuID != n.selected {
		v.menu = ""
		v.outline = nil
		return
	}
	source := n.body.String()
	changed := v.outline != nil && v.outline.source != source
	if v.outline == nil || changed {
		headings, limited := parseNoteOutline(source)
		v.outline = &noteOutline{source, headings, limited}
	}
	current := -1
	if n.previewOnlyOutline() {
		if pos, found := n.rendered.SourceAtY(source, max(0, n.previewScroll-6)); found {
			current = pos
		}
	} else {
		selection, _ := n.noteSelections()
		current = n.body.ByteOffset(selection.End)
	}
	open := true
	ui.Menu(c, anchor, &open, func(menu *ui.MenuItems) {
		menu.WidthRange(230, 360)
		if n.windowView {
			menu.Above()
		}
		_, empty, limit := s.noteOutlineLabels()
		rows := v.outline.headings
		if len(rows) == 0 && !v.outline.limited {
			menu.Item(empty).Disabled(true)
		}
		for i, h := range rows {
			active := current >= h.offset && (i+1 == len(rows) || current < rows[i+1].offset)
			row := menu.Item(strings.Repeat("　", h.level-1) + h.label).Chosen(active)
			if row.Clicked() && !changed {
				id := n.selected
				c.After(func() {
					if n.noteDraft != nil && n.selected == id && n.body.String() == source {
						s.jumpToNoteHeading(n, h.offset)
					}
				})
			}
		}
		if v.outline.limited {
			menu.Item(limit).Disabled(true)
		}
	})
	if !open {
		v.menu = ""
		v.outline = nil
	}
}

func (n *notesUI) previewOnlyOutline() bool {
	return n.page.kind == noteSurfaceSidebar || n.view.mode == notePreview
}

func (s *State) jumpToNoteHeading(n *notesUI, offset int) {
	if n.previewOnlyOutline() {
		if y, ok := n.rendered.YAtSource(n.body.String(), offset); ok {
			n.setPreviewScroll(y + 6)
		}
		return
	}
	if n.composing() || !s.activateNoteView(n) {
		return
	}
	n.body.MoveTo(n.body.RuneIndex(offset), false)
	n.captureNoteSelection()
	n.view.focus = hitNoteBody
	if y, ok := n.code.YAtOffset(offset); ok {
		n.code.SetScrollY(y)
	} else {
		n.code.Reveal(offset)
	}
}
