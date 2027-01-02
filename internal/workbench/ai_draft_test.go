package workbench

import (
	"strings"
	"testing"

	"github.com/vivaui/viva/gfx"
	"pshell/internal/ai/llm"
	layoutcore "pshell/internal/workspace"
)

func TestTerminalDraftMenu(t *testing.T) {
	model := &scriptedModel{}
	s, shell := panelState(t, model)
	withModel(t, s)
	shell.say("日志\r\nTOKEN=fake-secret")
	s.Wake()
	paintAt(s, panelWide)
	source := &s.sessions[0]
	rightClick(s, source, 300, 300)
	canvas, _ := paintAt(s, panelWide)
	if !panelHit(t, canvas, hitTerminalMenuDraft).Disabled {
		t.Fatal("empty selection enabled")
	}
	chooseMenu(t, s, hitTerminalMenuSelectAll)
	s.ai.input.Insert("原稿")
	s.ai.input.MoveTo(0, true)
	s.ai.attachments = []aiAttachment{{path: "keep"}}
	rightClick(s, source, 300, 300)
	paintAt(s, panelWide)
	selected := source.term.selection.visibleText(source.term)
	chooseMenu(t, s, hitTerminalMenuDraft)
	if !strings.Contains(selected, "日志\nTOKEN=fake-secret") || s.ai.input.String() != "原稿\n\n"+selected {
		t.Fatalf("draft %q", s.ai.input.String())
	}
	if !s.aiPanelVisible() || !s.ai.targetSet || s.ai.target.ID != sessionHandle(source.ID) || len(s.ai.attachments) != 1 || s.ai.attachments[0].path != "keep" {
		t.Fatal("missing binding, panel or attachment")
	}
	if s.ai.run != nil || len(s.ai.items) != 0 || requestCount(model) != 0 {
		t.Fatal("selection sent")
	}
}

func TestTerminalDraftShortcutSplit(t *testing.T) {
	model := &scriptedModel{turn: func(int, llm.Request) []llm.Event { return textTurn("ok") }}
	s, shell := panelState(t, model)
	withModel(t, s)
	shell.say("TOKEN=fake-secret")
	s.Wake()
	openHostInSplit(t, s, 2, layoutcore.Horizontal)
	paintAt(s, panelWide)
	source := &s.sessions[0]
	rightClick(s, source, 100, 300)
	paintAt(s, panelWide)
	chooseMenu(t, s, hitTerminalMenuSelectAll)
	s.aiSetSelected([]uint32{s.sessions[1].ID})
	target := s.ai.target.ID
	s.ai.input.Insert("keep")
	chord := s.shortcuts.chords.Chord(shortcutDraftSelection)
	key := gfx.KeyEvent{Target: terminalHit(s, 0), Text: string(chord.Char), Modifiers: chord.Modifiers}
	if !s.Shortcut(key).Handled || s.status != s.messages.AIPanel.DraftTargetMismatch || s.ai.input.String() != "keep" || s.ai.target.ID != target {
		t.Fatalf("mismatch not blocked: %q", s.status)
	}
	s.aiSetSelected([]uint32{source.ID})
	run := &aiRun{}
	s.ai.attachments = []aiAttachment{{path: "private", upload: true}}
	s.ai.run = run
	defer func() { s.ai.run = nil }()
	if !s.Shortcut(key).Handled || !strings.Contains(s.ai.input.String(), "keep\n\nTOKEN=fake-secret") || len(s.ai.items) != 0 || s.ai.run != run {
		t.Fatalf("unexpected running draft %q", s.ai.input.String())
	}

	// Simulate completion with a previously queued question. Disable the
	// independent Ask-mode screen context to isolate the composer.
	s.ai.run = nil
	s.ai.settings.contextLines = 0
	draft := s.ai.input.String()
	s.aiFinishPending([]string{"earlier question"}, true)
	pumpUntil(t, s, "queued request", func() bool { return requestCount(model) == 1 && s.ai.run == nil })
	if len(s.ai.attachments) != 1 || s.ai.attachments[0].path != "private" {
		t.Fatal("queued send consumed a draft attachment")
	}
	messages := requestAt(model, 0)
	if messages[len(messages)-1].Text != "earlier question" || s.ai.input.String() != draft {
		t.Fatal("queued request included or displaced the draft")
	}
}
