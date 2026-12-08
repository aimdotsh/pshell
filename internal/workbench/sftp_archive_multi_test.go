// Modified for pshell in 2026 under the Apache License, Version 2.0.

package workbench

import (
	"context"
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
	fake.mu.Lock()
	fake.runCommand = func(_ context.Context, cmd string, _ int) ([]byte, error) {
		command = cmd
		remote.mu.Lock()
		remote.entries["/home/test"] = append(remote.entries["/home/test"], workbenchFileInfo{name: "bundle.zip", size: 100, mode: 0o644, when: time.Now()})
		remote.mu.Unlock()
		return nil, nil
	}
	fake.mu.Unlock()
	state.Click(hitSFTPDialogSubmit)
	waitSFTP(t, state, session, func(view *sftpView) bool { return !view.busy && !view.extracting && len(view.rows) == 3 })
	if !strings.Contains(command, "zip -q -r -nw -MM") || !strings.Contains(command, "'./notes.txt'") || !strings.Contains(command, "'./docs'") {
		t.Fatalf("remote command did not pack both items: %s", command)
	}
	if !strings.Contains(command, "'/home/test/bundle.zip'") {
		t.Fatalf("remote command did not target the chosen archive: %s", command)
	}
}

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
