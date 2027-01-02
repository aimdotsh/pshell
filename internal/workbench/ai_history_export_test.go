package workbench

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/vivaui/viva/app"
	"pshell/internal/ai/llm"
	"pshell/internal/ai/store"
)

func TestAIHistoryExportProjection(t *testing.T) {
	answer := "code\n\x60\x60\x60\x60\nend"
	rows := []store.StoredMessage{
		{Role: "system", Text: "secret"},
		{Role: "user", Text: "问" + attachedMarker + "file secret]"},
		{Role: "user", Text: "Q2" + notesReferenceMarker + "secret"},
		{Role: "user", Text: "Q3\n\n[Terminal of secret]"},
		{Role: "assistant", Text: answer, Reasoning: "secret", ToolJSON: []byte(`{"calls":[{"id":"secret","name":"terminal","arguments":"secret"}]}`)},
		{Role: "tool", Text: "secret"},
		{Role: "assistant", ToolJSON: []byte(`{"calls":[{"name":"secret"}]}`)},
	}
	got := aiExportMessages(rows)
	want := []aiExportMessage{{"user", "问"}, {"user", "Q2"}, {"user", "Q3"}, {"assistant", answer}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("projection: %+v", got)
	}
	for _, ext := range []string{"md", "json"} {
		data, err := encodeAIHistory(got, ext)
		if err != nil || strings.Contains(string(data), "secret") {
			t.Fatalf("%s: %s %v", ext, data, err)
		}
		if ext == "json" {
			var decoded []aiExportMessage
			if json.Unmarshal(data, &decoded) != nil || !reflect.DeepEqual(decoded, want) {
				t.Fatal(string(data))
			}
		} else if fence := strings.Repeat("\x60", 5); !strings.Contains(string(data), fence+"text\n"+answer+"\n"+fence+"\n") {
			t.Fatal(string(data))
		}
	}
}

func TestAIHistoryExportSave(t *testing.T) {
	path := filepath.Join(t.TempDir(), "chat")
	opts := testOptions(t)
	cancel := true
	var ext string
	opts.SaveFile = func(o app.SaveFileOptions) (string, error) {
		ext = o.DefaultExtension
		if cancel {
			return path, app.ErrCanceled
		}
		return path, nil
	}
	s := newTestState(t, opts)
	db, err := s.aiStore()
	if err != nil {
		t.Fatal(err)
	}
	c, err := db.CreateConversation("secret", "")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = db.AppendMessage(c.ID, store.StoredMessage{Role: "user", Text: "saved"}); err != nil {
		t.Fatal(err)
	}
	s.Click(hitAIToggle)
	clickAIPanelPage(t, s, hitAIHistory)
	s.ai.privateHistory = true
	s.ai.history = []llm.Message{{Role: llm.RoleUser, Text: "secret"}}
	open := func() {
		s.Click(hitAIHistoryExport.At(0))
		if s.modal != modalForm || s.form.description == "" {
			t.Fatal("expected warning")
		}
	}
	open()
	s.Click(hitFormSubmit)
	if _, err = os.Stat(path); !errors.Is(err, os.ErrNotExist) || ext != "md" {
		t.Fatalf("cancel: %v %q", err, ext)
	}
	cancel = false
	open()
	s.Click(hitFormBack)
	original, err := os.ReadFile(path)
	if err != nil || ext != "json" || !json.Valid(original) || strings.Contains(string(original), "secret") || !strings.Contains(string(original), "saved") {
		t.Fatalf("JSON: %s %v", original, err)
	}
	if !errors.Is(writeAIExport(path, []byte("unexpected"), nil), os.ErrExist) {
		t.Fatal("unapproved replacement")
	}
	for _, confirm := range []bool{false, true} {
		open()
		s.Click(hitFormSubmit)
		if s.modal != modalForm || s.form.title != s.messages.AIPanel.HistoryOverwrite {
			t.Fatal("missing overwrite confirmation")
		}
		if confirm {
			s.Click(hitFormSubmit)
		} else {
			s.Click(hitFormCancel)
		}
		data, err := os.ReadFile(path)
		if err != nil || (!confirm && string(data) != string(original)) || (confirm && !strings.HasPrefix(string(data), "## user")) {
			t.Fatalf("confirm=%v: %s %v", confirm, data, err)
		}
	}
}
