// Modified for pshell in 2026 under the Apache License, Version 2.0.

package workbench

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
	"pshell/internal/sftpclient"
)

const organizedTestDay = "2026-12-07"
const organizedNextDay = "2026-12-08"

// pinDownloadClock keeps the organized day folder predictable, restoring the
// real clock when the test ends.
func pinDownloadClock(t *testing.T) {
	t.Helper()
	sftpDownloadClock = func() time.Time { return time.Date(2026, 12, 7, 9, 30, 0, 0, time.Local) }
	t.Cleanup(func() { sftpDownloadClock = time.Now })
}

// advanceDownloadClock hands the test the clock's dial, so a scenario can move
// the day forward while the run is in flight.
func advanceableDownloadClock(t *testing.T) func(time.Time) {
	t.Helper()
	moment := time.Date(2026, 12, 7, 9, 30, 0, 0, time.Local)
	sftpDownloadClock = func() time.Time { return moment }
	t.Cleanup(func() { sftpDownloadClock = time.Now })
	return func(next time.Time) { moment = next }
}

func organizedDayFolder(base string, host Host) string {
	return filepath.Join(base, sftpServerFolder(host), organizedTestDay)
}

func TestSFTPDownloadOrganizationIsOffByDefault(t *testing.T) {
	state, session, _, _ := openTestSFTP(t)
	view := session.files
	if state.sftpOrganizeDownloads {
		t.Fatal("download organization must be off until the setting turns it on")
	}
	directory := t.TempDir()
	state.sftpDownloadDirectory = directory
	clickSFTPRow(t, state, view, "notes.txt")
	state.Click(hitSFTPDownload)
	waitDownloadCompleted(t, state, session, 1)
	if content, err := os.ReadFile(filepath.Join(directory, "notes.txt")); err != nil || string(content) != "hello world" {
		t.Fatalf("default download did not land in the folder: %q, %v", content, err)
	}
	if _, err := os.Stat(filepath.Join(directory, sftpServerFolder(session.host))); !os.IsNotExist(err) {
		t.Fatalf("the default download created a server folder: %v", err)
	}
}

func TestSFTPDownloadOrganizesByServerAndDate(t *testing.T) {
	state, session, _, _ := openTestSFTP(t)
	view := session.files
	pinDownloadClock(t)
	directory := t.TempDir()
	state.sftpDownloadDirectory = directory
	state.sftpOrganizeDownloads = true
	clickSFTPRow(t, state, view, "notes.txt")
	state.Click(hitSFTPDownload)
	waitDownloadCompleted(t, state, session, 1)
	want := filepath.Join(organizedDayFolder(directory, session.host), "notes.txt")
	if content, err := os.ReadFile(want); err != nil || string(content) != "hello world" {
		t.Fatalf("organized download = %q, %v; want it under %s", content, err, want)
	}
	if _, err := os.Stat(filepath.Join(directory, "notes.txt")); !os.IsNotExist(err) {
		t.Fatalf("organized download also wrote the flat path: %v", err)
	}
}

func TestSFTPDownloadOrganizationCleansServerName(t *testing.T) {
	folder := sftpServerFolder(Host{Label: "prod/web:1"})
	if !strings.HasPrefix(folder, "prod_web_1") || strings.ContainsAny(folder, `/\:*?"<>|`) {
		t.Fatalf("server folder was not cleaned for the local file system: %q", folder)
	}
	if fallback := sftpServerFolder(Host{Address: "10.0.0.5"}); fallback != "10.0.0.5" {
		t.Fatalf("server folder fallback = %q, want the address", fallback)
	}
	// A label of only dots cannot be a folder; the address takes over.
	if dotted := sftpServerFolder(Host{Label: "..", Address: "10.0.0.5"}); dotted != "10.0.0.5" {
		t.Fatalf("dotted label fallback = %q, want the address", dotted)
	}
	if empty := sftpServerFolder(Host{}); empty != "server" {
		t.Fatalf("a server with no label or address has folder %q, want %q", empty, "server")
	}
	// Labels that clean into the same text still get their own folders.
	first := sftpServerFolder(Host{Label: "a/b"})
	second := sftpServerFolder(Host{Label: `a\b`})
	if first == second {
		t.Fatalf("labels a/b and a\\b share the folder %q", first)
	}
}

func TestSafeLocalComponentRejectsDeviceNames(t *testing.T) {
	// Windows takes these for devices: the console names, COM/LPT 1-9, and
	// the three superscript digits it counts as numbers.
	for _, name := range []string{"COM¹", "LPT²", "com³.txt", "COM9", "NUL", "CONIN$", "CONOUT$", "con.txt"} {
		if got := sftpclient.SafeLocalComponent(name); !strings.HasPrefix(got, "_") {
			t.Errorf("SafeLocalComponent(%q) = %q, want the reserved-name underscore", name, got)
		}
	}
	// Superscripts 4-9 are not device names, and neither are longer stems:
	// ordinary downloads keep these names.
	for _, name := range []string{"COM⁴", "LPT⁵", "com⁶.log", "COM12", "com1x", "Com 1"} {
		if got := sftpclient.SafeLocalComponent(name); got != name {
			t.Errorf("SafeLocalComponent(%q) = %q, want it kept as it was", name, got)
		}
	}
}

func TestSFTPDownloadOrganizationConflictKeepsBoth(t *testing.T) {
	state, session, _, _ := openTestSFTP(t)
	view := session.files
	pinDownloadClock(t)
	directory := t.TempDir()
	state.sftpDownloadDirectory = directory
	state.sftpOrganizeDownloads = true
	day := organizedDayFolder(directory, session.host)
	if err := os.MkdirAll(day, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(day, "notes.txt"), []byte("mine"), 0o600); err != nil {
		t.Fatal(err)
	}
	clickSFTPRow(t, state, view, "notes.txt")
	state.Click(hitSFTPDownload)
	if view.dialog != sftpDialogDownloadConflict || view.downloadConflictName != "notes.txt" {
		t.Fatalf("organized conflict = dialog %v, name %q", view.dialog, view.downloadConflictName)
	}
	state.Click(hitSFTPDialogSubmit)
	waitDownloadCompleted(t, state, session, 1)
	if content, err := os.ReadFile(filepath.Join(day, "notes.txt")); err != nil || string(content) != "mine" {
		t.Fatalf("keep both replaced the original: %q, %v", content, err)
	}
	if content, err := os.ReadFile(filepath.Join(day, "notes (1).txt")); err != nil || string(content) != "hello world" {
		t.Fatalf("numbered organized copy = %q, %v", content, err)
	}
}

func TestSFTPDownloadOrganizationQueuesBatchIntoDay(t *testing.T) {
	state, session, _, _ := openTestSFTP(t)
	view := session.files
	pinDownloadClock(t)
	directory := t.TempDir()
	state.sftpDownloadDirectory = directory
	state.sftpOrganizeDownloads = true
	view.selectRow(sftpRowIndex(t, view, "notes.txt"), 0)
	view.selectRow(sftpRowIndex(t, view, "docs"), gfx.ModifierControl)
	state.Click(hitSFTPDownload)
	waitDownloadCompleted(t, state, session, 2)
	day := organizedDayFolder(directory, session.host)
	if content, err := os.ReadFile(filepath.Join(day, "notes.txt")); err != nil || string(content) != "hello world" {
		t.Fatalf("queued file = %q, %v", content, err)
	}
	if content, err := os.ReadFile(filepath.Join(day, "docs", "guide.md")); err != nil || string(content) != "guide\n" {
		t.Fatalf("queued folder = %q, %v", content, err)
	}
}

// The server and day levels are created under the download root itself; a
// symlink already sitting where one of them belongs must not carry the
// download outside the root, for a single file or a whole folder.
func TestSFTPDownloadOrganizationStaysInsideTheDownloadRoot(t *testing.T) {
	for _, test := range []struct{ level, entry, landed string }{
		{"server", "notes.txt", "notes.txt"},
		{"server", "docs", filepath.Join("docs", "guide.md")},
		{"day", "notes.txt", "notes.txt"},
		{"day", "docs", filepath.Join("docs", "guide.md")},
	} {
		t.Run(test.level+" folder "+test.entry, func(t *testing.T) {
			state, session, _, _ := openTestSFTP(t)
			view := session.files
			pinDownloadClock(t)
			directory := t.TempDir()
			outside := t.TempDir()
			state.sftpDownloadDirectory = directory
			state.sftpOrganizeDownloads = true
			link := filepath.Join(directory, sftpServerFolder(session.host))
			if test.level == "day" {
				if err := os.MkdirAll(link, 0o755); err != nil {
					t.Fatal(err)
				}
				link = filepath.Join(link, organizedTestDay)
			}
			if err := os.Symlink(outside, link); err != nil {
				t.Fatal(err)
			}
			clickSFTPRow(t, state, view, test.entry)
			state.Click(hitSFTPDownload)
			waitDownloadCompleted(t, state, session, 1)
			if content, err := os.ReadFile(filepath.Join(directory, filepath.FromSlash(test.landed))); err != nil || len(content) == 0 {
				t.Fatalf("the download did not stay in the root: %q, %v", content, err)
			}
			if entries, err := os.ReadDir(outside); err != nil || len(entries) != 0 {
				t.Fatalf("the organized download escaped the download root: %v, %v", entries, err)
			}
		})
	}
}

// A folder that cannot be made is told to the user: the download keeps to the
// root, and the notice says why the server and day folders are missing.
func TestSFTPDownloadOrganizationSaysWhyItFallsBack(t *testing.T) {
	state, session, _, _ := openTestSFTP(t)
	view := session.files
	pinDownloadClock(t)
	directory := t.TempDir()
	outside := t.TempDir()
	state.sftpDownloadDirectory = directory
	state.sftpOrganizeDownloads = true
	if err := os.Symlink(outside, filepath.Join(directory, sftpServerFolder(session.host))); err != nil {
		t.Skipf("this file system has no links: %v", err)
	}
	clickSFTPRow(t, state, view, "notes.txt")
	state.Click(hitSFTPDownload)
	waitDownloadCompleted(t, state, session, 1)
	if len(state.fileNotices.items) == 0 {
		t.Fatal("the fallback to the flat folder was not reported")
	}
	detail := state.fileNotices.items[0].detail
	if !strings.Contains(detail, sftpServerFolder(session.host)) || !strings.Contains(detail, directory) {
		t.Fatalf("the notice does not name the folder and the root: %q", detail)
	}
	if content, err := os.ReadFile(filepath.Join(directory, "notes.txt")); err != nil || string(content) != "hello world" {
		t.Fatalf("the download did not land in the root: %q, %v", content, err)
	}
}

// A download root that ends in a separator is still a root: its folders are
// made inside it and the download keeps its server and day.
func TestSFTPDownloadOrganizationKeepsARootWithASeparator(t *testing.T) {
	state, session, _, _ := openTestSFTP(t)
	view := session.files
	pinDownloadClock(t)
	directory := t.TempDir() + string(filepath.Separator)
	state.sftpDownloadDirectory = directory
	state.sftpOrganizeDownloads = true
	clickSFTPRow(t, state, view, "notes.txt")
	state.Click(hitSFTPDownload)
	waitDownloadCompleted(t, state, session, 1)
	want := filepath.Join(directory, sftpServerFolder(session.host), organizedTestDay, "notes.txt")
	if content, err := os.ReadFile(want); err != nil || string(content) != "hello world" {
		t.Fatalf("organized download = %q, %v; want it under %s", content, err, want)
	}
}

// The boundary holds when the folders are swapped for links after the batch
// was queued: the write is refused instead of landing outside the root.
func TestSFTPDownloadOrganizationRefusesALinkPlantedAfterQueueing(t *testing.T) {
	state, session, _, _ := openTestSFTP(t)
	view := session.files
	pinDownloadClock(t)
	directory := t.TempDir()
	outside := t.TempDir()
	state.sftpDownloadDirectory = directory
	state.sftpOrganizeDownloads = true
	server := sftpServerFolder(session.host)
	day := filepath.Join(directory, server, organizedTestDay)
	if err := os.MkdirAll(day, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(day, "notes.txt"), []byte("mine"), 0o600); err != nil {
		t.Fatal(err)
	}
	clickSFTPRow(t, state, view, "notes.txt")
	state.Click(hitSFTPDownload)
	if view.dialog != sftpDialogDownloadConflict {
		t.Fatalf("conflict dialog = %v, want the prompt", view.dialog)
	}
	// The server's folder becomes a link out of the root while the prompt is
	// open; the write that follows must not follow it.
	if err := os.RemoveAll(filepath.Join(directory, server)); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(directory, server)); err != nil {
		t.Fatal(err)
	}
	state.Click(hitSFTPDialogSubmit)
	waitSFTP(t, state, session, func(view *sftpView) bool {
		for _, transfer := range view.transfers {
			if transfer.State == sftpclient.TransferCompleted || transfer.State == sftpclient.TransferFailed {
				return true
			}
		}
		return false
	})
	for _, transfer := range view.transfers {
		if transfer.State == sftpclient.TransferCompleted {
			t.Fatal("the transfer wrote through a link out of the root")
		}
	}
	if entries, err := os.ReadDir(outside); err != nil || len(entries) != 0 {
		t.Fatalf("the download followed a link out of the root: %v, %v", entries, err)
	}
}

// A batch confirmed after midnight lands under the new day, and the new day's
// destinations are asked about again instead of silently replacing files there.
func TestSFTPDownloadOrganizationConflictRejudgesAfterMidnight(t *testing.T) {
	state, session, _, _ := openTestSFTP(t)
	view := session.files
	advance := advanceableDownloadClock(t)
	directory := t.TempDir()
	state.sftpDownloadDirectory = directory
	state.sftpOrganizeDownloads = true
	server := sftpServerFolder(session.host)
	days := map[string]string{
		organizedTestDay: filepath.Join(directory, server, organizedTestDay),
		organizedNextDay: filepath.Join(directory, server, organizedNextDay),
	}
	for day, folder := range days {
		if err := os.MkdirAll(folder, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(folder, "notes.txt"), []byte(day), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	clickSFTPRow(t, state, view, "notes.txt")
	state.Click(hitSFTPDownload)
	if view.dialog != sftpDialogDownloadConflict || view.downloadConflictCount != 1 {
		t.Fatalf("first-day conflict = dialog %v, count %d", view.dialog, view.downloadConflictCount)
	}
	advance(time.Date(2026, 12, 8, 0, 0, 30, 0, time.Local))
	state.Click(hitSFTPDialogSubmit)
	if view.dialog != sftpDialogDownloadConflict || view.downloadConflictCount != 1 {
		t.Fatalf("after midnight = dialog %v, count %d; the new day was not asked about", view.dialog, view.downloadConflictCount)
	}
	state.Click(hitSFTPDialogSubmit)
	waitDownloadCompleted(t, state, session, 1)
	if content, err := os.ReadFile(filepath.Join(days[organizedTestDay], "notes.txt")); err != nil || string(content) != organizedTestDay {
		t.Fatalf("the first day's file changed: %q, %v", content, err)
	}
	if content, err := os.ReadFile(filepath.Join(days[organizedNextDay], "notes.txt")); err != nil || string(content) != organizedNextDay {
		t.Fatalf("the new day's file changed: %q, %v", content, err)
	}
	if content, err := os.ReadFile(filepath.Join(days[organizedNextDay], "notes (1).txt")); err != nil || string(content) != "hello world" {
		t.Fatalf("numbered copy after midnight = %q, %v", content, err)
	}
}

// The organization is a policy of the default Download only: an explicit
// destination (Download Here, a save dialog) is used exactly as chosen.
func TestSFTPDownloadOrganizationLeavesExplicitDestinationsAlone(t *testing.T) {
	state, session, _, _ := openTestSFTP(t)
	view := session.files
	pinDownloadClock(t)
	directory := t.TempDir()
	state.sftpDownloadDirectory = directory
	state.sftpOrganizeDownloads = true

	view.lfolder.path = directory
	clickSFTPRow(t, state, view, "notes.txt")
	state.downloadHere(view)
	waitDownloadCompleted(t, state, session, 1)
	if content, err := os.ReadFile(filepath.Join(directory, "notes.txt")); err != nil || string(content) != "hello world" {
		t.Fatalf("download here = %q, %v; want the shown folder", content, err)
	}
	if _, err := os.Stat(filepath.Join(directory, sftpServerFolder(session.host))); !os.IsNotExist(err) {
		t.Fatalf("download here organized itself: %v", err)
	}

	// The single-file save dialog names the file itself; the day folders do
	// not apply to it.
	state.sftpDownloadDirectory = ""
	chosen := filepath.Join(directory, "chosen.zip")
	state.options.SaveFile = func(app.SaveFileOptions) (string, error) { return chosen, nil }
	// Select directly: a finished transfer may re-list the folder in the
	// background and clear a row click's selection.
	view.selectRow(sftpRowIndex(t, view, "notes.txt"), 0)
	state.Click(hitSFTPDownload)
	waitSFTP(t, state, session, func(view *sftpView) bool {
		_, err := os.Stat(chosen)
		return err == nil
	})
	if content, err := os.ReadFile(chosen); err != nil || string(content) != "hello world" {
		t.Fatalf("saved download = %q, %v; want it at the chosen path", content, err)
	}
	if _, err := os.Stat(filepath.Join(directory, sftpServerFolder(session.host))); !os.IsNotExist(err) {
		t.Fatalf("the save dialog organized itself: %v", err)
	}
}

// A batch confirmed after midnight is rebuilt under the same constrained
// policy, and an overwrite granted for yesterday's files does not carry over:
// with nothing in the new day, the default no-overwrite policy applies.
func TestResolvedDownloadBatchCrossDayUsesTheDefaultPolicy(t *testing.T) {
	state, session, _, _ := openTestSFTP(t)
	advance := advanceableDownloadClock(t)
	base := t.TempDir()
	server := sftpServerFolder(session.host)
	requests := []sftpDownloadRequest{{
		view: session.files, remoteDir: "/home/test", entry: sftpclient.Entry{Name: "notes.txt", Mode: 0o644},
		localPath:    filepath.Join(base, server, organizedTestDay, "notes.txt"),
		policy:       sftpclient.ExistingReplace,
		organizeBase: base, serverFolder: server, day: organizedTestDay, downloadRoot: base,
	}}
	advance(time.Date(2026, 12, 8, 0, 0, 30, 0, time.Local))
	batch, conflicts, _, err := state.resolvedDownloadBatch(requests, true)
	if err != nil || conflicts != 0 {
		t.Fatalf("cross-day batch = %d conflicts, %v", conflicts, err)
	}
	if batch[0].policy != sftpclient.ExistingFail {
		t.Fatalf("cross-day replacement policy = %v, want the default no-overwrite", batch[0].policy)
	}
	want := filepath.Join(base, server, organizedNextDay, "notes.txt")
	if batch[0].localPath != want {
		t.Fatalf("cross-day destination = %q, want %s", batch[0].localPath, want)
	}
}

// The new day's destinations are judged again: a file waiting there is a
// conflict the user has to answer for.
func TestResolvedDownloadBatchCrossDayRejudgesConflicts(t *testing.T) {
	state, session, _, _ := openTestSFTP(t)
	advance := advanceableDownloadClock(t)
	base := t.TempDir()
	server := sftpServerFolder(session.host)
	nextDay := filepath.Join(base, server, organizedNextDay)
	if err := os.MkdirAll(nextDay, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(nextDay, "notes.txt"), []byte("theirs"), 0o600); err != nil {
		t.Fatal(err)
	}
	requests := []sftpDownloadRequest{{
		view: session.files, remoteDir: "/home/test", entry: sftpclient.Entry{Name: "notes.txt", Mode: 0o644},
		localPath:    filepath.Join(base, server, organizedTestDay, "notes.txt"),
		organizeBase: base, serverFolder: server, day: organizedTestDay, downloadRoot: base,
	}}
	advance(time.Date(2026, 12, 8, 0, 0, 30, 0, time.Local))
	batch, conflicts, first, err := state.resolvedDownloadBatch(requests, true)
	if err != nil || conflicts != 1 || first != "notes.txt" {
		t.Fatalf("cross-day conflicts = %d %q, %v; want one for notes.txt", conflicts, first, err)
	}
	if batch[0].localPath != filepath.Join(nextDay, "notes.txt") {
		t.Fatalf("re-asked destination = %q", batch[0].localPath)
	}
}

// A new day whose folders cannot be made safely stops the batch rather than
// writing somewhere the user did not ask for.
func TestResolvedDownloadBatchCrossDayRefusesAnUnsafeFolder(t *testing.T) {
	state, session, _, _ := openTestSFTP(t)
	advance := advanceableDownloadClock(t)
	base := t.TempDir()
	outside := t.TempDir()
	server := sftpServerFolder(session.host)
	if err := os.MkdirAll(filepath.Join(base, server), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(base, server, organizedNextDay)); err != nil {
		t.Skipf("this file system has no links: %v", err)
	}
	requests := []sftpDownloadRequest{{
		view: session.files, remoteDir: "/home/test", entry: sftpclient.Entry{Name: "notes.txt", Mode: 0o644},
		localPath:    filepath.Join(base, server, organizedTestDay, "notes.txt"),
		organizeBase: base, serverFolder: server, day: organizedTestDay, downloadRoot: base,
	}}
	advance(time.Date(2026, 12, 8, 0, 0, 30, 0, time.Local))
	if _, _, _, err := state.resolvedDownloadBatch(requests, false); err == nil {
		t.Fatal("a batch crossing into a linked day folder was accepted")
	}
	if entries, err := os.ReadDir(outside); err != nil || len(entries) != 0 {
		t.Fatalf("the batch reached outside the root: %v, %v", entries, err)
	}
}

// When the day changes while the conflict dialog is open and the new day's
// folders cannot be made safely, the batch stops: no panic, nothing queued,
// nothing outside the root, and a notice that says nothing was downloaded.
func TestSFTPDownloadOrganizationCrossDayFailureStopsWithAnHonestNotice(t *testing.T) {
	state, session, _, _ := openTestSFTP(t)
	view := session.files
	advance := advanceableDownloadClock(t)
	base := t.TempDir()
	outside := t.TempDir()
	state.sftpDownloadDirectory = base
	state.sftpOrganizeDownloads = true
	server := sftpServerFolder(session.host)
	day1 := filepath.Join(base, server, organizedTestDay)
	if err := os.MkdirAll(day1, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(day1, "notes.txt"), []byte("mine"), 0o600); err != nil {
		t.Fatal(err)
	}
	clickSFTPRow(t, state, view, "notes.txt")
	state.Click(hitSFTPDownload)
	if view.dialog != sftpDialogDownloadConflict {
		t.Fatalf("conflict dialog = %v, want the prompt", view.dialog)
	}
	// The day the confirmation crosses into cannot be made: its folder is a
	// link out of the root.
	if err := os.Symlink(outside, filepath.Join(base, server, organizedNextDay)); err != nil {
		t.Skipf("this file system has no links: %v", err)
	}
	advance(time.Date(2026, 12, 8, 0, 0, 30, 0, time.Local))
	state.Click(hitSFTPDialogSubmit)
	if view.dialog != sftpDialogNone {
		t.Fatalf("the dialog stayed open: %v", view.dialog)
	}
	if len(view.transfers) != 0 {
		t.Fatalf("a batch that could not be organized was queued: %+v", view.transfers)
	}
	if entries, err := os.ReadDir(outside); err != nil || len(entries) != 0 {
		t.Fatalf("the batch reached outside the root: %v, %v", entries, err)
	}
	if len(state.fileNotices.items) != 1 {
		t.Fatalf("notices = %d, want the one that explains the stop", len(state.fileNotices.items))
	}
	detail := state.fileNotices.items[0].detail
	if !strings.Contains(detail, "nothing was downloaded") {
		t.Fatalf("the notice claims a fallback that did not happen: %q", detail)
	}
	if !strings.Contains(detail, server) || !strings.Contains(detail, base) {
		t.Fatalf("the notice does not name the server and the root: %q", detail)
	}
}

// A resumed organized download keeps its root: a link planted while the
// connection was gone does not let the resumed write escape.
func TestOrganizedDownloadResumeKeepsItsRoot(t *testing.T) {
	state, session, _, _ := openTestSFTP(t)
	view := session.files
	if view.transferHost == nil {
		t.Fatal("the test view has no transfer host")
	}
	base := t.TempDir()
	outside := t.TempDir()
	server := sftpServerFolder(session.host)
	if err := os.MkdirAll(filepath.Join(outside, organizedTestDay), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(base, server)); err != nil {
		t.Skipf("this file system has no links: %v", err)
	}
	destination := filepath.Join(base, server, organizedTestDay, "notes.txt")
	state.transfers.entries = append(state.transfers.entries, transferEntry{
		host: view.transferHost,
		snapshot: sftpclient.TransferSnapshot{
			Operation:   sftpclient.OperationDownload,
			Source:      "/home/test/notes.txt",
			Destination: destination,
			LocalRoot:   base,
			State:       sftpclient.TransferInterrupted,
		},
	})
	state.transfers.interrupted = 1
	state.resumeInterruptedTransfers(view)
	waitSFTP(t, state, session, func(view *sftpView) bool {
		for _, transfer := range view.transfers {
			if transfer.State == sftpclient.TransferFailed || transfer.State == sftpclient.TransferCompleted {
				return true
			}
		}
		return false
	})
	for _, transfer := range view.transfers {
		if transfer.State == sftpclient.TransferCompleted {
			t.Fatal("the resumed download wrote through a link out of the root")
		}
		if transfer.LocalRoot != base {
			t.Fatalf("the resumed transfer lost its root: %q", transfer.LocalRoot)
		}
	}
	if entries, err := os.ReadDir(filepath.Join(outside, organizedTestDay)); err != nil || len(entries) != 0 {
		t.Fatalf("the resumed download escaped the root: %v, %v", entries, err)
	}
}
