// Modified for pshell in 2026 under the Apache License, Version 2.0.

package workbench

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"pshell/internal/sftpclient"
	"pshell/internal/sshconn"
)

// runArchiveCommand executes a generated compress command the way the server
// would: through a shell, in the folder whose children are the selection.
func runPackedCommand(t *testing.T, workingDirectory, command string) ([]byte, error) {
	t.Helper()
	sh, err := exec.LookPath("sh")
	if err != nil {
		t.Skip("no shell to run the archive command")
	}
	run := exec.Command(sh, "-c", command)
	run.Dir = workingDirectory
	return run.CombinedOutput()
}

// runPackedCommandInput executes a generated command the way the server would,
// with a member list on its standard input.
func runPackedCommandInput(t *testing.T, workingDirectory, command string, input []byte) ([]byte, error) {
	t.Helper()
	sh, err := exec.LookPath("sh")
	if err != nil {
		t.Skip("no shell to run the archive command")
	}
	run := exec.Command(sh, "-c", command)
	run.Dir = workingDirectory
	run.Stdin = bytes.NewReader(input)
	return run.CombinedOutput()
}

// packedMembers lists an archive's member base names.
func packedMembers(t *testing.T, path string, kind archiveKind) []string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	switch kind {
	case archiveZip:
		reader, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
		if err != nil {
			t.Fatalf("the zip archive is not readable: %v", err)
		}
		for _, file := range reader.File {
			names = append(names, filepath.Base(file.Name))
		}
	case archiveTar:
		gzipReader, err := gzip.NewReader(bytes.NewReader(data))
		if err != nil {
			t.Fatalf("the tar archive is not readable: %v", err)
		}
		tarReader := tar.NewReader(gzipReader)
		for {
			header, err := tarReader.Next()
			if err != nil {
				break
			}
			names = append(names, filepath.Base(header.Name))
		}
	}
	return names
}

// The generated command must pack exactly the selection: awkward names stay
// literal members (a lone dash, ZIP wildcard characters, spaces, quotes,
// Chinese), and nothing else joins them. Both delivery shapes run for real:
// the member list quoted into the command, and the list on standard input.
func TestCompressCommandPacksTheSelectedMembers(t *testing.T) {
	root := t.TempDir()
	source := filepath.Join(root, "src")
	if err := os.Mkdir(source, 0o755); err != nil {
		t.Fatal(err)
	}
	names := []string{"-", "a*b.txt", `中文 "q" 's'.txt`, "sp ace.txt"}
	for index, name := range names {
		body := strings.Repeat(name, index+1)
		if err := os.WriteFile(filepath.Join(source, name), []byte(body), 0o644); err != nil {
			t.Skipf("this file system rejects %q: %v", name, err)
		}
	}
	if _, err := exec.LookPath("tar"); err != nil {
		t.Skip("no tar to verify the members")
	}
	var sources []string
	for _, entry := range names {
		sources = append(sources, filepath.Join(source, entry))
	}
	for _, kind := range []archiveKind{archiveTar, archiveZip} {
		for _, onInput := range []bool{false, true} {
			name, suffix := "bundle.tar.gz", "inline"
			if kind == archiveZip {
				name, suffix = "bundle.zip", "inline"
				if _, err := exec.LookPath("zip"); err != nil {
					continue
				}
			}
			if onInput {
				suffix = "on stdin"
			}
			destination := filepath.Join(root, name)
			var output []byte
			var err error
			if onInput {
				plan, planErr := compressArchivePlan(sources, destination, true)
				if planErr != nil {
					t.Fatalf("%s %s: %v", name, suffix, planErr)
				}
				output, err = runPackedCommandInput(t, root, plan.command, plan.input)
			} else {
				output, err = runPackedCommand(t, root, compressCommandFor(sources, destination))
			}
			if err != nil {
				t.Fatalf("%s %s: %v\n%s", name, suffix, err, output)
			}
			members := packedMembers(t, destination, kind)
			if len(members) != len(names) {
				t.Fatalf("%s %s holds %d members (%v), want exactly the %d selected", name, suffix, len(members), members, len(names))
			}
			for _, entry := range names {
				found := false
				for _, member := range members {
					if member == entry || member == "."+string(filepath.Separator)+entry {
						found = true
					}
				}
				if !found {
					t.Fatalf("%s %s lost the member %q; holds %v", name, suffix, entry, members)
				}
			}
			os.Remove(destination)
		}
	}
}

// A name with a backslash cannot ride on tar's -T list because GNU tar
// un-escapes it there. The generated command detects GNU tar's option and
// keeps BSD tar compatible.
func TestCompressCommandPacksABackslashNameInline(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("a backslash is a path separator on this platform")
	}
	root := t.TempDir()
	source := filepath.Join(root, "src")
	if err := os.Mkdir(source, 0o755); err != nil {
		t.Fatal(err)
	}
	name := `a\b.txt`
	if err := os.WriteFile(filepath.Join(source, name), []byte("body"), 0o644); err != nil {
		t.Skipf("this file system rejects %q: %v", name, err)
	}
	if _, err := exec.LookPath("tar"); err != nil {
		t.Skip("no tar to verify the members")
	}
	destination := filepath.Join(root, "bundle.tar.gz")
	command := compressCommandFor([]string{filepath.Join(source, name)}, destination)
	if !strings.Contains(command, "tar --no-unquote --version") {
		t.Fatalf("a backslash name did not include the portable GNU tar probe: %s", command)
	}
	if output, err := runPackedCommand(t, root, command); err != nil {
		t.Fatalf("a backslash name: %v\n%s", err, output)
	}
	members := packedMembers(t, destination, archiveTar)
	if len(members) != 1 || members[0] != name {
		t.Fatalf("packed members = %v, want just %q", members, name)
	}
}

// A missing input must refuse to publish: the destination never appears, and
// no staging leftovers are left beside it.
func TestCompressCommandRejectsAMissingInputWithoutPublishing(t *testing.T) {
	root := t.TempDir()
	source := filepath.Join(root, "src")
	if err := os.Mkdir(source, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(source, "present.txt"), []byte("here"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := exec.LookPath("tar"); err != nil {
		t.Skip("no tar to run the archive command")
	}
	sources := []string{filepath.Join(source, "present.txt"), filepath.Join(source, "gone.txt")}
	for _, name := range []string{"missing.tar.gz", "missing.zip"} {
		if name == "missing.zip" {
			if _, err := exec.LookPath("zip"); err != nil {
				continue
			}
		}
		for _, onInput := range []bool{false, true} {
			destination := filepath.Join(root, name)
			var output []byte
			var err error
			if onInput {
				plan, planErr := compressArchivePlan(sources, destination, true)
				if planErr != nil {
					t.Fatal(planErr)
				}
				output, err = runPackedCommandInput(t, root, plan.command, plan.input)
			} else {
				output, err = runPackedCommand(t, root, compressCommandFor(sources, destination))
			}
			if err == nil {
				t.Fatalf("%s (on stdin=%v) packed a missing input: %s", name, onInput, output)
			}
			if _, err := os.Lstat(destination); !os.IsNotExist(err) {
				t.Fatalf("%s (on stdin=%v) published a partial archive", name, onInput)
			}
			leftovers, err := os.ReadDir(root)
			if err != nil {
				t.Fatal(err)
			}
			for _, leftover := range leftovers {
				if strings.HasPrefix(leftover.Name(), ".pshell-compress.") {
					t.Fatalf("%s left a staging directory behind: %s", name, leftover.Name())
				}
			}
		}
	}
}

// A selected symbolic link never reaches the command: the selection is
// refused before an archive is asked for.
func TestCompressSelectionRefusesLinks(t *testing.T) {
	entries := []sftpclient.Entry{
		{Name: "docs", Mode: 0o755 | os.ModeDir},
		{Name: "shortcut", Mode: os.ModeSymlink | 0o777},
	}
	if compressibleSFTPEntries(sshconn.SystemLinux, entries) {
		t.Fatal("a selection holding a link is packable")
	}
	if !compressibleSFTPEntries(sshconn.SystemLinux, entries[:1]) {
		t.Fatal("a plain folder is not packable")
	}
}
