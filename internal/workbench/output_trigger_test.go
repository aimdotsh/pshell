package workbench

import (
	"pshell/internal/highlight"
	"strings"
	"testing"
	"time"
)

func TestOutputTriggerScopedSplitAndRateLimited(t *testing.T) {
	w := newNotifyWorld(t)
	s := newTestState(t, w.options)
	shell := w.session(t, s)
	s.highlighting.rules = []highlightRule{{Notify: true, HostID: "another", Pattern: "ORA-[0-9]+", Regex: true, Color: highlight.Red}}
	s.recompileHighlights()
	shell.say("ORA-1\r\n")
	s.Wake()
	if len(w.shown) != 0 {
		t.Fatal("unexpected host")
	}
	s.highlighting.rules[0].HostID = s.sessions[0].host.CatalogID
	s.recompileHighlights()
	shell.say("\x1b[31mOR")
	s.Wake()
	shell.say("A-12345 secret\x1b[0m\r\n")
	s.Wake()
	w.clock += 2 * time.Second
	shell.say("ORA-2\n")
	s.Wake()
	if len(w.shown) != 1 || strings.Contains(w.shown[0].Body, "secret") {
		t.Fatalf("notifications %v", w.shown)
	}
	w.clock += 10 * time.Second
	shell.say("ora-3\n")
	s.Wake()
	if len(w.shown) != 2 {
		t.Fatal("trigger did not rearm")
	}
}
