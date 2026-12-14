// Copyright 2026 pshell contributors
// SPDX-License-Identifier: Apache-2.0

package workbench

import (
	"pshell/internal/ai/agent"
	"pshell/internal/ai/llm"
	"testing"
)

func TestHostPrivacyOverridesRecording(t *testing.T) {
	model := &scriptedModel{turn: func(int, llm.Request) []llm.Event { return textTurn("private reply") }}
	s, _ := assistantTestSession(t, model)
	session := &s.sessions[0]
	session.host.NoAIHistory = true
	session.host.NoSSHLog = true
	session.host.AutoSSHLog = true
	s.startSSHOutputLog(session, false)
	if s.toggleSSHOutputLog(session) || session.term.sshLog != nil {
		t.Fatal("log enabled on private host")
	}
	ask(s, "private question", agent.ModeAsk)
	pumpUntil(t, s, "answer", func() bool { return s.ai.run == nil })
	if !s.ai.privateHistory || len(model.requests) != 1 {
		t.Fatal("private request did not run")
	}
	session.host.NoAIHistory = false
	ask(s, "follow up", agent.ModeAsk)
	pumpUntil(t, s, "answer", func() bool { return s.ai.run == nil })
	rows, err := s.ai.store.Conversations("", 10)
	if err != nil || len(rows) != 0 {
		t.Fatalf("private chat persisted %v %v", rows, err)
	}
	s.aiNewConversation()
	ask(s, "public question", agent.ModeAsk)
	pumpUntil(t, s, "answer", func() bool { return s.ai.run == nil })
	if s.ai.conv == 0 || s.ai.privateHistory {
		t.Fatal("privacy persisted into unrelated chat")
	}
}

func TestHostPrivacyRoundTrip(t *testing.T) {
	for _, proto := range []hostProtocol{protocolSSH, protocolRDP, protocolVNC} {
		h := Host{Protocol: proto, NoAIHistory: true, NoSSHLog: proto == protocolSSH}
		var e hostEditor
		e.load(h)
		saved := e.host(1).transport()
		var back Host
		if !back.applyTransport(saved) || !back.NoAIHistory || back.NoSSHLog != h.NoSSHLog {
			t.Fatalf("lost settings for %v", proto)
		}
		changed := saved
		changed.NoAIHistory = false
		if sameSavedHost(savedHost{savedTransport: saved}, savedHost{savedTransport: changed}) {
			t.Fatal("host change would be skipped")
		}
	}
}

func TestHostPrivacySecondaryTargetPreventsAppend(t *testing.T) {
	s := targetTestWorld(t, quietModel{"ok"})
	first, second := s.sessions[0].ID, s.sessions[1].ID
	s.aiSetSelected([]uint32{first})
	ask(s, "ordinary", agent.ModeAgent)
	pumpUntil(t, s, "first response", func() bool { return s.ai.run == nil })
	id := s.ai.conv
	prev, err := s.ai.store.Messages(id)
	if err != nil || len(prev) == 0 {
		t.Fatal("missing baseline", err)
	}
	s.sessions[1].host.NoAIHistory = true
	s.aiSetSelected([]uint32{first, second})
	ask(s, "private", agent.ModeAgent)
	pumpUntil(t, s, "second response", func() bool { return s.ai.run == nil })
	rows, err := s.ai.store.Messages(id)
	if err != nil || !s.ai.privateHistory || len(rows) != len(prev) {
		t.Fatal("appended a private turn", err)
	}
}
