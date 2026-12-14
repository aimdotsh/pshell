// Copyright 2026 pshell contributors
// SPDX-License-Identifier: Apache-2.0

package workbench

import (
	"strings"
	"testing"

	"pshell/internal/ai/agent"
	"pshell/internal/ai/attach"
	"pshell/internal/ai/llm"
	"pshell/internal/ai/store"
	"pshell/internal/ai/tools"
)

func TestAITextAttachmentNeverReplayed(t *testing.T) {
	model := &scriptedModel{turn: func(int, llm.Request) []llm.Event { return textTurn("ok") }}
	s, _ := assistantTestSession(t, model)
	const marker = "LOCAL_SYNTHETIC_DATA_5339"
	s.ai.attachments = []aiAttachment{{file: attach.File{Name: "local.txt", Kind: attach.KindText, Text: marker, Lines: 1}}}
	ask(s, "summarize", agent.ModeAsk)
	pumpUntil(t, s, "first response", func() bool { return s.ai.run == nil })
	if !strings.Contains(model.requests[0].Messages[0].Text, marker) {
		t.Fatal("missing first request data")
	}
	if strings.Contains(s.ai.history[0].Text, marker) {
		t.Fatal("attachment in live history")
	}
	id := s.ai.conv
	if id == 0 {
		t.Fatal("no conversation saved")
	}
	rows, err := s.ai.store.Messages(id)
	if err != nil || len(rows) == 0 {
		t.Fatal("fixture failed", err)
	}
	if strings.Contains(rows[0].Text, marker) {
		t.Error("saved user message contains text attachment body")
	}
	s.aiNewConversation()
	s.aiOpenConversation(id)
	ask(s, "continue", agent.ModeAsk)
	pumpUntil(t, s, "second response", func() bool { return s.ai.run == nil })
	model.mu.Lock()
	defer model.mu.Unlock()
	if len(model.requests) != 2 {
		t.Fatal("second response unavailable")
	}
	for _, msg := range model.requests[1].Messages {
		if strings.Contains(msg.Text, marker) {
			t.Error("reopened history re-sent text attachment to fake provider")
			break
		}
	}
}

func TestAIExistingAttachmentHistory(t *testing.T) {
	rows := appendAIHistoryRows(nil, []store.StoredMessage{
		{Role: "user", Text: "question" + attachedMarker + "file notes.txt (1 lines):]\nold body", ToolJSON: []byte(`{"attachments":[{"name":"notes.txt"}]}`)},
		{Role: "user", Text: "literal" + attachedMarker + "word]", ToolJSON: []byte(`{"attachments":[{"name":"notes.txt"}],"attachment_context_omitted":true}`)},
	})
	if rows[0].message.Text != "question" || rows[1].message.Text != "literal"+attachedMarker+"word]" {
		t.Fatal(rows)
	}
}
func TestAITextAttachmentOnlyFollowsSameRequest(t *testing.T) {
	model := &scriptedModel{turn: func(i int, _ llm.Request) []llm.Event {
		if i == 0 {
			return toolTurn(tools.NameRequestAgentMode, `{"reason":"inspect"}`)
		}
		return textTurn("ok")
	}}
	s, _ := assistantTestSession(t, model)
	s.ai.attachments = []aiAttachment{{file: attach.File{Name: "test.txt", Text: "first-only", Lines: 1}}}
	ask(s, "review", agent.ModeAsk)
	pumpUntil(t, s, "approval", func() bool { return s.ai.run == nil && len(s.ai.approvals) > 0 })
	s.aiAnswerApproval(true)
	pumpUntil(t, s, "retry", func() bool { return s.ai.run == nil })
	ask(s, "next", agent.ModeAgent)
	pumpUntil(t, s, "next", func() bool { return s.ai.run == nil })
	model.mu.Lock()
	defer model.mu.Unlock()
	if len(model.requests) != 3 || s.ai.pendingAttachment != nil {
		t.Fatal("unexpected retry state")
	}
	for i, r := range model.requests {
		if strings.Contains(r.Messages[0].Text, "first-only") != (i < 2) {
			t.Fatalf("wrong attachment lifetime in request %d", i)
		}
	}
}
