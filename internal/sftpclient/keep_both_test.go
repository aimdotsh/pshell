package sftpclient

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestKeepBothNames(t *testing.T) {
	for name, want := range map[string]string{"name.ext": "name (1).ext", "name": "name (1)", ".bashrc": ".bashrc (1)", "archive.tar.gz": "archive.tar (1).gz", "name (1).txt": "name (2).txt", ".env.local": ".env (1).local"} {
		if got := numberedCopy(name, 1); got != want {
			t.Errorf("%s: got %s, want %s", name, got, want)
		}
	}
}

func TestKeepBothExclusiveRace(t *testing.T) {
	original := filepath.Join(t.TempDir(), "file")
	got, err := createCopy(original, false, os.Lstat, func(candidate string) error {
		if candidate == original {
			if err := os.WriteFile(candidate, []byte("race"), 0600); err != nil {
				t.Fatal(err)
			}
		}
		f, err := os.OpenFile(candidate, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
		if err != nil {
			return err
		}
		return f.Close()
	})
	if err != nil || got != original+" (1)" {
		t.Fatalf("%q: %v", got, err)
	}
	checkCopy(t, original, "race")
	_, err = createCopy("file", true, os.Lstat, func(string) error { return os.ErrExist })
	if err == nil || !strings.Contains(err.Error(), "1000") {
		t.Fatal(err)
	}
}

func writeCopy(t *testing.T, name, content string) {
	t.Helper()
	if err := os.WriteFile(name, []byte(content), 0600); err != nil {
		t.Fatal(err)
	}
}
func checkCopy(t *testing.T, name, content string) {
	t.Helper()
	if got, err := os.ReadFile(name); err != nil || string(got) != content {
		t.Fatalf("%s: %q, %v; want %q", name, got, err, content)
	}
}

func TestKeepBothTransfers(t *testing.T) {
	w, root := newProtocolWorker(t)
	local := t.TempDir()
	source := filepath.Join(local, "source")
	writeCopy(t, source, "new")
	for _, dir := range []string{root, local} {
		writeCopy(t, filepath.Join(dir, "a.txt"), "original")
		writeCopy(t, filepath.Join(dir, "a (1).txt"), "first")
	}
	remotePart := filepath.Join(root, remotePartialPath("a.txt", source))
	target := filepath.Join(local, "a.txt")
	writeCopy(t, remotePart, "partial")
	writeCopy(t, localPartialPath(target), "partial")
	id, ok := w.QueueUpload(source, "a.txt", false, ExistingKeepBoth)
	if r := queueResult(t, id, ok, w); r.Err != nil {
		t.Fatal(r.Err)
	}
	if got := snapshotOf(w, id).Destination; got != "a (2).txt" {
		t.Fatal(got)
	}
	id, ok = w.QueueDownload("a (2).txt", target, false, ExistingKeepBoth)
	if r := queueResult(t, id, ok, w); r.Err != nil {
		t.Fatal(r.Err)
	}
	if got := snapshotOf(w, id).Destination; got != filepath.Join(local, "a (2).txt") {
		t.Fatal(got)
	}
	for _, dir := range []string{root, local} {
		checkCopy(t, filepath.Join(dir, "a.txt"), "original")
		checkCopy(t, filepath.Join(dir, "a (1).txt"), "first")
		checkCopy(t, filepath.Join(dir, "a (2).txt"), "new")
	}
	checkCopy(t, remotePart, "partial")
	checkCopy(t, localPartialPath(target), "partial")
}

func TestKeepBothMerge(t *testing.T) {
	w, root := newProtocolWorker(t)
	root = filepath.Join(root, "project")
	if err := os.Mkdir(root, 0700); err != nil {
		t.Fatal(err)
	}
	local := t.TempDir()
	writeCopy(t, filepath.Join(local, "a"), "new")
	writeCopy(t, filepath.Join(root, "a"), "old")
	id, ok := w.QueueUpload(local, "project", true, ExistingKeepBoth)
	if r := queueResult(t, id, ok, w); r.Err != nil {
		t.Fatal(r.Err)
	}
	checkCopy(t, filepath.Join(root, "a"), "old")
	checkCopy(t, filepath.Join(root, "a (1)"), "new")
	if err := os.Remove(filepath.Join(root, "a (1)")); err != nil {
		t.Fatal(err)
	}
	id, ok = w.QueueDownload("project", local, true, ExistingKeepBoth)
	if r := queueResult(t, id, ok, w); r.Err != nil {
		t.Fatal(r.Err)
	}
	checkCopy(t, filepath.Join(local, "a"), "new")
	checkCopy(t, filepath.Join(local, "a (1)"), "old")
	if got := snapshotOf(w, id).LastCopy; got != filepath.Join(local, "a (1)") {
		t.Fatal(got)
	}
}

func TestKeepBothLinks(t *testing.T) {
	requireSymlinkSupport(t)
	w, root := newProtocolWorker(t)
	root = filepath.Join(root, "project")
	if err := os.Mkdir(root, 0700); err != nil {
		t.Fatal(err)
	}
	local := t.TempDir()
	if err := os.Symlink("target", filepath.Join(local, "link")); err != nil {
		t.Fatal(err)
	}
	writeCopy(t, filepath.Join(root, "link"), "old")
	id, ok := w.QueueUpload(local, "project", true, ExistingKeepBoth)
	if r := queueResult(t, id, ok, w); r.Err != nil {
		t.Fatal(r.Err)
	}
	if got := snapshotOf(w, id).LastCopy; got != "project/link (1)" {
		t.Fatal(got)
	}
	checkCopy(t, filepath.Join(root, "link"), "old")
	if got, err := os.Readlink(filepath.Join(root, "link (1)")); err != nil || got != "target" {
		t.Fatalf("%q %v", got, err)
	}
	if err := w.putLocalLink(0, filepath.Join(local, "link"), "new", "", ExistingKeepBoth); err != nil {
		t.Fatal(err)
	}
	for name, want := range map[string]string{"link": "target", "link (1)": "new"} {
		if got, err := os.Readlink(filepath.Join(local, name)); err != nil || got != want {
			t.Fatalf("%q %v", got, err)
		}
	}
}

func TestKeepBothSCPRefusesBeforeIO(t *testing.T) {
	w := new(Worker)
	for _, run := range []func(*scpRemote, request, uint64) (int, int64, int64, error){w.scpUpload, w.scpDownload} {
		if _, _, _, err := run(nil, request{policy: ExistingKeepBoth}, 0); err == nil || !strings.Contains(err.Error(), "SFTP") {
			t.Fatal(err)
		}
	}
}

func TestKeepBothRetryDoesNotAdoptOriginalPartial(t *testing.T) {
	w, root := newProtocolWorker(t)
	target := filepath.Join(t.TempDir(), "file")
	writeCopy(t, target, "original")
	writeCopy(t, localPartialPath(target), "prefix")
	id, ok := w.QueueDownload("missing", target, false, ExistingKeepBoth)
	if r := queueResult(t, id, ok, w); r.Err == nil {
		t.Fatal("expected missing source")
	}
	writeCopy(t, filepath.Join(root, "missing"), "new")
	r := queueResult(t, id, w.Retry(id, ExistingResume), w)
	if r.Err != nil || r.Destination != target+" (1)" || len(r.RenamedPaths) != 1 || r.RenamedPaths[0] != r.Destination {
		t.Fatalf("retry: %+v", r)
	}
	checkCopy(t, target, "original")
	checkCopy(t, localPartialPath(target), "prefix")
	checkCopy(t, r.Destination, "new")
}
