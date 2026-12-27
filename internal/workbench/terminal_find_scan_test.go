package workbench

import (
	"pshell/internal/i18n"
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
