package workbench

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/vivaui/viva/gfx"
	"pshell/internal/ai/store"
)

func TestAIHistorySearchOrderAndOpen(t *testing.T) {
	s, _ := panelState(t, nil)
	withModel(t, s)
	db, err := s.aiStore()
	if err != nil {
		t.Fatal(err)
	}
	id, err := db.SaveTurn(0, "older", "", []store.StoredMessage{{Role: "assistant", Text: "**故障** ÉCOLE 100%_ 中"}})
	if err != nil {
		t.Fatal(err)
	}
	for range aiMaxHistory {
		if _, err := db.CreateConversation("new 100xx", ""); err != nil {
			t.Fatal(err)
		}
	}
	for q, want := range map[string]int{"故障": 1, "école": 0, "École": 1, "%": 1, "_": 1, "new": aiMaxHistory} {
		rows, err := db.ConversationsContext(context.Background(), q, aiMaxHistory)
		if err != nil || len(rows) != want || want == 1 && rows[0].ID != id {
			t.Fatalf("%q: %v %v", q, rows, err)
		}
	}
	s.ai.open = true
	queued := make(chan func(), 4)
	s.post = func(fn func()) { queued <- fn }
	next := func() func() {
		t.Helper()
		select {
		case fn := <-queued:
			return fn
		case <-time.After(5 * time.Second):
			t.Fatal("no history callback")
			return nil
		}
	}
	size := gfx.Size{Width: 1300, Height: 750}
	s.Resize(size)
	s.toggleAIHistory()
	old := next()
	s.aiPanelEditor(hitAISearchField).Insert("故障")
	paintAt(s, size)
	next()()
	old()
	if len(s.ai.conversations) != 1 || s.ai.conversations[0].ID != id {
		t.Fatal("old result replaced search")
	}
	s.aiReadHistory(id)
	next()()
	paintAt(s, size)
	h := &s.ai.panel.search
	if !h.find || len(h.matches) != 1 || h.highlight().span.Focus != len("故障") {
		t.Fatalf("opened query %q matches %v", h.query, h.matches)
	}
}

func TestAIStreamingFind(t *testing.T) {
	s, _ := panelState(t, nil)
	withModel(t, s)
	s.ai.open = true
	size := gfx.Size{Width: 1300, Height: 750}
	s.Resize(size)
	s.ai.items = []aiItem{{kind: aiUser, text: "Écho"}, {kind: aiAssistant, text: strings.Repeat("line\n\n", 100) + "écho Éc"}}
	s.beginAIFind("ÉCHO")
	h := &s.ai.panel.search
	paintAt(s, size)
	if len(h.matches) != 1 {
		t.Fatal(h.matches)
	}
	s.ai.items[1].text += "ho"
	paintAt(s, size)
	if len(h.matches) != 2 || h.current != 0 {
		t.Fatal(h.matches)
	}
	clickAIPanelPageAt(t, s, size, hitAIPrev)
	for range 3 {
		paintAt(s, size)
	}
	if h.current != 1 || h.reveal || s.ai.panel.messageScroll.Offset <= 0 {
		t.Fatalf("navigation %v reveal %v scroll %v", h.current, h.reveal, s.ai.panel.messageScroll.Offset)
	}
	clickAIPanelPageAt(t, s, size, hitAINext)
	paintAt(s, size)
	if h.current != 0 {
		t.Fatal("did not wrap")
	}
}

func TestAIWindowCancelsSearch(t *testing.T) {
	s, _ := panelState(t, nil)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	s.ai.panel.search.cancel = cancel
	s.Close()
	if ctx.Err() == nil {
		t.Fatal("search still running after close")
	}
}
