package cli

import (
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"slices"
	"testing"
)

func TestCodexProfileOverridesInheritedHomeForEveryCommand(t *testing.T) {
	executable, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	otherHome := t.TempDir()
	t.Setenv("CODEX_HOME", otherHome)
	home := filepath.Join(t.TempDir(), "codex-cli")
	profile := Profile{Kind: "codex-cli", Path: executable, CodexHome: home}
	c, err := profile.Provider().(*provider).command()
	if err != nil {
		t.Fatal(err)
	}
	login, err := profile.LoginCommand(true)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(login.Args, []string{"-c", `cli_auth_credentials_store="auto"`, "login", "--device-auth"}) ||
		!slices.Equal(c.args, login.Args[:2]) || !slices.Contains(login.Env, "CODEX_HOME="+home) {
		t.Fatal("the model and login commands did not use the same Codex profile")
	}
	child := childEnv([]string{"CODEX_HOME=" + otherHome}, c.env, "")
	if !slices.Equal(child, []string{"CODEX_HOME=" + home}) || os.Getenv("CODEX_HOME") != otherHome {
		t.Fatal("the override was shared with the parent or another client")
	}
	info, err := os.Stat(home)
	if err != nil || !info.IsDir() || runtime.GOOS != "windows" && info.Mode().Perm() != 0o700 {
		t.Fatalf("profile is not a private directory: %v, %v", info, err)
	}
	if entries, err := os.ReadDir(otherHome); err != nil || len(entries) != 0 {
		t.Fatalf("the inherited Codex home was touched: %v", err)
	}
}

func TestCodexProfileRefusesAHomeThatIsASymlink(t *testing.T) {
	executable, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	home := filepath.Join(t.TempDir(), "codex-cli")
	if err := os.Symlink(t.TempDir(), home); err != nil {
		if runtime.GOOS == "windows" {
			t.Skip("creating symbolic links requires Windows developer mode or an elevated account")
		}
		t.Fatal(err)
	}
	profile := Profile{Kind: "codex-cli", Path: executable, CodexHome: home}
	if _, err := profile.LoginCommand(false); err == nil {
		t.Fatal("the isolated Codex home followed a symbolic link")
	}
}

func TestOfficialLoginCommandsUseSelectedExecutableAndNoShell(t *testing.T) {
	path, _ := os.Executable()
	for _, tc := range []struct {
		kind   string
		device bool
		want   []string
	}{
		{"claude-code-cli", false, []string{"auth", "login"}},
		{"codex-cli", false, []string{"login"}},
		{"codex-cli", true, []string{"login", "--device-auth"}},
		{"opencode-cli", false, []string{"auth", "login"}},
		{"qoder-cli", false, []string{"login"}},
	} {
		cmd, err := (Profile{Kind: tc.kind, Path: path}).LoginCommand(tc.device)
		if err != nil || cmd.Program != path || !reflect.DeepEqual(cmd.Args, tc.want) {
			t.Fatal(tc.kind, cmd, err)
		}
	}
	if _, err := (Profile{Kind: "opencode-cli", Path: path}).LoginCommand(true); err == nil {
		t.Fatal("unsupported device flow")
	}
}
func TestAuthStatusClassificationDoesNotExposeDetails(t *testing.T) {
	tests := []struct {
		kind           string
		stdout, stderr string
		failed         bool
		want           AuthState
	}{
		{"claude-code-cli", `{"loggedIn":true,"email":"PRIVATE"}`, "", false, AuthConfigured},
		{"claude-code-cli", `{"loggedIn":false}`, "", true, AuthSignedOut},
		{"codex-cli", "", "Logged in using an API key - PRIVATE", false, AuthConfigured},
		{"codex-cli", "", "Not logged in", true, AuthSignedOut},
		{"codex-cli", "", "network failed", true, AuthUnknown},
		{"opencode-cli", "provider config exists", "", false, AuthUnknown},
		{"qoder-cli", `{"logged_in":true,"version":"1.1.89"}`, "", false, AuthConfigured},
		{"qoder-cli", `{"logged_in":false,"version":"1.1.89"}`, "", false, AuthSignedOut},
		{"qoder-cli", `not json`, "", true, AuthUnknown},
	}
	for _, tc := range tests {
		got := classifyAuth(tc.kind, []byte(tc.stdout), []byte(tc.stderr), tc.failed)
		if got != tc.want {
			t.Fatal(tc.kind, got, tc.want)
		}
	}
}

func TestLoginReservationSerializesAcrossWindows(t *testing.T) {
	path, _ := os.Executable()
	profile := Profile{Kind: "codex-cli", Path: path}
	release, err := profile.ReserveLogin()
	if err != nil {
		t.Fatal(err)
	}
	defer release()
	if other, err := profile.ReserveLogin(); err == nil {
		other()
		t.Fatal("duplicate auth process allowed")
	}
	release()
	again, err := profile.ReserveLogin()
	if err != nil {
		t.Fatal("reservation not released", err)
	}
	again()
}
