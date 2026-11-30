package workbench

import (
	"strconv"
	"testing"
	"time"

	"pshell/internal/ai/store"
)

func TestAIHistoryLoadsMultiplePagesAndDiscardsAnOldSelection(t *testing.T) {
	state := newTestState(t, freshOptions(t))
	db, err := state.aiStore()
	if err != nil {
		t.Fatal(err)
	}
	messages := make([]store.StoredMessage, aiHistoryPageSize+3)
	for i := range messages {
		messages[i] = store.StoredMessage{Role: "assistant", Text: strconv.Itoa(i)}
	}
	id, err := db.SaveTurn(0, "saved answer", "", messages)
	if err != nil {
		t.Fatal(err)
	}
	posts := make(chan func(), 4)
	state.SetPost(func(callback func()) { posts <- callback })
	post := func() func() {
		t.Helper()
		select {
		case callback := <-posts:
			return callback
		case <-time.After(5 * time.Second):
			t.Fatal("the history reader did not post a result")
			return nil
		}
	}
	state.aiReadHistory(id)
	stale := post()
	state.aiNewConversation()
	stale()
	if state.ai.conv != 0 || len(state.ai.history) != 0 {
		t.Fatal("an older request replaced the new conversation")
	}
	state.aiReadHistory(id)
	post()()
	if state.ai.conv != id || len(state.ai.history) != len(messages) {
		t.Fatalf("loaded conversation %d with %d messages", state.ai.conv, len(state.ai.history))
	}
	for i, message := range state.ai.history {
		if message.Text != messages[i].Text {
			t.Fatalf("message %d = %q, want %q", i, message.Text, messages[i].Text)
		}
	}
}
