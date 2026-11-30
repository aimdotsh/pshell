package skills

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestWorkflowsAreProfileLocalAndReadOnly(t *testing.T) {
	profile, other := t.TempDir(), t.TempDir()
	dir, err := Folder(profile)
	if err != nil {
		t.Fatal(err)
	}
	skill := filepath.Join(dir, "check-service")
	if err := os.Mkdir(skill, 0o700); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(skill, file)
	if err := os.WriteFile(path, []byte("---\r\nname: check-service\r\nallowed-tools: Bash\r\n---\r\nVerify service status."), 0o600); err != nil {
		t.Fatal(err)
	}
	if got, err := Load(profile, "check-service"); err != nil || got != "Verify service status." {
		t.Fatalf("Load = %q, %v", got, err)
	}
	if got, err := List(profile); err != nil || !slices.Equal(got, []string{"check-service"}) {
		t.Fatalf("List = %v, %v", got, err)
	}
	for _, name := range []string{"check-service", "../check-service", path} {
		if _, err := Load(other, name); err == nil {
			t.Fatalf("loaded %q from another profile", name)
		}
	}
	if err := os.WriteFile(path, []byte(strings.Repeat("a", limit+1)), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := Load(profile, "check-service"); err == nil {
		t.Fatal("accepted an oversized skill")
	}
}

func TestSkillSymlinksCannotReadOutsideProfile(t *testing.T) {
	profile, other := t.TempDir(), t.TempDir()
	dir, err := Folder(profile)
	if err != nil {
		t.Fatal(err)
	}
	out := filepath.Join(other, file)
	if err := os.WriteFile(out, []byte("Private instructions"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(other, filepath.Join(dir, "symlink-dir")); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}
	skill := filepath.Join(dir, "symlink-file")
	if err := os.Mkdir(skill, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(out, filepath.Join(skill, file)); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"symlink-dir", "symlink-file"} {
		if _, err := Load(profile, name); err == nil {
			t.Fatalf("loaded through a symlink: %s", name)
		}
	}
}
