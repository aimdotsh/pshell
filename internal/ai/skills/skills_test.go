package skills

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestImportAcceptsFolderAndFileWithoutOverwriting(t *testing.T) {
	source := filepath.Join(t.TempDir(), "shared workflows", "wechat")
	if err := os.MkdirAll(source, 0o700); err != nil {
		t.Fatal(err)
	}
	const workflow = "Verify the draft before continuing."
	const sourceFile = "---\nname: wechat-mp-publish\ndescription: Verify a draft.\n---\n" + workflow
	path := filepath.Join(source, file)
	if err := os.WriteFile(path, []byte(sourceFile), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(source, "reference.md"), []byte("local reference"), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, sourcePath := range []string{source + string(filepath.Separator), path} {
		profile := t.TempDir()
		name, body, err := Import(profile, sourcePath)
		if err != nil || name != "wechat" || body != workflow {
			t.Fatalf("Import(%q) = %q, %q, %v", sourcePath, name, body, err)
		}
		if names, err := List(profile); err != nil || !slices.Equal(names, []string{"wechat"}) {
			t.Fatalf("List = %v, %v", names, err)
		}
		if data, err := os.ReadFile(filepath.Join(profile, folder, "wechat", file)); err != nil || string(data) != sourceFile {
			t.Fatalf("imported copy differs from the source: %v", err)
		}
		if _, _, err := Import(profile, sourcePath); err != nil {
			t.Fatalf("re-importing the same Skill: %v", err)
		}
		if _, err := os.Stat(filepath.Join(profile, folder, "wechat", "reference.md")); !os.IsNotExist(err) {
			t.Fatalf("unexpected reference file: %v", err)
		}
		other := filepath.Join(t.TempDir(), "wechat")
		if err := os.Mkdir(other, 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(other, file), []byte("Different instructions."), 0o600); err != nil {
			t.Fatal(err)
		}
		if _, _, err := Import(profile, other); !errors.Is(err, ErrImportConflict) {
			t.Fatalf("conflicting import = %v", err)
		}
		if got, err := Load(profile, "wechat"); err != nil || got != workflow {
			t.Fatalf("original Skill changed: %q, %v", got, err)
		}
	}
}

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
