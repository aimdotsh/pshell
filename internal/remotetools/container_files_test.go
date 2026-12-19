package remotetools

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestContainerFilesGuard(t *testing.T) {
	r := &fixedRunner{}
	c := Container{ID: "0123456789ab", State: "running"}
	for _, name := range []string{"", "a", "/../a", "/a\x00", "/bad\n"} {
		if _, err := ReadContainerFile(t.Context(), r, c, name); err == nil {
			t.Fatal(name)
		}
	}
	for _, bad := range []Container{{ID: c.ID, State: "paused"}, {ID: "0123456789ab; echo", State: "running"}} {
		if _, err := ListContainerFiles(t.Context(), r, bad, "/"); err == nil {
			t.Fatal(bad)
		}
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	ReadContainerFile(ctx, r, c, "/a")
	ListContainerFiles(t.Context(), ForSystem(r, "windows"), c, "/")
	if r.asked != "" {
		t.Fatal(r.asked)
	}
	for _, data := range []string{"f..\x00", "f../a\x00", "dabc", "xr\x00"} {
		r.output = data
		if _, err := ListContainerFiles(t.Context(), r, c, "/"); err == nil {
			t.Fatal(data)
		}
	}
	r.output = "fabc\x00d.abc\x00"
	files, err := ListContainerFiles(t.Context(), r, c, "/")
	if err != nil || len(files) != 2 || !files[0].Directory || files[0].Name != ".abc" {
		t.Fatal(files, err)
	}
}

// Simulate the host and container shells without starting any container engine.
func TestContainerFilesPathRoundtrip(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("POSIX fixture")
	}
	dir := t.TempDir()
	name := ".it' s $(echo BAD); *"
	file := filepath.Join(dir, name)
	if err := os.WriteFile(file, []byte("a\x00b"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(file, filepath.Join(dir, "link")); err != nil {
		t.Fatal(err)
	}
	r := &fixedRunner{}
	c := Container{ID: "0123456789ab", State: "running"}
	run := func() string {
		if !strings.HasPrefix(r.asked, "docker exec "+c.ID+" /bin/sh ") {
			t.Fatal(r.asked)
		}
		cmd := exec.CommandContext(t.Context(), "/bin/sh", "-c", "docker() { shift 2; \"$@\"; }; "+r.asked)
		cmd.Dir = dir
		out, err := cmd.Output()
		if err != nil {
			t.Fatal(err)
		}
		return string(out)
	}
	ListContainerFiles(t.Context(), r, c, dir)
	if got := run(); got != "f"+name+"\x00" {
		t.Fatal(got)
	}
	ReadContainerFile(t.Context(), r, c, file)
	if got := run(); got != "a\x00b" {
		t.Fatal(got)
	}
}
