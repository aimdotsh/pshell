package sftpclient

import (
	"os"
	"path/filepath"
	"testing"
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
