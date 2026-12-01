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
	shell.say("before enabling\r\n\x1b]52;c;")
	state.Wake()
	start := menuItem(labels.StartSSHLog)
	if start.Disabled || !start.OnSelect().Handled || menuItem(labels.StopSSHLog).Disabled {
		t.Fatal("File menu did not start logging and update")
	}
	session := &state.sessions[0]
	log := session.term.sshLog
	shell.say("split-control-payload\x1b\\during logging\r\n")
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
	if !strings.Contains(result, "during logging") || !strings.Contains(result, "SSH log stopped") ||
		strings.Contains(result, "before enabling") || strings.Contains(result, "after stopping") ||
		strings.Contains(result, "split-control-payload") {
		t.Fatalf("manual log has the wrong capture window: %q", result)
	}
}

func TestSSHLogCustomDestinationIsPersistedAndNeverOverwritten(t *testing.T) {
	world, options := newWorld(t)
	var opened string
	options.OpenFolder = func(directory string) error { opened = directory; return nil }
	state := newTestState(t, options)
	dir := t.TempDir()
	name := "运维记录"
	previous := filepath.Join(dir, name+".log")
	if err := os.WriteFile(previous, []byte("earlier log"), 0o600); err != nil {
		t.Fatal(err)
	}
	initial := state.hosts[0]
	editor := &state.editor
	editor.load(initial)
	editor.autoSSHLog = true
	editor.sshLogDir.Insert(dir)
	editor.sshLogName.Insert(name)
	host := editor.host(initial.ID)
	host.CatalogID = initial.CatalogID
	state.hosts[0] = host
	state.save()
	reopened := newTestState(t, state.options)
	if got := reopened.hosts[0]; got.SSHLogDir != dir || got.SSHLogName != name || !got.AutoSSHLog {
		t.Fatalf("saved log settings: %q %q %v", got.SSHLogDir, got.SSHLogName, got.AutoSSHLog)
	}

	conn := connect(t, state, world)
	conn.set(func(status *sshconn.Status) { status.Phase = sshconn.PhaseConnected })
	state.Wake()
	shell := conn.shell(t)
	shell.say("first session output\r\n")
	state.Wake()
	session := &state.sessions[0]
	log := session.term.sshLog
	nextDir := t.TempDir()
	session.host.SSHLogDir = nextDir
	if !state.runSSHLogFolderMenuAction().Handled || opened != dir {
		t.Fatalf("the menu opened %q while the log is still in %q", opened, dir)
	}
	if !state.toggleSSHOutputLog(session) || !state.toggleSSHOutputLog(session) {
		t.Fatal("failed to restart session logging")
	}
	nextLog := session.term.sshLog
	shell.say("second session output\r\n")
	state.Wake()
	state.closeSession(session.ID)
	waitSSHOutputLog(t, log)
	waitSSHOutputLog(t, nextLog)

	if data, err := os.ReadFile(previous); err != nil || string(data) != "earlier log" {
		t.Fatalf("existing log was overwritten: %q %v", data, err)
	}
	conflicts, err := filepath.Glob(filepath.Join(dir, name+"-*.log"))
	if err != nil || len(conflicts) != 1 {
		t.Fatalf("expected one uniquely named log, got %v %v", conflicts, err)
	}
	if data, err := os.ReadFile(conflicts[0]); err != nil || !strings.Contains(string(data), "first session output") {
		t.Fatalf("automatic log was not saved to the chosen directory: %q %v", data, err)
	}
	if data, err := os.ReadFile(filepath.Join(nextDir, name+".log")); err != nil || !strings.Contains(string(data), "second session output") {
		t.Fatalf("manual log was not saved under the chosen name: %q %v", data, err)
	}
	if _, err := os.Stat(state.sshLogFolder()); !os.IsNotExist(err) {
		t.Fatalf("custom logging unexpectedly created the default folder: %v", err)
	}
}

func TestSSHLogDestinationRejectsInvalidPaths(t *testing.T) {
	dir := t.TempDir()
	for _, name := range []string{"../outside", `nested\file`, "control\nfile", "glob*.log", ".", "name.", strings.Repeat("中", 55)} {
		if file, err := openSSHLogFile(dir, "test", name, time.Now(), false); err == nil {
			_ = file.Close()
			t.Fatalf("accepted an invalid log name %q", name)
		}
	}
	missing := filepath.Join(dir, "missing")
	if file, err := openSSHLogFile(missing, "test", "chosen.log", time.Now(), false); err == nil {
		_ = file.Close()
		t.Fatal("created a custom directory that did not exist")
	}
	if files, err := os.ReadDir(dir); err != nil || len(files) != 0 {
		t.Fatalf("invalid destinations left files or directories: %v %v", files, err)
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
