// Adapted for pshell from Motty 8b5c0b1 under the Apache License, Version 2.0.

package cli

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"pshell/internal/ai/gate"
	"pshell/internal/ai/llm"
	"pshell/internal/ai/store"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"
)

// TestCodexAppServerHelper is a fake `codex app-server` speaking the JSON-RPC
// subset the session client uses. It also answers `mcp list --json` for the
// foreign-server probe.
func TestCodexAppServerHelper(t *testing.T) {
	if os.Getenv("PSHELL_TEST_CODEX_APPSERVER") != "1" {
		return
	}
	i := slices.Index(os.Args, "--")
	rest := os.Args[i+1:]
	mode := rest[0]
	if slices.Contains(rest, "mcp") && slices.Contains(rest, "list") {
		if mode == "probe-hang" {
			if err := os.WriteFile(os.Getenv("PSHELL_CODEX_LOG"), []byte("probing"), 0600); err != nil {
				os.Exit(2)
			}
			time.Sleep(time.Minute)
		}
		fmt.Println("[]")
		os.Exit(0)
	}
	logLine := func(line string) {
		if path := os.Getenv("PSHELL_CODEX_LOG"); path != "" {
			if file, err := os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600); err == nil {
				_, _ = file.WriteString(line + "\n")
				_ = file.Close()
			}
		}
	}
	logLine("start:" + mode)
	out := json.NewEncoder(os.Stdout)
	send := func(v any) { _ = out.Encode(v) }
	notify := func(method string, params any) {
		send(map[string]any{"method": method, "params": params})
	}
	const threadID = "thread-1"
	turns := 0
	scanner := bufio.NewScanner(os.Stdin)
	scanner.Buffer(make([]byte, 64<<10), 1<<20)
	for scanner.Scan() {
		var msg struct {
			ID     json.RawMessage `json:"id"`
			Method string          `json:"method"`
			Params json.RawMessage `json:"params"`
		}
		if json.Unmarshal(scanner.Bytes(), &msg) != nil || len(msg.ID) == 0 || msg.Method == "" {
			continue
		}
		reply := func(result any) {
			send(map[string]any{"id": msg.ID, "result": result})
		}
		switch msg.Method {
		case "initialize":
			reply(map[string]any{"userAgent": "fake"})
		case "thread/start":
			logLine("thread")
			reply(map[string]any{"thread": map[string]any{"id": threadID}})
		case "turn/start":
			var params struct {
				Input []struct {
					Type string `json:"type"`
					Text string `json:"text"`
				} `json:"input"`
			}
			_ = json.Unmarshal(msg.Params, &params)
			var texts []string
			for _, in := range params.Input {
				if in.Type == "text" {
					texts = append(texts, in.Text)
				}
			}
			text := strings.Join(texts, "\n")
			logLine("turn:" + strconv.Quote(text))
			turns++
			turnID := fmt.Sprintf("turn-%d", turns)
			reply(map[string]any{"turn": map[string]any{"id": turnID}})
			if mode == "hang" {
				notify("item/agentMessage/delta", map[string]any{"threadId": threadID, "turnId": turnID, "itemId": "item-1", "delta": "started"})
				time.Sleep(time.Minute)
				continue
			}
			if mode == "fail" {
				notify("turn/completed", map[string]any{
					"threadId": threadID,
					"turn": map[string]any{
						"id": turnID, "status": "failed",
						"error": map[string]any{"message": "Not logged in PRIVATE_TOKEN"},
					},
				})
				continue
			}
			if turns == 1 {
				notify("item/agentMessage/delta", map[string]any{"threadId": threadID, "turnId": turnID, "itemId": "item-1", "delta": "hel"})
				notify("item/agentMessage/delta", map[string]any{"threadId": threadID, "turnId": turnID, "itemId": "item-1", "delta": "lo"})
				notify("item/completed", map[string]any{"threadId": threadID, "turnId": turnID, "item": map[string]any{"type": "agent_message", "id": "item-1", "text": "hello"}})
				notify("item/reasoning/summaryTextDelta", map[string]any{"threadId": threadID, "turnId": turnID, "itemId": "item-2", "delta": "think "})
				notify("item/completed", map[string]any{"threadId": threadID, "turnId": turnID, "item": map[string]any{"type": "reasoning", "id": "item-2", "summary": []string{"think done"}}})
				notify("thread/tokenUsage/updated", map[string]any{"threadId": threadID, "turnId": turnID, "tokenUsage": map[string]any{"total": map[string]any{"inputTokens": 10, "outputTokens": 3, "cachedInputTokens": 2}}})
			} else {
				notify("item/agentMessage/delta", map[string]any{"threadId": threadID, "turnId": turnID, "itemId": "item-3", "delta": "sec"})
				notify("item/agentMessage/delta", map[string]any{"threadId": threadID, "turnId": turnID, "itemId": "item-3", "delta": "ond"})
				notify("thread/tokenUsage/updated", map[string]any{"threadId": threadID, "turnId": turnID, "tokenUsage": map[string]any{"total": map[string]any{"inputTokens": 25, "outputTokens": 8, "cachedInputTokens": 5}}})
			}
			notify("turn/completed", map[string]any{"threadId": threadID, "turn": map[string]any{"id": turnID, "status": "completed"}})
		default:
			send(map[string]any{"id": msg.ID, "error": map[string]any{"code": -32601, "message": "unknown method"}})
		}
	}
	os.Exit(0)
}

func codexHelperCommand(t *testing.T, mode, logPath string) command {
	t.Helper()
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	return command{
		program: exe, version: "test",
		args: []string{"-test.run=^TestCodexAppServerHelper$", "--", mode},
		env:  []string{"PSHELL_TEST_CODEX_APPSERVER=1", "PSHELL_CODEX_LOG=" + logPath},
	}
}

func countCodexLog(lines []string, want string) int {
	n := 0
	for _, line := range lines {
		if line == want {
			n++
		}
	}
	return n
}

func readCodexLog(t *testing.T, path string) []string {
	t.Helper()
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil
	}
	return strings.Split(strings.TrimSpace(string(raw)), "\n")
}

func TestCodexSessionStreamsReusesAndResetsOnHistoryChange(t *testing.T) {
	logPath := t.TempDir() + "/codex.log"
	base := codexHelperCommand(t, "stream", logPath)
	sid := "conv-" + t.Name()
	key := "fake-codex\x00" + sid
	t.Cleanup(func() {
		if s := codexLookup(key); s != nil {
			s.close()
		}
	})
	tools := []llm.ToolSpec{{Name: "list_sessions", Description: "list", Schema: json.RawMessage(`{"type":"object"}`)}}
	call := func(context.Context, llm.ToolCall) gate.Result { return gate.Result{} }
	run := func(req llm.Request) []llm.Event {
		t.Helper()
		var events []llm.Event
		err := serveCodexSession(t.Context(), store.KindCodexCLI, "fake-codex", base, req, call, func(e llm.Event) { events = append(events, e) })
		if err != nil {
			t.Fatal(err)
		}
		return events
	}
	join := func(events []llm.Event, kind llm.EventKind) string {
		var b strings.Builder
		for _, e := range events {
			if e.Kind == kind {
				b.WriteString(e.Text)
			}
		}
		return b.String()
	}
	doneUsage := func(events []llm.Event) llm.Usage {
		for _, e := range events {
			if e.Kind == llm.EventDone {
				return e.Usage
			}
		}
		t.Fatal("no EventDone")
		return llm.Usage{}
	}
	first := llm.Request{
		Model: "default", System: "sys", SessionID: sid, Tools: tools,
		Messages: []llm.Message{{Role: llm.RoleUser, Text: "first"}},
	}
	events := run(first)
	if got := join(events, llm.EventText); got != "hello" {
		t.Fatalf("first text = %q", got)
	}
	if got := join(events, llm.EventReasoning); got != "think done" {
		t.Fatalf("first reasoning = %q", got)
	}
	if u := doneUsage(events); u.InputTokens != 10 || u.OutputTokens != 3 || u.CacheReadTokens != 2 {
		t.Fatalf("first usage = %+v", u)
	}
	lines := readCodexLog(t, logPath)
	if countCodexLog(lines, "thread") != 1 {
		t.Fatalf("log after first = %v", lines)
	}
	if last := lines[len(lines)-1]; !strings.HasPrefix(last, "turn:") || !strings.Contains(last, "sys") || !strings.Contains(last, "first") {
		t.Fatalf("first prompt = %q", last)
	}

	second := first
	second.Messages = []llm.Message{
		{Role: llm.RoleUser, Text: "first"},
		{Role: llm.RoleAssistant, Text: "hello"},
		{Role: llm.RoleUser, Text: "second"},
	}
	events = run(second)
	if got := join(events, llm.EventText); got != "second" {
		t.Fatalf("second text = %q", got)
	}
	if u := doneUsage(events); u.InputTokens != 15 || u.OutputTokens != 5 || u.CacheReadTokens != 3 {
		t.Fatalf("second usage = %+v", u)
	}
	lines = readCodexLog(t, logPath)
	if countCodexLog(lines, "thread") != 1 {
		t.Fatalf("continuation opened a new thread: %v", lines)
	}
	if last := lines[len(lines)-1]; last != `turn:"second"` {
		t.Fatalf("continuation prompt = %q, want just the new question", last)
	}

	// An edited conversation is not the thread's history: it starts a fresh
	// thread and sends the whole conversation again.
	edited := first
	edited.Messages = []llm.Message{{Role: llm.RoleUser, Text: "edited"}}
	events = run(edited)
	if got := join(events, llm.EventText); got != "hello" {
		t.Fatalf("edited text = %q", got)
	}
	lines = readCodexLog(t, logPath)
	if countCodexLog(lines, "thread") != 2 {
		t.Fatalf("edited history reused the thread: %v", lines)
	}
	if last := lines[len(lines)-1]; !strings.Contains(last, "edited") || !strings.Contains(last, "sys") {
		t.Fatalf("fresh prompt after edit = %q", last)
	}
}

func TestCodexSessionFailureIsClassifiedAndDiscarded(t *testing.T) {
	logPath := t.TempDir() + "/codex.log"
	base := codexHelperCommand(t, "fail", logPath)
	sid := "fail-" + t.Name()
	key := "fake-codex\x00" + sid
	req := llm.Request{SessionID: sid, Messages: []llm.Message{{Role: llm.RoleUser, Text: "hi"}}}
	err := serveCodexSession(t.Context(), store.KindCodexCLI, "fake-codex", base, req,
		func(context.Context, llm.ToolCall) gate.Result { return gate.Result{} }, func(llm.Event) {})
	if err == nil || err.Error() != "cli: login_required" {
		t.Fatalf("err = %v", err)
	}
	if strings.Contains(err.Error(), "PRIVATE_TOKEN") {
		t.Fatal("raw provider output leaked")
	}
	if s := codexLookup(key); s != nil {
		t.Fatal("failed session stayed cached")
	}
}

func TestCodexSessionCancellationEndsPromptly(t *testing.T) {
	logPath := t.TempDir() + "/codex.log"
	base := codexHelperCommand(t, "hang", logPath)
	sid := "hang-" + t.Name()
	key := "fake-codex\x00" + sid
	// Start the cancellation clock only once the app server is streaming.
	// Under -race the helper's MCP probe alone may take over a second.
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()
	req := llm.Request{SessionID: sid, Messages: []llm.Message{{Role: llm.RoleUser, Text: "hi"}}}
	var started time.Time
	err := serveCodexSession(ctx, store.KindCodexCLI, "fake-codex", base, req,
		func(context.Context, llm.ToolCall) gate.Result { return gate.Result{} }, func(e llm.Event) {
			if e.Kind == llm.EventText && e.Text == "started" {
				started = time.Now()
				cancel()
			}
		})
	if started.IsZero() || !errors.Is(err, context.Canceled) {
		t.Fatalf("stream did not cancel: %v", err)
	}
	if elapsed := time.Since(started); elapsed > 5*time.Second {
		t.Fatalf("cancellation took %v", elapsed)
	}
	if s := codexLookup(key); s != nil {
		t.Fatal("canceled session stayed cached")
	}
}

func TestCodexSessionEvictionIsProfileScoped(t *testing.T) {
	a, b := t.TempDir(), t.TempDir()
	var workers []*codexSession
	for _, home := range []string{a, b} {
		k := home + "\x00codex\x00same"
		w := &codexSession{key: k, closedCh: make(chan struct{})}
		if !codexInstall(k, w) {
			t.Fatal("busy")
		}
		workers = append(workers, w)
		t.Cleanup(w.close)
	}
	CloseCodexSessions(a)
	if codexLookup(workers[0].key) != nil || codexLookup(workers[1].key) != workers[1] {
		t.Fatal("profile isolation")
	}
	select {
	case <-workers[0].closedCh:
	case <-time.After(2 * time.Second):
		t.Fatal("worker still open")
	}
}

func TestCodexSessionRemovesAttachmentsAndRejectsEditedImages(t *testing.T) {
	req := imageConversation()
	req.Messages = req.Messages[:1]
	req.SessionID = t.Name()
	key := "fixture\x00" + req.SessionID
	defer CloseCodexSessions("fixture")
	cmd := codexHelperCommand(t, "stream", t.TempDir()+"/log")
	if err := serveCodexSession(t.Context(), store.KindCodexCLI, "fixture", cmd, req, nil, func(llm.Event) {}); err != nil {
		t.Fatal(err)
	}
	s := codexLookup(key)
	if s == nil {
		t.Fatal("missing session")
	}
	contents, err := os.ReadDir(s.dir)
	if err != nil || len(contents) != 0 {
		t.Fatalf("turn left files: %v %v", contents, err)
	}
	msgs := imageConversation().Messages
	if _, ok := codexContinuable(s.lastReq, msgs); !ok {
		t.Fatal("same image rejected")
	}
	msgs[0].Images[0].Data = append(slices.Clone(testPNG), 0)
	if _, ok := codexContinuable(s.lastReq, msgs); ok {
		t.Fatal("stale attachment reused")
	}
}

func TestCodexSessionCancellationDuringProbe(t *testing.T) {
	logPath := t.TempDir() + "/started"
	cmd := codexHelperCommand(t, "probe-hang", logPath)
	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
	defer cancel()
	done := make(chan error, 1)
	go func() {
		_, err := newCodexSession(ctx, store.KindCodexCLI, cmd, llm.Request{}, codexSetup{}, "")
		done <- err
	}()
	limit := time.After(20 * time.Second)
	tick := time.NewTicker(10 * time.Millisecond)
	defer tick.Stop()
	for {
		select {
		case <-tick.C:
			if _, err := os.Stat(logPath); err == nil {
				cancel()
				tick.Stop()
			}
		case err := <-done:
			if !errors.Is(err, context.Canceled) {
				t.Fatalf("canceled probe returned %v", err)
			}
			return
		case <-limit:
			t.Fatal("probe did not stop")
		}
	}
}
