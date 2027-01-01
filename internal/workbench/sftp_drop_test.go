// Modified for pshell in 2026 under the Apache License, Version 2.0.

package workbench

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/vivaui/viva/components"
	"github.com/vivaui/viva/gfx"
	"pshell/internal/sftpclient"
)

func dropFixture(t *testing.T) (*State, *Session, *workbenchSFTPRemote, gfx.Rect, []string) {
	t.Helper()
	state, session, _, remote := openTestSFTP(t)
	var canvas gfx.Canvas
	state.Paint(&canvas, gfx.Size{Width: 1400, Height: 900})
	panel := state.contextRect
	if panel.Width == 0 {
		t.Fatal("the paint reported no files panel")
	}
	dir := t.TempDir()
	file := filepath.Join(dir, "dropped.txt")
	folder := filepath.Join(dir, "tree")
	os.WriteFile(file, []byte("dropped"), 0o644)
	os.Mkdir(folder, 0o755)
	os.WriteFile(filepath.Join(folder, "leaf.txt"), []byte("leaf"), 0o644)
	return state, session, remote, panel, []string{file, folder}
}

func waitTransfersDone(t *testing.T, state *State, session *Session, count int) {
	t.Helper()
	waitSFTP(t, state, session, func(view *sftpView) bool {
		if len(view.transfers) != count {
			return false
		}
		for _, transfer := range view.transfers {
			if transfer.State != sftpclient.TransferCompleted {
				return false
			}
		}
		return true
	})
}

func TestDroppedFilesUploadIntoTheFolderShown(t *testing.T) {
	state, session, remote, panel, paths := dropFixture(t)
	at := gfx.FileDropEvent{X: panel.X + panel.Width/2, Y: panel.Y + panel.Height - 40, Paths: paths}
	at.Phase = gfx.FileDropOver
	if result := state.FileDrop(at); !result.Handled || !session.files.dropping {
		t.Fatalf("hover result %+v, dropping %v", result, session.files.dropping)
	}
	at.Phase = gfx.FileDropDrop
	if result := state.FileDrop(at); !result.Handled {
		t.Fatalf("drop result %+v", result)
	}
	if session.files.dropping {
		t.Fatal("the drop target highlight stayed after the drop")
	}
	waitTransfersDone(t, state, session, 2)
	remote.mu.Lock()
	file, leaf := string(remote.files["/home/test/dropped.txt"]), string(remote.files["/home/test/tree/leaf.txt"])
	remote.mu.Unlock()
	if file != "dropped" || leaf != "leaf" {
		t.Fatalf("remote has file %q, leaf %q", file, leaf)
	}
	waitSFTP(t, state, session, func(v *sftpView) bool {
		return !v.busy && sftpRowIndexOrNegative(v, "dropped.txt") >= 0 && sftpRowIndexOrNegative(v, "tree") >= 0
	})
}

func TestDroppedFilesOnAFolderRowGoIntoThatFolder(t *testing.T) {
	state, session, remote, panel, paths := dropFixture(t)
	row := -1
	for index, candidate := range session.files.rows {
		if candidate.entry.Name == "docs" {
			row = index
		}
	}
	if row < 0 {
		t.Fatal("no docs row")
	}
	event := gfx.FileDropEvent{
		X: panel.X + 40, Y: panel.Y + 60, Paths: paths[:1],
		Target: contextID(hitSFTPEntryList.At(row - session.files.first)),
	}
	event.Phase = gfx.FileDropOver
	state.FileDrop(event)
	if session.files.dropRow != row {
		t.Fatalf("hover row %d, want %d", session.files.dropRow, row)
	}
	event.Phase = gfx.FileDropDrop
	state.FileDrop(event)
	waitTransfersDone(t, state, session, 1)
	remote.mu.Lock()
	_, there := remote.files["/home/test/docs/dropped.txt"]
	remote.mu.Unlock()
	if !there {
		t.Fatal("the file did not arrive in docs")
	}
}

func TestDropIsRefusedOutsideThePanelAndLeaveClearsTheHighlight(t *testing.T) {
	state, session, _, panel, paths := dropFixture(t)
	outside := gfx.FileDropEvent{X: panel.X - 50, Y: 4, Paths: paths}
	outside.Phase = gfx.FileDropOver
	state.FileDrop(outside)
	// The recording importer can receive hover anywhere on the page. There
	// must be no SFTP or terminal upload target outside the file panel.
	if session.files.dropping || state.terminalDrop.session != 0 {
		t.Fatal("the window bar became an upload target")
	}
	outside.Phase = gfx.FileDropDrop
	if result := state.FileDrop(outside); result.Handled || len(session.files.transfers) != 0 {
		t.Fatalf("a drop outside the panel was taken: %+v, %d transfers", result, len(session.files.transfers))
	}

	over := gfx.FileDropEvent{X: panel.X + 40, Y: panel.Y + 60}
	over.Phase = gfx.FileDropOver
	state.FileDrop(over)
	if !session.files.dropping {
		t.Fatal("hover over the panel did not show the target")
	}
	state.FileDrop(gfx.FileDropEvent{Phase: gfx.FileDropLeave})
	if session.files.dropping {
		t.Fatal("leaving did not clear the target")
	}
}

func TestDropOnTheLocalPaneIsRefused(t *testing.T) {
	state, session, _, panel, paths := dropFixture(t)
	state.Click(hitSFTPPaneToggle)
	event := gfx.FileDropEvent{X: panel.X + 40, Y: panel.Y + 60, Paths: paths}
	event.Phase = gfx.FileDropDrop
	if result := state.FileDrop(event); result.Handled || len(session.files.transfers) != 0 {
		t.Fatalf("the local pane took a drop: %+v", result)
	}
}

func terminalPoint(panel gfx.Rect) (float32, float32) {
	if panel.X > 100 {
		return panel.X - 50, panel.Y + 60
	}
	return panel.X + panel.Width + 200, panel.Y + 60
}

func TestDroppedFilesOnTheTerminalUploadIntoTheShellsFolder(t *testing.T) {
	state, session, remote, panel, paths := dropFixture(t)
	session.term.screen.Write([]byte(folderSyncMarker(session, "A") + "\x1b]7;file:///home/test/docs\x07"))
	x, y := terminalPoint(panel)
	event := gfx.FileDropEvent{X: x, Y: y, Paths: paths[:1]}
	event.Phase = gfx.FileDropOver
	if result := state.FileDrop(event); !result.Handled || state.terminalDrop.directory != "/home/test/docs" {
		t.Fatalf("hover result %+v, target %+v", result, state.terminalDrop)
	}
	var canvas gfx.Canvas
	state.Paint(&canvas, gfx.Size{Width: 1400, Height: 900})
	event.Phase = gfx.FileDropDrop
	if result := state.FileDrop(event); !result.Handled {
		t.Fatalf("drop result %+v", result)
	}
	if state.terminalDrop.session != 0 {
		t.Fatal("the terminal's drop target stayed after the drop")
	}
	if state.transfers.open {
		t.Fatal("the transfer center opened over the terminal")
	}
	waitTransfersDone(t, state, session, 1)
	remote.mu.Lock()
	got := string(remote.files["/home/test/docs/dropped.txt"])
	remote.mu.Unlock()
	if got != "dropped" {
		t.Fatalf("the shell's folder holds %q", got)
	}
	want := fmt.Sprintf(state.messages.Tools.DropTerminalDoneFmt, 1, "/home/test/docs")
	if last := state.fileNotices.items[len(state.fileNotices.items)-1]; last.detail != want || last.kind != components.ToastSuccess {
		t.Fatalf("notices %+v, want a success saying %q", state.fileNotices.items, want)
	}
	if len(state.terminalUploads) != 0 {
		t.Fatal("a finished drop is still followed")
	}
}

func TestDroppedFilesWithConflictsAskBeforeReportingAnOutcome(t *testing.T) {
	state, session, _, panel, paths := dropFixture(t)
	x, y := terminalPoint(panel)
	event := gfx.FileDropEvent{X: x, Y: y, Paths: paths[:1]}
	event.Phase = gfx.FileDropDrop
	state.FileDrop(event)
	waitTransfersDone(t, state, session, 1)
	notices := len(state.fileNotices.items)
	state.FileDrop(event) // the same name is already there
	waitSFTP(t, state, session, func(view *sftpView) bool { return len(view.conflictPrompt.targets) == 1 })
	if len(state.terminalUploads) != 1 || len(state.fileNotices.items) != notices {
		t.Fatal("an upload awaiting the overwrite choice was reported as a failure")
	}
	state.Click(hitTransferConflictReplace)
	waitSFTP(t, state, session, func(*sftpView) bool { return len(state.terminalUploads) == 0 })
	last := state.fileNotices.items[len(state.fileNotices.items)-1]
	if last.kind != components.ToastSuccess || !strings.Contains(last.detail, "/home/test") {
		t.Fatalf("notices %+v, want success after confirming the overwrite", state.fileNotices.items)
	}
}

func TestDroppedFilesOnATerminalWithoutAReportGoToThePanelsFolder(t *testing.T) {
	state, session, remote, panel, paths := dropFixture(t)
	x, y := terminalPoint(panel)
	event := gfx.FileDropEvent{X: x, Y: y, Paths: paths[:1]}
	event.Phase = gfx.FileDropDrop
	if result := state.FileDrop(event); !result.Handled {
		t.Fatalf("drop result %+v", result)
	}
	waitTransfersDone(t, state, session, 1)
	remote.mu.Lock()
	_, there := remote.files["/home/test/dropped.txt"]
	remote.mu.Unlock()
	if !there {
		t.Fatal("the file did not arrive in the folder the panel shows")
	}
}

func TestDropOnATerminalWhoseFolderIsUnknownIsRefused(t *testing.T) {
	state, session, _, panel, paths := dropFixture(t)
	state.closeSFTP(session)
	x, y := terminalPoint(panel)
	event := gfx.FileDropEvent{X: x, Y: y, Paths: paths[:1]}
	event.Phase = gfx.FileDropOver
	state.FileDrop(event)
	if state.terminalDrop.session != 0 {
		t.Fatal("a terminal with no known folder became an upload target")
	}
	event.Phase = gfx.FileDropDrop
	if result := state.FileDrop(event); result.Handled || len(state.terminalUploads) != 0 {
		t.Fatalf("a terminal with no known folder accepted the drop: %+v", result)
	}
}

func TestDroppedFilesOnTheTerminalRefreshesSFTPViews(t *testing.T) {
	state, session, w, remote, _ := openSFTPTabFixture(t)
	w.navigate(false, "/home/test/docs")
	waitSFTPTab(t, state, w, func() bool { return !w.view.busy && w.view.path == "/home/test/docs" })

	dir := t.TempDir()
	externalFile := filepath.Join(dir, "terminal_upload.txt")
	if err := os.WriteFile(externalFile, []byte("content"), 0644); err != nil {
		t.Fatal(err)
	}

	upload := terminalDrop{session: session.ID, directory: "/home/test/docs"}
	if !state.uploadToTerminalFolder(upload, []string{externalFile}) {
		t.Fatal("uploadToTerminalFolder failed")
	}

	waitSFTP(t, state, session, func(*sftpView) bool {
		return len(state.terminalUploads) == 0 &&
			len(session.files.transfers) > 0 &&
			!sftpTransfersActive(session.files.transfers)
	})

	waitSFTPTab(t, state, w, func() bool {
		return !w.view.busy && sftpRowIndexOrNegative(w.view, "terminal_upload.txt") >= 0
	})
	_ = remote
}

func TestDroppedFilesOnSubfolderRowRefreshesOpenView(t *testing.T) {
	state, session, w, remote, _ := openSFTPTabFixture(t)
	w.navigate(false, "/home/test")
	waitSFTPTab(t, state, w, func() bool { return !w.view.busy && w.view.path == "/home/test" })

	session.files.path = "/home/test/docs"
	state.listSFTP(session.files, "/home/test/docs")
	waitSFTP(t, state, session, func(v *sftpView) bool { return !v.busy && v.path == "/home/test/docs" })

	docsRow := -1
	for idx, r := range w.folder(false).rows {
		if r.entry.Name == "docs" {
			docsRow = idx
			break
		}
	}
	if docsRow < 0 {
		t.Fatal("docs row not found in w")
	}

	var canvas gfx.Canvas
	state.Paint(&canvas, gfx.Size{Width: 1500, Height: 900})

	remoteRect := w.ui.list[1]
	dropX := remoteRect.X + 24
	dropY := remoteRect.Y + float32(docsRow)*sftpRowHeight + sftpRowHeight/2

	dir := t.TempDir()
	externalFile := filepath.Join(dir, "dropped_on_docs.txt")
	if err := os.WriteFile(externalFile, []byte("content"), 0644); err != nil {
		t.Fatal(err)
	}

	at := gfx.FileDropEvent{
		Phase: gfx.FileDropDrop,
		X:     dropX,
		Y:     dropY,
		Paths: []string{externalFile},
	}
	if result := state.FileDrop(at); !result.Handled {
		t.Fatal("FileDrop not handled")
	}

	waitSFTPTab(t, state, w, func() bool {
		return !w.view.busy &&
			!w.view.refreshAfterTransfers &&
			!sftpTransfersActive(w.view.worker.Transfers(nil))
	})

	waitSFTP(t, state, session, func(v *sftpView) bool {
		return !v.busy && sftpRowIndexOrNegative(v, "dropped_on_docs.txt") >= 0
	})
	_ = remote
}

func TestDroppedDirectoryRefreshesFolder(t *testing.T) {
	state, session, w, remote, _ := openSFTPTabFixture(t)
	w.navigate(false, "/home/test")
	waitSFTPTab(t, state, w, func() bool { return !w.view.busy && w.view.path == "/home/test" })

	var canvas gfx.Canvas
	state.Paint(&canvas, gfx.Size{Width: 1500, Height: 900})

	remoteRect := w.ui.list[1]
	dropX := remoteRect.X + 24
	dropY := remoteRect.Y + remoteRect.Height - 12

	localDir := t.TempDir()
	folderToUpload := filepath.Join(localDir, "new_folder")
	if err := os.Mkdir(folderToUpload, 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(folderToUpload, "inner.txt"), []byte("inner"), 0644); err != nil {
		t.Fatal(err)
	}

	at := gfx.FileDropEvent{
		Phase: gfx.FileDropDrop,
		X:     dropX,
		Y:     dropY,
		Paths: []string{folderToUpload},
	}
	if result := state.FileDrop(at); !result.Handled {
		t.Fatal("FileDrop not handled")
	}

	waitSFTPTab(t, state, w, func() bool {
		return !w.view.busy &&
			!w.view.refreshAfterTransfers &&
			!sftpTransfersActive(w.view.worker.Transfers(nil))
	})

	waitSFTPTab(t, state, w, func() bool {
		return sftpRowIndexOrNegative(w.view, "new_folder") >= 0
	})
	waitSFTP(t, state, session, func(v *sftpView) bool {
		return sftpRowIndexOrNegative(v, "new_folder") >= 0
	})
	_ = remote
}

func TestTerminalPathsValidateEntireSelection(t *testing.T) {
	state, _, _, sh := liveSession(t)
	s := &state.sessions[0]
	for _, c := range []string{"\r", "\n", "\x00", "\x1b", "\x7f", "\t"} {
		if s.sendLocalPaths([]string{"report", "a" + c + "b"}) || sh.typed() != "" {
			t.Fatal("sent part of an invalid selection")
		}
	}
	paths := []string{"报告 1", "user's file"}
	if !s.sendLocalPaths(paths) || sh.typed() != quotedPaths(paths, "")+" " {
		t.Fatal("valid paths should retain shell quoting")
	}
}

func TestTerminalUploadIgnoresUntrustedDirectoryReports(t *testing.T) {
	state, session, _, panel, _ := dropFixture(t)
	x, y := terminalPoint(panel)
	screen := session.term.screen
	forged := "\x1b]7;file://box/etc\a"
	for _, prefix := range []string{"", "\x1b]133;A\a", "\x1b]133;A;pshell=wrong\a", folderSyncMarker(session, "A") + folderSyncMarker(session, "B")} {
		screen.Write([]byte(prefix + forged))
		target, ok := state.terminalUploadAt(x, y)
		if !ok || target.directory != session.files.path || session.term.followPath != "" || session.term.reportedDirectory.Path != "" {
			t.Fatalf("untrusted report after %q changed target %+v or follow path %q", prefix, target, session.term.followPath)
		}
	}
	screen.Write([]byte(folderSyncMarker(session, "A") + "\x1b]7;file://box/home/test/docs\a" + forged + folderSyncMarker(session, "B") + forged + "\x1b]9;9;C:\\fake\a"))
	target, ok := state.terminalUploadAt(x, y)
	if !ok || target.directory != "/home/test/docs" || session.term.followPath != target.directory {
		t.Fatalf("target %+v, follow path %q", target, session.term.followPath)
	}
}
