// Modified for pshell in 2026 under the Apache License, Version 2.0.

package workbench

import (
	"context"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
)

// A mixed selection of files and folders is packed into one archive by a single
// server command, so a user no longer has to compress the folder alone.
func TestSFTPMultiSelectionCompressesIntoOneArchive(t *testing.T) {
	state, session, fake, remote := openTestSFTP(t)
	view := session.files
	view.selectRow(sftpRowIndex(t, view, "notes.txt"), 0)
	view.selectRow(sftpRowIndex(t, view, "docs"), gfx.ModifierControl)
	state.Click(hitSFTPCompress)
	if view.dialog != sftpDialogCompress {
		t.Fatalf("compression dialog = %v, want the archive prompt", view.dialog)
	}
	if got := view.dialogEditor.String(); got != "test.tar.gz" {
		t.Fatalf("default archive name = %q, want the folder name %q", got, "test.tar.gz")
	}
	var canvas gfx.Canvas
	state.Paint(&canvas, gfx.Size{Width: 1400, Height: 900})
	editor := state.EditorFor(hitSFTPDialogField)
	if editor == nil {
		t.Fatal("compression dialog did not paint its archive-name input")
	}
	app.TextEvent{Kind: app.TextCommandEvent, Command: app.TextSelectAll}.Apply(editor)
	app.TextEvent{Kind: app.TextInsert, Text: "bundle.zip"}.Apply(editor)
	var command string
	var input []byte
	fake.mu.Lock()
	fake.runCommandInput = func(_ context.Context, cmd string, list []byte, _ int) ([]byte, error) {
		command, input = cmd, append([]byte(nil), list...)
		remote.mu.Lock()
		remote.entries["/home/test"] = append(remote.entries["/home/test"], workbenchFileInfo{name: "bundle.zip", size: 100, mode: 0o644, when: time.Now()})
		remote.mu.Unlock()
		return nil, nil
	}
	fake.mu.Unlock()
	state.Click(hitSFTPDialogSubmit)
	waitSFTP(t, state, session, func(view *sftpView) bool { return !view.busy && !view.extracting && len(view.rows) == 3 })
	if !strings.Contains(command, "zip -q -r -nw -MM") || !strings.Contains(command, "-@") {
		t.Fatalf("remote command did not ask to read its list: %s", command)
	}
	if !strings.Contains(command, "'/home/test/bundle.zip'") {
		t.Fatalf("remote command did not target the chosen archive: %s", command)
	}
	if strings.Contains(command, "./notes.txt") || strings.Contains(command, "./docs") {
		t.Fatalf("member names stayed in the command instead of its input: %s", command)
	}
	if string(input) != "./docs\n./notes.txt\n" {
		t.Fatalf("member list = %q, want both items on standard input", input)
	}
}

// A selection that cannot travel in one command is refused before anything is
// sent, with a message the user can act on.
func TestSFTPCompressRefusesASelectionTooLargeForOneCommand(t *testing.T) {
	state, session, fake, remote := openTestSFTP(t)
	view := session.files
	remote.mu.Lock()
	folder := remote.entries["/home/test"]
	for index := 0; index < 6000; index++ {
		folder = append(folder, workbenchFileInfo{name: "very-long-file-name-" + strings.Repeat("x", 20) + strconv.Itoa(index), size: 1, mode: 0o644})
	}
	remote.entries["/home/test"] = folder
	remote.mu.Unlock()
	state.listSFTP(view, view.path)
	waitSFTP(t, state, session, func(view *sftpView) bool { return !view.busy && len(view.rows) == 6002 })
	for index := range view.rows {
		view.rows[index].selected = true
	}
	// This connection can only run a plain command, so the list has to travel
	// inside it.
	session.conn = noInputConnection{session.conn}
	state.Click(hitSFTPCompress)
	if view.dialog != sftpDialogCompress {
		t.Fatalf("compression dialog = %v", view.dialog)
	}
	replaceSFTPDialogText(t, state, "too-big.tar.gz")
	fake.mu.Lock()
	calls := len(fake.commandCalls)
	fake.mu.Unlock()
	state.Click(hitSFTPDialogSubmit)
	if view.dialog != sftpDialogCompress || view.dialogError != state.messages.Tools.CompressErrorTooLarge {
		t.Fatalf("oversized selection = dialog %v, error %q", view.dialog, view.dialogError)
	}
	fake.mu.Lock()
	if len(fake.commandCalls) != calls {
		fake.mu.Unlock()
		t.Fatal("an archive command was sent for a selection that cannot fit")
	}
	fake.mu.Unlock()
}

// noInputConnection hides a connection's input support, standing for one that
// can only run a plain command.
type noInputConnection struct{ Connection }

func TestSFTPCompressIsOfferedForASingleFile(t *testing.T) {
	state, session, _, _ := openTestSFTP(t)
	view := session.files
	view.selectRow(sftpRowIndex(t, view, "notes.txt"), 0)
	if !state.canCompressSFTP(session, view) {
		t.Fatal("a single selected file is not offered compression")
	}
	if got := compressArchiveName(view.path, selectedSFTPEntries(view)); got != "notes.txt.tar.gz" {
		t.Fatalf("single-file archive name = %q", got)
	}
}

func TestCompressCommandPacksEverySourceOnce(t *testing.T) {
	command := compressCommandFor([]string{"/srv/docs", "/srv/docs", "/srv/notes it's.txt"}, "/srv/bundle.tar.gz")
	if strings.Count(command, "'./docs'") != 1 {
		t.Fatalf("duplicate source was not collapsed: %s", command)
	}
	if !strings.Contains(command, "tar -czf") || !strings.Contains(command, "cd -- '/srv' || exit") {
		t.Fatalf("command did not pack from the shared folder: %s", command)
	}
	if !strings.Contains(command, "'./notes it'\\''s.txt'") {
		t.Fatalf("an awkward base name was not a quoted literal path: %s", command)
	}
	zip := compressCommandFor([]string{"/srv/-", "/srv/a*b.txt"}, "/srv/bundle.zip")
	if !strings.Contains(zip, "zip -q -r -nw -MM") {
		t.Fatalf("zip command lost its literal, must-match flags: %s", zip)
	}
	if !strings.Contains(zip, "'./-'") || !strings.Contains(zip, "'./a*b.txt'") {
		t.Fatalf("zip command did not take literal relative paths: %s", zip)
	}
}
