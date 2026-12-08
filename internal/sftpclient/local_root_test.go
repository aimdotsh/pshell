package sftpclient

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

// A folder the caller owns is made inside the download root without
// following links: a link planted where the folder belongs is refused
// instead of taking the write out of the root.
func TestPrepareLocalFolderRefusesALinkInsideTheRoot(t *testing.T) {
	root := t.TempDir()
	outside := t.TempDir()
	if err := os.Symlink(outside, filepath.Join(root, "server")); err != nil {
		t.Skipf("this file system has no links: %v", err)
	}
	if err := PrepareLocalFolder(filepath.Join(root, "server", "day"), root, 0o755); err == nil {
		t.Fatal("a folder behind a link was created inside the root")
	}
	if entries, err := os.ReadDir(outside); err != nil || len(entries) != 0 {
		t.Fatalf("the folder was made outside the root: %v, %v", entries, err)
	}
}

// Another transfer may have made the same folder first; the folder is used
// once it has been checked, not written off as a failure.
func TestPrepareLocalFolderAcceptsAFolderMadeConcurrently(t *testing.T) {
	root := t.TempDir()
	server := filepath.Join(root, "server")
	if err := os.Mkdir(server, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := PrepareLocalFolder(filepath.Join(server, "day"), root, 0o755); err != nil {
		t.Fatalf("an existing folder was refused: %v", err)
	}
	if info, err := os.Stat(filepath.Join(server, "day")); err != nil || !info.IsDir() {
		t.Fatalf("the day's folder = %+v, %v", info, err)
	}
}

// The containment check is component-wise: a root that is a volume root holds
// its descendants, and a path outside the root is refused.
func TestPathWithinRootKeepsAVolumeRoot(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the volume root of this platform is not the path separator")
	}
	if !PathWithinRoot(string(filepath.Separator), filepath.Join(string(filepath.Separator), "tmp")) {
		t.Fatal("a volume root must hold its descendants")
	}
	if PathWithinRoot("/tmp", "/etc") {
		t.Fatal("a path outside the root was taken for one inside it")
	}
	if !PathWithinRoot("/tmp", "/tmp/inside") {
		t.Fatal("a descendant of the root was taken for one outside it")
	}
	if PathWithinRoot("/tmp", "/tmp/../etc") {
		t.Fatal("a path that leaves the root was taken for one inside it")
	}
}

// A dangling link exists but leads nowhere: it must not be mistaken for a
// folder that is simply not there yet.
func TestPathWithinRootRefusesADanglingLink(t *testing.T) {
	root := t.TempDir()
	dangling := filepath.Join(root, "dangling")
	if err := os.Symlink(filepath.Join(root, "nowhere"), dangling); err != nil {
		t.Skipf("this file system has no links: %v", err)
	}
	if PathWithinRoot(root, dangling) {
		t.Fatal("a dangling link was taken for a path inside the root")
	}
}
