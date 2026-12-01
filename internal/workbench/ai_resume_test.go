// Copyright 2026 pshell contributors
// SPDX-License-Identifier: Apache-2.0

package workbench

import (
	"strings"
	"testing"

	"pshell/internal/ai/agent"
	"pshell/internal/ai/llm"
	"pshell/internal/ai/store"
	"pshell/internal/ai/tools"
)

func TestAIResumeShowsRecordedProgressAndRequiresFreshState(t *testing.T) {
	model := &scriptedModel{turn: func(_ int, _ llm.Request) []llm.Event { return textTurn("Ready to inspect.") }}
	state, _ := assistantTestSession(t, model)
	click := func(id, args string) store.StoredMessage {
		return toStored(llm.Message{Role: llm.RoleAssistant, ToolCalls: []llm.ToolCall{{ID: id, Name: tools.NameDesktopClick, Arguments: args}}})
	}
	result := func(id, evidence string) store.StoredMessage {
		return toStored(llm.Message{Role: llm.RoleTool, ToolCallID: id, Text: evidence})
	}
	id, err := state.ai.store.SaveTurn(0, "Connection settings", "Old desktop", []store.StoredMessage{
		{Role: string(llm.RoleUser), Text: "Open the connection information"},
		click("1", `{"session":"old-session-id","ref":"old-reference","expect_text":"Connection information"}`),
		result("1", `{"dispatched":true,"verification":"confirmed"}`),
		click("2", `{"session":"old-session-id","ref":"another-old-reference"}`),
		result("2", `{"dispatched":true,"verification":"unconfirmed"}`),
		click("3", `{"ref":"unusable"}`),
		result("3", `Error: stale target`),
	})
	if err != nil {
		t.Fatal(err)
	}
	state.aiOpenConversation(id)
	m := state.messages.AIPanel
	last := state.ai.items[len(state.ai.items)-1]
	if last.kind != aiLocalInfo || !strings.Contains(last.text, "Connection information") || !strings.Contains(last.text, m.StatusFailed) || !strings.Contains(last.text, m.ResumeCheckConnection) {
		t.Fatalf("unexpected resume summary: %+v", last)
	}
	if target := state.aiTarget(); target.ID != "" || state.ai.autoUpTo != nil || len(state.ai.approvals) != 0 {
		t.Fatalf("reopening the conversation restored a live target or approval: %+v", target)
	}
	ask(state, "Continue with the current connection", agent.ModeAsk)
	pumpUntil(t, state, "resumed request", func() bool { return state.ai.run == nil })
	if len(model.requests) != 1 || !strings.Contains(model.requests[0].System, "use the currently selected connection and re-read its state first") || state.ai.resumeHint != "" {
		t.Fatal("first resumed request did not use the resume instructions")
	}
	for _, msg := range state.ai.history {
		if msg.Text == last.text {
			t.Fatal("the local resume recap entered the model transcript")
		}
	}
}
