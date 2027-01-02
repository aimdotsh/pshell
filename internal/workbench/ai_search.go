// Copyright 2026 Motty contributors
// Adapted and modified for pshell in 2027 under the Apache License, Version 2.0.

package workbench

import (
	"context"
	"fmt"
	"strings"

	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/text"
	"github.com/vivaui/viva/ui"
)

var (
	hitAISearchField = tree.ID(aiPanelHits, "search-field")
	hitAIFind        = tree.ID(aiPanelHits, "find")
	hitAIPrev        = tree.ID(aiPanelHits, "find-prev")
	hitAINext        = tree.ID(aiPanelHits, "find-next")
	hitAIEndFind     = tree.ID(aiPanelHits, "find-close")
)

type aiOccurrence struct {
	surface int
	span    ui.TextRange
}

type aiSearch struct {
	field              ui.Field
	editor             text.Editor
	bound, focus, find bool
	query              string
	cancel             context.CancelFunc
	matches            []aiOccurrence
	current, scanned   int
	reveal             bool
}

func (s *State) endAISearch() {
	s.cancelAIHistoryRead()
	p := &s.ai.panel
	if p.search.cancel != nil {
		p.search.cancel()
	}
	p.history = false
	p.search = aiSearch{}
}

func (s *State) aiPanelLoadHistory() {
	s.cancelAIHistoryRead()
	p := &s.ai.panel
	h := &p.search
	if h.cancel != nil {
		h.cancel()
		h.cancel = nil
	}
	s.ai.conversations = nil
	p.historyDates = nil
	p.historyTop = 0
	p.historyList = ui.ListState{}
	db, err := s.aiStore()
	if err != nil {
		s.ai.notice = err.Error()
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	h.cancel = cancel
	query, invalidate := h.query, s.options.Invalidate
	run := func(async bool) {
		rows, err := db.ConversationsContext(ctx, query, aiMaxHistory)
		apply := func(state *State) {
			// A newer request can arrive while this callback waits on the window queue.
			if ctx.Err() != nil {
				return
			}
			cancel()
			state.ai.panel.search.cancel = nil
			if state.ai.store != db {
				return
			}
			if err != nil {
				state.ai.notice = err.Error()
				return
			}
			state.ai.conversations = rows
			for _, row := range rows {
				state.ai.panel.historyDates = append(state.ai.panel.historyDates, row.Updated.Local().Format("2006-01-02 15:04"))
			}
		}
		if !async {
			apply(s)
		} else if ctx.Err() == nil && !s.aiPostWithInvalidator(apply, invalidate) {
			cancel()
		}
	}
	// Headless callers without a window loop expect the initial unfiltered list immediately.
	if s.post == nil && query == "" {
		run(false)
		return
	}
	go run(true)
}

func (s *State) beginAIFind(query string) {
	if query == "" {
		return
	}
	h := &s.ai.panel.search
	h.find, h.focus = true, true
	h.editor.Insert(query)
}

func (h *aiSearch) step(delta int) {
	if n := len(h.matches); n > 0 {
		h.current = (h.current + n + delta) % n
		h.reveal = true
	}
	h.focus = true
}

func (s *State) declareAISearch(c ui.C) {
	p, m := &s.ai.panel, s.messages
	h := &p.search
	if !h.bound {
		h.field.Bind(&h.editor)
		h.bound = true
	}
	label := m.AIPanel.FindConversation
	if p.history {
		label = m.AIPanel.HistorySearch
	}
	ui.Row(c).Height(40).PadX(aiPad).Shrink(0).Gap(4).Items(ui.Center).Children(func() {
		field := ui.TextField(c, &h.field, label, label, ui.WithID(hitAISearchField)).Height(28).Grow(1).MinWidth(0)
		if h.focus {
			field.RequestFocus()
			h.focus = false
		}
		query := strings.TrimSpace(h.editor.CommittedString())
		if p.history {
			if query != h.query {
				h.query = query
				s.aiPanelLoadHistory()
			}
			return
		}
		if canvas := c.Canvas(); canvas != nil {
			s.refreshAIMatches(canvas, query)
		}
		disabled := len(h.matches) == 0
		if query != "" {
			count := m.TerminalFindNoMatches
			if !disabled {
				format := m.TerminalFindCountFmt
				if len(h.matches) == aiFindLimit {
					format = m.TerminalFindTruncatedFmt
				}
				count = fmt.Sprintf(format, h.current+1, len(h.matches))
			}
			ui.Text(c, count).Color(s.pal.muted).FontSize(aiSizes.small).Shrink(0)
		}
		s.declareIconButton(c, hitAIPrev, iconArrowUp, m.TerminalFindPrevious, disabled, iconButtonQuiet).Size(24, 24)
		s.declareIconButton(c, hitAINext, iconChevronDown, m.TerminalFindNext, disabled, iconButtonQuiet).Size(24, 24)
		s.declareIconButton(c, hitAIEndFind, iconClose, m.TerminalFindClose, false, iconButtonQuiet).Size(24, 24)
	})
}

// SQLite LIKE folds ASCII only. Preserve byte positions for the text layouts.
func aiFoldASCII(value string) string {
	return strings.Map(func(r rune) rune {
		if r >= 'A' && r <= 'Z' {
			return r + 32
		}
		return r
	}, value)
}

const aiFindLimit = 10000

func (s *State) refreshAIMatches(canvas *gfx.Canvas, query string) {
	p := &s.ai.panel
	h := &p.search
	if query != h.query {
		h.query = query
		h.matches = nil
		h.scanned = 0
		h.current = 0
		h.reveal = false
	}
	if query == "" {
		return
	}
	// Keep matches before the first rebuilt row, including during streaming.
	first := min(h.scanned, len(p.rows))
	for i := range p.rows {
		if s.prepareAIRow(canvas, i) {
			first = min(first, i)
		}
	}
	if first == len(p.rows) && first == h.scanned {
		return
	}
	h.scanned = len(p.rows)
	start := aiTextSurface(first, aiTextPrimary)
	old := h.highlight()
	for len(h.matches) > 0 && h.matches[len(h.matches)-1].surface >= start {
		h.matches = h.matches[:len(h.matches)-1]
	}
	needle := aiFoldASCII(query)
	for i := start; i < p.textSurfaces() && len(h.matches) < aiFindLimit; i++ {
		row, part := aiTextSurfaceRow(i)
		v := &p.rows[row]
		layout := v.textLayout(part)
		if layout == nil {
			continue
		}
		end := layout.TextLen()
		if v.kind != aiAssistant {
			lines := v.plain[part].lines
			if len(lines) == 0 {
				continue
			}
			end = lines[len(lines)-1].end
		}
		value := aiFoldASCII(layout.SelectedText(ui.TextRange{Focus: end}))
		for offset := 0; len(h.matches) < aiFindLimit; {
			pos := strings.Index(value[offset:], needle)
			if pos < 0 {
				break
			}
			lo := offset + pos
			offset = lo + len(needle)
			h.matches = append(h.matches, aiOccurrence{i, ui.TextRange{Anchor: lo, Focus: offset}})
		}
	}
	if h.current >= len(h.matches) {
		h.current = 0
	}
	if h.highlight() != old {
		h.reveal = len(h.matches) > 0
	}
}

func (h *aiSearch) highlight() aiOccurrence {
	if len(h.matches) == 0 {
		return aiOccurrence{surface: -1}
	}
	return h.matches[h.current]
}

func (p *aiPanel) positionMatch(canvas *gfx.Canvas, area gfx.Rect) {
	h := &p.search
	if !h.reveal || len(h.matches) == 0 {
		return
	}
	match := h.highlight()
	row, part := aiTextSurfaceRow(match.surface)
	if row < p.textFirst || row > p.textLast {
		return
	}
	h.reveal = false
	v := &p.rows[row]
	var y, height float32
	if v.kind == aiAssistant {
		caret, ok := v.md.CaretAt(match.span.Anchor)
		if !ok {
			return
		}
		y, height = caret.Y, caret.Height
	} else {
		block := &v.plain[part]
		for i, line := range block.lines {
			if line.end > match.span.Anchor {
				height = block.lineHeight
				y = block.rect.Y + float32(i)*height
				break
			}
		}
	}
	if height > 0 && (y < area.Y || y+height > area.Bottom()-32) {
		p.messageScroll.ScrollTo(p.messageScroll.Offset + y - area.Y - area.Height/3)
		canvas.RequestFrame()
	}
}
