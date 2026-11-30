package workbench

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"pshell/internal/ai/agent"
	"pshell/internal/ai/llm"
	"pshell/internal/ai/skills"
	"pshell/internal/ai/tools"
)

func TestSkillSelectionSurvivesFollowUpsAndAskEscalation(t *testing.T) {
	model := &scriptedModel{turn: func(index int, _ llm.Request) []llm.Event {
		if index == 0 {
			return toolTurn(tools.NameRequestAgentMode, `{"reason":"The user requested a check.","command":"Inspect service status"}`)
		}
		return textTurn("Service status checked.")
	}}
	state, _ := assistantTestSession(t, model)
	dir, err := skills.Folder(filepath.Dir(state.options.StatePath))
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "service-check", "SKILL.md")
	if err := os.Mkdir(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	const original = "Check the service and record the outcome."
	const updated = "Check the queue before recording the outcome."
	if err := os.WriteFile(path, []byte(original), 0o600); err != nil {
		t.Fatal(err)
	}
	await := func() {
		pumpUntil(t, state, "skill request", func() bool { return state.ai.run == nil })
	}
	ask(state, "/skills", agent.ModeAsk)
	if len(model.requests) != 0 || len(state.ai.items) == 0 || !strings.Contains(state.ai.items[0].text, "service-check") {
		t.Fatal("listing skills must be local and show the installed name")
	}
	ask(state, "/skill service-check Inspect this host", agent.ModeAsk)
	await()
	if len(state.ai.approvals) != 1 || !state.ai.approvals[0].escalation {
		t.Fatal("selecting a skill should preserve Ask-mode approval")
	}
	if err := os.WriteFile(path, []byte(updated), 0o600); err != nil {
		t.Fatal(err)
	}
	state.aiAnswerApproval(true)
	await()
	ask(state, "Check it again", agent.ModeAgent)
	await()
	state.aiOpenConversation(state.ai.conv)
	if state.ai.skillName != "service-check" {
		t.Fatalf("restored skill = %q", state.ai.skillName)
	}
	ask(state, "/skills off", agent.ModeAgent)
	ask(state, "Normal question", agent.ModeAgent)
	await()
	if len(model.requests) != 4 {
		t.Fatalf("got %d requests, want 4", len(model.requests))
	}
	for i, want := range []string{original, original, updated} {
		if !strings.Contains(model.requests[i].System, want) {
			t.Fatalf("request %d did not include %q", i, want)
		}
	}
	if strings.Contains(model.requests[3].System, "the local Skill") {
		t.Fatal("disabled skill was sent to the model")
	}
	for _, message := range state.ai.history {
		if strings.Contains(message.Text, original) || strings.Contains(message.Text, updated) || strings.Contains(message.Text, "/skill") {
			t.Fatalf("skill instructions leaked into history: %q", message.Text)
		}
	}
}
