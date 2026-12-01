// Copyright 2026 pshell contributors
// SPDX-License-Identifier: Apache-2.0

package workbench

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
	"pshell/internal/sshconn"
)

func TestSSHLogMenusStartAndStopAnExistingShell(t *testing.T) {
	world, options := newWorld(t)
	var fileMenu []app.MenuBarItem
	options.SetMenuBar = func(menus []app.Menu) error {
		fileMenu = menus[0].Items
		return nil
	}
	state := newTestState(t, options)
	menuItem := func(label string) app.MenuBarItem {
		t.Helper()
		for _, item := range fileMenu {
			if item.Title == label {
				return item
			}
		}
		t.Fatalf("File menu missing %q", label)
		return app.MenuBarItem{}
	}
	labels := state.messages.SessionLogs
	state.SyncMenuBar()
	if !menuItem(labels.StartSSHLog).Disabled {
		t.Fatal("a window without an SSH shell can start logging")
	}
	conn := connect(t, state, world)
	conn.set(func(status *sshconn.Status) { status.Phase = sshconn.PhaseConnected })
	state.Wake()
	shell := conn.shell(t)
	shell.say("before enabling\r\n")
	state.Wake()
	start := menuItem(labels.StartSSHLog)
	if start.Disabled || !start.OnSelect().Handled || menuItem(labels.StopSSHLog).Disabled {
		t.Fatal("File menu did not start logging and update")
	}
	session := &state.sessions[0]
	log := session.term.sshLog
	shell.say("during logging\r\n")
	state.Wake()
	state.Paint(&gfx.Canvas{}, gfx.Size{Width: 1400, Height: 900})
	if result := rightClick(state, session, 400, 300); !result.Handled {
		t.Fatalf("right click = %+v", result)
	}
	var canvas gfx.Canvas
	state.Paint(&canvas, gfx.Size{Width: 1400, Height: 900})
	if hit, ok := menuHit(&canvas, state, hitTerminalMenuSSHLog); !ok || hit.Label != labels.StopSSHLog {
		t.Fatalf("terminal menu did not offer Stop: %+v", hit)
	}
	chooseMenu(t, state, hitTerminalMenuSSHLog)
	if session.term.shell != shell || session.term.sshLog != nil || session.host.AutoSSHLog || menuItem(labels.StartSSHLog).Disabled {
		t.Fatal("manual stop affected the shell, the saved setting, or the menu")
	}
	shell.say("after stopping\r\n")
	state.Wake()
	waitSSHOutputLog(t, log)
	files := sshLogFiles(t, state)
	if len(files) != 1 {
		t.Fatalf("manual logging produced %d files", len(files))
	}
	data, err := os.ReadFile(files[0])
	if err != nil {
		t.Fatal(err)
	}
	result := string(data)
	if !strings.Contains(result, "during logging") || strings.Contains(result, "before enabling") || strings.Contains(result, "after stopping") {
		t.Fatalf("manual log has the wrong capture window: %q", result)
	}
}

func TestSSHLogsOnlyStartAfterAnEnabledHostOpensItsShell(t *testing.T) {
	for _, enabled := range []bool{false, true} {
		t.Run(map[bool]string{false: "off by default", true: "enabled"}[enabled], func(t *testing.T) {
			world, options := newWorld(t)
			options.WallNow = func() time.Time { return time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC) }
			state := newTestState(t, options)
			t.Cleanup(state.Close)
			state.hosts[0].AutoSSHLog = enabled
			conn := connect(t, state, world)
			if _, err := os.Stat(state.sshLogFolder()); !os.IsNotExist(err) {
				t.Fatalf("log folder opened before authentication: %v", err)
			}
			conn.set(func(status *sshconn.Status) { status.Phase = sshconn.PhaseConnected })
			state.Wake()
			shell := conn.shell(t)
			shell.say("\x1b[32mread")
			state.Wake()
			shell.say("y\x1b[0m 中文\r\n\x1b]52;c;")
			state.Wake()
			shell.say("private-osc-payload\x1b\\echoed output\r\n")
			state.Wake()
			session := &state.sessions[0]
			state.terminalText(session.ID, app.TextEvent{Kind: app.TextInsert, Text: "unseen-input"})
			log := session.term.sshLog
			if (log != nil) != enabled {
				t.Fatalf("log present = %v, enabled = %v", log != nil, enabled)
			}
			// Closing a tab must drain both its stored receive backlog and any
			// output the shell has just produced.
			session.term.rx = append(session.term.rx, "window backlog\r\n"...)
			shell.say("unread shell tail\r\n")
			state.closeSession(session.ID)
			if !enabled {
				if _, err := os.Stat(state.sshLogFolder()); !os.IsNotExist(err) {
					t.Fatalf("an unconfigured host created a log: %v", err)
				}
				return
			}
			waitSSHOutputLog(t, log)
			files := sshLogFiles(t, state)
			if len(files) != 1 || !strings.Contains(filepath.Base(files[0]), "-ssh-20260102-030405-") {
				t.Fatalf("unexpected log files: %v", files)
			}
			data, err := os.ReadFile(files[0])
			if err != nil {
				t.Fatal(err)
			}
			result := string(data)
			if !strings.Contains(result, "ready 中文\nechoed output\nwindow backlog\nunread shell tail\n") || !strings.Contains(result, "SSH terminal closed") {
				t.Fatalf("transcript lost visible output: %q", result)
			}
			if strings.ContainsAny(result, "\x1b\r") || strings.Contains(result, "private-osc-payload") || strings.Contains(result, "unseen-input") || !utf8.Valid(data) {
				t.Fatalf("transcript included control data or hidden input: %q", result)
			}
			if info, err := os.Stat(files[0]); err != nil || runtime.GOOS != "windows" && info.Mode().Perm()&0o077 != 0 {
				t.Fatalf("log is not private: %v, %v", info, err)
			}
		})
	}
}

func TestSSHLogPreferencesRoundTripAndRedialOpensSeparateFiles(t *testing.T) {
	world, options := newWorld(t)
	options.WallNow = func() time.Time { return time.Unix(100, 0) }
	state := newTestState(t, options)
	t.Cleanup(state.Close)
	state.editor.load(state.hosts[0])
	if !state.clickHostProtocol(hitDialogAutoSSHLog) || !state.editor.autoSSHLog {
		t.Fatal("the host editor did not toggle logging")
	}
	host := state.hosts[0]
	host.AutoSSHLog = state.editor.autoSSHLog
	saved := host.transport()
	off := saved
	off.AutoSSHLog = false
	var restored Host
	if !restored.applyTransport(saved) || !restored.AutoSSHLog || sameSavedHost(savedHost{savedTransport: off}, savedHost{savedTransport: saved}) {
		t.Fatal("SSH log preference did not survive saving")
	}
	state.hosts[0] = host
	conn := connect(t, state, world)
	var logs []*sshOutputLog
	for i, output := range []string{"first stream", "second stream"} {
		if i != 0 {
			state.startConnection(&state.sessions[0], host)
			conn = world.conns[len(world.conns)-1]
		}
		conn.set(func(status *sshconn.Status) { status.Phase = sshconn.PhaseConnected })
		state.Wake()
		shell := conn.shell(t)
		shell.say(output + "\r\n")
		state.Wake()
		logs = append(logs, state.sessions[0].term.sshLog)
	}
	state.closeSession(state.sessions[0].ID)
	for _, log := range logs {
		waitSSHOutputLog(t, log)
	}
	files := sshLogFiles(t, state)
	if len(files) != 2 {
		t.Fatalf("two connections sharing a timestamp produced %v", files)
	}
	for _, path := range files {
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		contents := string(data)
		if strings.Count(contents, "stream") != 1 || !strings.Contains(contents, "SSH terminal closed") {
			t.Fatalf("logs merged two connections: %q", contents)
		}
	}
}

func TestSessionLogsMenuOpensTheProfileSSHLogFolder(t *testing.T) {
	_, options := newWorld(t)
	var opened string
	options.OpenFolder = func(path string) error { opened = path; return nil }
	state := newTestState(t, options)
	t.Cleanup(state.Close)
	state.openSessionLogs()
	state.clickSessionLogs(hitSessionLogsMore)
	if !state.clickSessionLogs(hitSessionLogsOpenSSHFolder) || opened != state.sshLogFolder() {
		t.Fatalf("session log menu opened %q", opened)
	}
	if info, err := os.Stat(opened); err != nil || !info.IsDir() {
		t.Fatalf("SSH log folder did not exist: %v, %v", info, err)
	}
}

func TestSSHLogTextHandlesSplitUTF8AndEscapeSequences(t *testing.T) {
	var filter sshLogText
	var result []byte
	for _, chunk := range []string{"start\r", "\n\xe4\xb8", "\xad\x1b", "[31m文\x1bPnon-text", "\x1b", "\\ clear\rnext\x9b2K!"} {
		result = filter.append(result, []byte(chunk))
	}
	if got := string(filter.finish(result)); got != "start\n中文 clear\nnext!" {
		t.Fatalf("plain text = %q", got)
	}
}

func waitSSHOutputLog(t *testing.T, log *sshOutputLog) {
	t.Helper()
	if log == nil {
		t.Fatal("no SSH log was started")
	}
	select {
	case <-log.done:
	case <-time.After(5 * time.Second):
		t.Fatal("SSH log did not close")
	}
}

func sshLogFiles(t *testing.T, state *State) []string {
	t.Helper()
	files, err := filepath.Glob(filepath.Join(state.sshLogFolder(), "*.log"))
	if err != nil {
		t.Fatal(err)
	}
	return files
}
