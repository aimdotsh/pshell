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

func TestSkillPathImportsIntoTheProfileAndKeepsTheTask(t *testing.T) {
	model := &scriptedModel{turn: func(_ int, _ llm.Request) []llm.Event { return textTurn("Done.") }}
	state, _ := assistantTestSession(t, model)
	source := filepath.Join(t.TempDir(), "shared skills", "wechat")
	if err := os.MkdirAll(source, 0o700); err != nil {
		t.Fatal(err)
	}
	const instructions = "Verify the draft before taking action."
	if err := os.WriteFile(filepath.Join(source, "SKILL.md"), []byte(instructions), 0o600); err != nil {
		t.Fatal(err)
	}
	state.ai.input.Insert(`/skill "` + source + string(filepath.Separator) + `"`)
	if !state.aiSend() || state.ai.skillName != "wechat" || len(model.requests) != 0 {
		t.Fatalf("import a folder without calling the provider: skill=%q, notice=%q", state.ai.skillName, state.ai.notice)
	}
	if body, err := skills.Load(filepath.Dir(state.options.StatePath), "wechat"); err != nil || body != instructions {
		t.Fatalf("installed Skill = %q, %v", body, err)
	}
	const question = "检查草稿"
	ask(state, `/skill "`+filepath.Join(source, "SKILL.md")+`" `+question, agent.ModeAsk)
	pumpUntil(t, state, "the Skill request", func() bool { return state.ai.run == nil })
	if len(model.requests) != 1 || !strings.Contains(model.requests[0].System, instructions) {
		t.Fatal("the installed Skill did not reach the model")
	}
	if got := model.requests[0].Messages[0].Text; got != question {
		t.Fatalf("task sent to the model = %q, want %q", got, question)
	}
	if state.ai.skillName != "wechat" {
		t.Fatalf("the selected name was not normalized: %q", state.ai.skillName)
	}
}

func TestLocalSkillSelectionPersistsWithoutSendingAnotherMessage(t *testing.T) {
	model := &scriptedModel{turn: func(_ int, _ llm.Request) []llm.Event { return textTurn("Done.") }}
	state, _ := assistantTestSession(t, model)
	dir, err := skills.Folder(filepath.Dir(state.options.StatePath))
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"first", "second"} {
		path := filepath.Join(dir, name)
		if err := os.Mkdir(path, 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(path, "SKILL.md"), []byte("Verify the result."), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	ask(state, "/skill first Inspect the fixture", agent.ModeAsk)
	pumpUntil(t, state, "saved Skill request", func() bool { return state.ai.run == nil })
	id := state.ai.conv
	if id == 0 {
		t.Fatal("conversation was not saved")
	}
	for _, change := range []struct{ command, want string }{
		{"/skill second", "second"},
		{"/skills off", ""},
	} {
		ask(state, change.command, agent.ModeAsk)
		state.aiNewConversation()
		state.aiOpenConversation(id)
		if state.ai.skillName != change.want {
			t.Fatalf("after %s, restored %q, want %q", change.command, state.ai.skillName, change.want)
		}
	}
	stored, err := state.ai.store.Messages(id)
	if err != nil {
		t.Fatal(err)
	}
	if len(stored) != 2 || len(state.ai.history) != 2 || len(model.requests) != 1 {
		t.Fatalf("local selection touched the transcript or provider: stored=%d history=%d calls=%d", len(stored), len(state.ai.history), len(model.requests))
	}
	rows := appendAIHistoryRows(nil, stored)
	if saved := rows[0].metadata.Skill; saved == nil || *saved != "first" {
		t.Fatal("the original turn's Skill was replaced")
	}
}
