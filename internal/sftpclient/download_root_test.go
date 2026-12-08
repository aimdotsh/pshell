package sftpclient

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// A download that organizes itself writes inside its root: a link planted
// where one of the folders belongs must not carry the file out of it.
func TestDownloadWithinRefusesAFolderThatLeavesTheRoot(t *testing.T) {
	worker, root := newProtocolWorker(t)
	remotePath := filepath.Join(root, "payload.txt")
	if err := os.WriteFile(remotePath, []byte("inside"), 0o600); err != nil {
		t.Fatal(err)
	}
	downloadRoot := t.TempDir()
	outside := t.TempDir()
	if err := os.Symlink(outside, filepath.Join(downloadRoot, "server")); err != nil {
		t.Skipf("this file system has no links: %v", err)
	}
	id, queued := worker.QueueDownloadWithin("payload.txt", filepath.Join(downloadRoot, "server", "day", "payload.txt"), downloadRoot, false, ExistingFail)
	result := queueResult(t, id, queued, worker)
	if result.Err == nil {
		t.Fatal("the download wrote through a link out of its root")
	}
	if entries, err := os.ReadDir(outside); err != nil || len(entries) != 0 {
		t.Fatalf("the download escaped its root: %v, %v", entries, err)
	}
}

// The same download lands in the root when its folders are real.
func TestDownloadWithinWritesInsideItsRoot(t *testing.T) {
	worker, root := newProtocolWorker(t)
	remotePath := filepath.Join(root, "payload.txt")
	if err := os.WriteFile(remotePath, []byte("inside"), 0o600); err != nil {
		t.Fatal(err)
	}
	downloadRoot := t.TempDir()
	target := filepath.Join(downloadRoot, "server", "day", "payload.txt")
	id, queued := worker.QueueDownloadWithin("payload.txt", target, downloadRoot, false, ExistingFail)
	result := queueResult(t, id, queued, worker)
	if result.Err != nil || result.Bytes != int64(len("inside")) {
		t.Fatalf("download result = %+v", result)
	}
	got, err := os.ReadFile(target)
	if err != nil || string(got) != "inside" {
		t.Fatalf("downloaded file = %q, %v", got, err)
	}
}

// An ancestor swapped for a link that points at an existing outside folder
// must not pass just because the deeper folder is already there.
func TestDownloadWithinRefusesAnAncestorLinkEvenWhenTheTargetExists(t *testing.T) {
	worker, root := newProtocolWorker(t)
	remoteDir := filepath.Join(root, "payload")
	if err := os.MkdirAll(remoteDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(remoteDir, "inside.txt"), []byte("inside"), 0o600); err != nil {
		t.Fatal(err)
	}
	downloadRoot := t.TempDir()
	outside := t.TempDir()
	// The folder the download would write into already exists outside the root.
	if err := os.MkdirAll(filepath.Join(outside, "day", "payload"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(downloadRoot, "server")); err != nil {
		t.Skipf("this file system has no links: %v", err)
	}
	target := filepath.Join(downloadRoot, "server", "day", "payload")
	id, queued := worker.QueueDownloadWithin("payload", target, downloadRoot, true, ExistingFail)
	result := queueResult(t, id, queued, worker)
	if result.Err == nil {
		t.Fatal("a recursive download wrote through an ancestor link out of the root")
	}
	if entries, err := os.ReadDir(filepath.Join(outside, "day", "payload")); err != nil || len(entries) != 0 {
		t.Fatalf("the download escaped the root: %v, %v", entries, err)
	}
}

// A remote directory that holds a link still downloads inside a real root: the
// link is made inside the root and reaches nothing outside it.
func TestDownloadWithinKeepsALinkMemberInsideTheRoot(t *testing.T) {
	worker, root := newProtocolWorker(t)
	remoteDir := filepath.Join(root, "payload")
	if err := os.MkdirAll(remoteDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(remoteDir, "inside.txt"), []byte("inside"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("inside.txt", filepath.Join(remoteDir, "shortcut")); err != nil {
		t.Skipf("this file system has no links: %v", err)
	}
	downloadRoot := t.TempDir()
	target := filepath.Join(downloadRoot, "server", "day", "payload")
	id, queued := worker.QueueDownloadWithin("payload", target, downloadRoot, true, ExistingFail)
	result := queueResult(t, id, queued, worker)
	if result.Err != nil {
		t.Fatalf("a recursive download with a link member = %+v", result)
	}
	linkPath := filepath.Join(target, "shortcut")
	link, err := os.Readlink(linkPath)
	if err != nil || link != "inside.txt" {
		t.Fatalf("the link member = %q, %v; want it inside the root", link, err)
	}
}

// The SCP download path keeps the same boundary: a file or folder reached
// through a link that leaves the root is refused.
func TestSCPDownloadKeepsItsRoot(t *testing.T) {
	worker := NewWorker(func() (Remote, error) { return nil, errors.New("unused") }, nil)
	t.Cleanup(worker.Close)
	root := t.TempDir()
	outside := t.TempDir()
	if err := os.MkdirAll(filepath.Join(outside, "day"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(root, "server")); err != nil {
		t.Skipf("this file system has no links: %v", err)
	}
	fileTarget := filepath.Join(root, "server", "day", "payload.txt")
	fileDownload := &scpDownloader{worker: worker, next: request{local: fileTarget, localRoot: root, policy: ExistingFail}}
	if _, err := fileDownload.File(".", 0o644, time.Now(), 3); err == nil {
		t.Fatal("the SCP file was opened through a link out of the root")
	}
	dirTarget := filepath.Join(root, "server", "day")
	dirDownload := &scpDownloader{worker: worker, next: request{local: dirTarget, localRoot: root, policy: ExistingFail}}
	if err := dirDownload.Dir(".", 0o755, time.Time{}); err == nil {
		t.Fatal("the SCP folder was accepted through a link out of the root")
	}
	if entries, err := os.ReadDir(filepath.Join(outside, "day")); err != nil || len(entries) != 0 {
		t.Fatalf("the SCP download reached outside the root: %v, %v", entries, err)
	}
}
