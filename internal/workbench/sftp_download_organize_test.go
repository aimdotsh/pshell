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

func TestSafeLocalComponentRejectsSuperscriptDeviceNames(t *testing.T) {
	for _, name := range []string{"COM¹", "LPT²", "com³.txt", "COM9", "NUL"} {
		if got := sftpclient.SafeLocalComponent(name); !strings.HasPrefix(got, "_") {
			t.Errorf("SafeLocalComponent(%q) = %q, want the reserved-name underscore", name, got)
		}
	}
	for _, name := range []string{"com1x", "COM12", "Com 1"} {
		if got := sftpclient.SafeLocalComponent(name); strings.HasPrefix(got, "_") {
			t.Errorf("SafeLocalComponent(%q) = %q, want it kept", name, got)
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
		{"server folder", "notes.txt", "notes.txt"},
		{"server folder", "docs", filepath.Join("docs", "guide.md")},
		{"day folder", "notes.txt", "notes.txt"},
		{"day folder", "docs", filepath.Join("docs", "guide.md")},
	} {
		t.Run(test.level+" "+test.entry, func(t *testing.T) {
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
