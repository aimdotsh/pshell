// Copyright 2026 pshell contributors
// SPDX-License-Identifier: Apache-2.0

package workbench

import (
	"fmt"
	"pshell/internal/ai/gate"
	"pshell/internal/ai/llm"
	"pshell/internal/ai/store"
	"strings"
	"testing"
	"unicode/utf8"
)

func TestAIHistoryLongTargetLabels(t *testing.T) {
	model := &scriptedModel{turn: func(int, llm.Request) []llm.Event { return textTurn("ok") }}
	s, _ := assistantTestSession(t, model)
	var targets []gate.SessionInfo
	for i := 1; i <= 6; i++ {
		targets = append(targets, gate.SessionInfo{ID: fmt.Sprint(i), Title: fmt.Sprintf("生产数据库集群华东地区只读节点%02d", i)})
	}
	if len(targets) > maxAITargets {
		t.Fatal("too many test selections")
	}
	finished := false
	if !s.aiPersist([]llm.Message{{Role: llm.RoleUser, Text: "check"}}, targets[0], targets[1:], "", nil, func(*State) { finished = true }) {
		t.Fatal("save did not start")
	}
	pumpUntil(t, s, "save completed", func() bool { return finished })
	if s.ai.conv == 0 {
		t.Errorf("first save rejected, selected titles %d bytes, notice=%s", len(s.aiConversationTargetLabel(targets[0], targets[1:]...)), s.ai.notice)
	}

	list, err := s.ai.store.Conversations("", 10)
	if err != nil || len(list) != 1 || !strings.HasSuffix(list[0].SessionLabel, " +1") {
		t.Fatalf("list=%+v err=%v", list, err)
	}
	rows, err := s.ai.store.Messages(s.ai.conv)
	if err != nil || len(rows) != 1 || !strings.Contains(string(rows[0].ToolJSON), targets[5].Title) {
		t.Fatalf("missing full metadata: %v", err)
	}
}
func TestAIHistoryLabelByteBoundary(t *testing.T) {
	for _, n := range []int{255, 256, 257, 600} {
		target := gate.SessionInfo{Title: strings.Repeat("界", n/3) + strings.Repeat("a", n%3)}
		got := aiHistoryLabel(target, nil)
		if !utf8.ValidString(got) || len(got) > store.MaxTitleBytes || (n <= 256 && got != target.Title) {
			t.Fatalf("length %d: %q", n, got)
		}
	}
}
