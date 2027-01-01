package sessionimport

import (
	"archive/zip"
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

const xftpSample = "[Connection]\nHost=test.example\nUserName=dev\nProtocol=SFTP\n"

func TestXftpSessions(t *testing.T) {
	root := filepath.Join("testdata", "Sessions")
	demo := filepath.Join(root, "Lab", "East", "demo.xfp")
	legacy := filepath.Join(root, "legacy.xfp")
	r, err := ParseXftp(demo)
	want := Entry{Name: "demo", Source: "demo.xfp", Host: "demo.example", Port: 2222, User: "ops", Protocol: SSH, Notes: "Lab\nEast"}
	if err != nil || !slices.Equal(r.Entries, []Entry{want}) || r.Keys != 1 || r.PlainSecrets != 0 || strings.Contains(fmt.Sprintf("%+v", r), "fake-ciphertext") {
		t.Fatalf("unexpected profile result: %v", err)
	}
	r, err = ParseXftp(root)
	want.Group = "Lab/East"
	want.Source = "Lab/East/demo.xfp"
	if err != nil || !slices.Equal(r.Entries, []Entry{want}) || r.Skipped != 1 || !slices.Equal(r.SkippedFTP, []string{"legacy.xfp"}) {
		t.Fatalf("tree: %+v %v", r, err)
	}
	dir := t.TempDir()
	ftp := write(t, dir, "ftp.XFP", utf16le(strings.Replace(xftpSample, "SFTP", "ftp", 1)))
	other := write(t, dir, "other.xfp", []byte(strings.Replace(xftpSample, "SFTP", "FTPS", 1)))
	r, err = Parse(Xftp, []string{demo, legacy, ftp, other})
	if err != nil || len(r.Entries) != 1 || r.Skipped != 3 || !slices.Equal(r.SkippedFTP, []string{"legacy.xfp", "ftp.XFP"}) {
		t.Fatalf("selection: %+v %v", r, err)
	}
}

func xftpArchive(t *testing.T, name, body string) string {
	t.Helper()
	var buf bytes.Buffer
	w := zip.NewWriter(&buf)
	m, err := w.Create(name)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = m.Write([]byte(body)); err != nil {
		t.Fatal(err)
	}
	if err = w.Close(); err != nil {
		t.Fatal(err)
	}
	return write(t, t.TempDir(), "export.xts", buf.Bytes())
}

func TestXftpArchive(t *testing.T) {
	r, err := ParseXftp(xftpArchive(t, `Lab\East\demo.xfp`, xftpSample))
	if err != nil || len(r.Entries) != 1 || r.Entries[0].Group != "Lab/East" || r.Entries[0].User != "dev" {
		t.Fatalf("%+v %v", r, err)
	}
	for _, name := range []string{"../bad.xfp", `Lab\..\bad.xfp`, "/bad.xfp", `C:\bad.xfp`, strings.Repeat("a/", maxGroupDepth+1) + "bad.xfp"} {
		if _, err := ParseXftp(xftpArchive(t, name, xftpSample)); err == nil {
			t.Errorf("accepted %q", name)
		}
	}
	if _, err := ParseXftp(xftpArchive(t, "large.xfp", xftpSample+strings.Repeat("x", maxXftpSize))); err == nil {
		t.Error("accepted oversized member")
	}
}

func TestXftpInvalidAndLimits(t *testing.T) {
	dir := t.TempDir()
	for name, body := range map[string]string{
		"bad.xts": "invalid", "wrong.ini": xftpSample, "empty.xfp": "", "missing.xfp": "[Connection]\nHost=test", "nohost.xfp": "[Connection]\nProtocol=1",
		"port.xfp": xftpSample + "Port=65536", "nul.xfp": xftpSample + "\x00", "ambiguous.xfp": "[Connection]\nProtocol=FTP\nprotocol=1\nHost=test",
		"repeated.xfp": xftpSample + xftpSample, "large.xfp": xftpSample + strings.Repeat("a", maxXftpSize), "lines.xfp": xftpSample + strings.Repeat("a=b\n", maxXftpLines),
	} {
		file := write(t, dir, name, []byte(body))
		if _, err := ParseXftp(file); err == nil {
			t.Errorf("accepted %s", name)
		}
	}
	b := xftpBatch{expanded: maxArchiveSize - 1}
	if err := b.profile(strings.NewReader(xftpSample), "test.xfp"); err == nil {
		t.Error("ignored total size")
	}
	b.items = MaxEntries
	if err := b.archive(xftpArchive(t, "demo.xfp", xftpSample)); err == nil {
		t.Error("ignored item limit")
	}
	root := t.TempDir()
	deep := filepath.Join(root, strings.Repeat("a/", maxGroupDepth+1))
	if err := os.MkdirAll(deep, 0700); err != nil {
		t.Fatal(err)
	}
	write(t, deep, "demo.xfp", []byte(xftpSample))
	if _, err := ParseXftp(root); err == nil {
		t.Error("accepted deep tree")
	}
}

func TestXftpRejectsSymlink(t *testing.T) {
	root := t.TempDir()
	outside := write(t, t.TempDir(), "outside.xfp", []byte(xftpSample))
	if err := os.Symlink(outside, filepath.Join(root, "link.xfp")); err != nil {
		t.Skip(err)
	}
	if _, err := ParseXftp(root); err == nil {
		t.Error("followed symlink")
	}
}
