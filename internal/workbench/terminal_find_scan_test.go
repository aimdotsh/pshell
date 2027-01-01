// Derived from Motty 0.5.18 (internal/workbench/terminal_find.go), Copyright 2026 Motty contributors.
// Modified for pshell in 2026 under the Apache License, Version 2.0.

package workbench

import (
	"pshell/internal/i18n"
	"pshell/internal/term"
	"strings"
	"testing"
	"time"
)

func TestTerminalFindLongHistoryReplacesPendingQuery(t *testing.T) {
	term := newTerminalWithScrollback(100, 40, 10000)
	term.screen.Write([]byte("tail\r\n" + strings.Repeat("before stream\r\n", 9000) + "after tail"))
	m := i18n.For(i18n.English)
	f := &term.find
	f.open = true
	f.setQuery("before")
	f.refresh(term, m, false)
	f.refreshIfChanged(term, m, time.Second)
	f.setQuery("tail")
	f.refresh(term, m, false)
	if !f.scanning || len(f.matches) != 1 || f.matches[0].Start.Line != 9001 {
		t.Fatalf("preview %v", f.matches)
	}
	for i := 0; f.scanning && i < 100; i++ {
		f.refreshIfChanged(term, m, time.Second)
	}
	if f.scanning || f.pending || len(f.matches) != 2 || f.active < 0 {
		t.Fatalf("result %v", f.matches)
	}
	f.setQuery("before")
	f.refresh(term, m, false)
	term.screen.Write([]byte(" before"))
	f.move(term, m, 1)
	if f.scanning || !f.truncated {
		t.Fatal("navigation did not complete current query")
	}
	f.refresh(term, m, false)
	f.close()
	if f.scanning || f.pending {
		t.Fatal("closed bar still scanning")
	}
}

func TestTerminalFindSelectionPreviewAndInvalidation(t *testing.T) {
	state, session, _ := selectionState()
	live := newTerminalWithScrollback(20, 5, 3000)
	session.term = live
	live.screen.Write([]byte(strings.Repeat("line\r\n", 2500) + "hit hit\r\nhit hit"))
	f := &live.find
	f.open = true
	f.setQuery("hit")
	live.selection.selectRange(term.Point{Line: live.screen.RetainedLine(2500), Column: 4}, term.Point{Line: live.screen.RetainedLine(2501), Column: 2})
	state.clickTerminalFind(hitTerminalFindSelection)
	if !f.inSelection || f.query != "hit" || !f.scanning || len(f.matches) != 2 {
		t.Fatalf("preview %v", f.matches)
	}
	f.refreshIfChanged(live, state.messages, time.Second)
	if f.scanning || len(f.matches) != 2 {
		t.Fatalf("result %v", f.matches)
	}
	live.selection.clear()
	f.refreshIfChanged(live, state.messages, time.Second)
	if f.inSelection || len(f.matches) != 4 {
		t.Fatal("clear did not restore full preview")
	}
	live.selection.selectRange(term.Point{Line: 1}, term.Point{Line: 2})
	state.clickTerminalFind(hitTerminalFindSelection)
	if !f.inSelection {
		t.Fatal("scope not enabled")
	}
	live.write([]byte(strings.Repeat("output\r\n", 600)))
	f.refreshIfChanged(live, state.messages, time.Second)
	if f.inSelection {
		t.Fatal("evicted selection still limits search")
	}
}
