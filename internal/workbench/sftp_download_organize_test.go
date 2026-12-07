// Modified for pshell in 2026 under the Apache License, Version 2.0.

package workbench

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/vivaui/viva/gfx"
)

const organizedTestDay = "2026-12-07"

// pinDownloadClock keeps the organized day folder predictable, restoring the
// real clock when the test ends.
func pinDownloadClock(t *testing.T) {
	t.Helper()
	sftpDownloadClock = func() time.Time { return time.Date(2026, 12, 7, 9, 30, 0, 0, time.Local) }
	t.Cleanup(func() { sftpDownloadClock = time.Now })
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
	if empty := sftpServerFolder(Host{}); empty == "" {
		t.Fatal("a server with no label or address has no folder name")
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
