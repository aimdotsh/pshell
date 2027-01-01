package workbench

import (
	"fmt"
	"path/filepath"
	"testing"
)

func TestReopenLocalTabStack(t *testing.T) {
	state := newTestState(t, testOptions(t))
	if state.reopenLocalTab() != nil {
		t.Fatal("empty stack opened a tab")
	}
	state.executeShortcut(shortcutReopenLocalTab)
	if len(state.sessions) != 0 {
		t.Fatal("empty shortcut created session")
	}
	for i := 0; i < 12; i++ {
		state.rememberLocalTab(&Session{HostID: localHostID, Title: fmt.Sprint(i)})
	}
	if len(state.closedLocalTabs) != 10 {
		t.Fatal(len(state.closedLocalTabs))
	}
	for i, tab := range state.closedLocalTabs {
		if tab.title != fmt.Sprint(i+2) {
			t.Fatalf("entry %d: %+v", i, tab)
		}
	}
}

func TestReopenLocalTabMetadata(t *testing.T) {
	state := newTestState(t, testOptions(t))
	state.rememberLocalTab(&Session{HostID: 1, Title: "remote"})
	state.rememberLocalTab(&Session{HostID: localHostID, containerCommand: "private"})
	if len(state.closedLocalTabs) != 0 {
		t.Fatal("non-local shell recorded")
	}
	state.rememberLocalTab(&Session{HostID: localHostID, Title: "token=private", customTitle: true, host: Host{Notes: "private", User: "private"}, localDirectory: filepath.Join(t.TempDir(), "password=private")})
	if got := state.closedLocalTabs[0]; got != (closedLocalTab{title: state.messages.LocalTerminalTitle}) {
		t.Fatalf("unexpected metadata: %+v", got)
	}
}

func TestReopenLocalTabRestore(t *testing.T) {
	state, session := openLocal(t)
	closeShells(t, state)
	dir := realTempDir(t)
	session.localDirectory = dir
	shell := session.conn.(*localConn).shell
	state.applyTabRename(state.deck.ActiveWorkspace(), "Project")
	state.closeWorkspaceNow(state.deck.ActiveWorkspace())
	if len(state.closedLocalTabs) != 1 {
		t.Fatal("workspace close must record once")
	}
	state.localStart = localStartHome
	state.rememberLocalTab(&Session{HostID: localHostID, Title: "Recent", localDirectory: filepath.Join(dir, "gone"), host: Host{localShell: shell}})
	state.openCommandPalette()
	state.refreshCommandPalette()
	for row, index := range state.commandPalette.visible {
		if state.commandPalette.entries[index].target == hitReopenLocalTab {
			state.executeCommandPalette(row)
			break
		}
	}
	recent, ok := state.sessionByIDPointer(state.activeSessionID)
	if !ok || recent.Title != "Recent" || localDirOf(t, recent) != "" || recent.localDirectory != "" || state.status != state.messages.ReopenLocalFallback {
		t.Fatalf("missing directory fallback failed, status %q", state.status)
	}
	chord := state.shortcuts.chords.Chord(shortcutReopenLocalTab)
	if !chord.Valid() || state.workspaceShortcut(chord) != shortcutReopenLocalTab {
		t.Fatal("missing or conflicting shortcut")
	}
	state.executeShortcut(shortcutReopenLocalTab)
	restored, ok := state.sessionByIDPointer(state.activeSessionID)
	if !ok || restored.Title != "Project" || !restored.customTitle || localDirOf(t, restored) != dir || restored.conn.(*localConn).shell != shell || len(state.closedLocalTabs) != 0 {
		t.Fatal("did not restore original shell, directory and title")
	}
	state.closeSession(restored.ID)
	if len(state.closedLocalTabs) != 1 || state.closedLocalTabs[0].title != "Project" {
		t.Fatal("last pane close must record once")
	}
}
