// Modified for pshell in 2026 under the Apache License, Version 2.0.

package cli

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"

	"pshell/internal/ai/store"
)

// Profile describes the executable and, for Codex, an application-owned home.
// Use the same profile for login, status checks and model requests.
type Profile struct {
	Kind      string
	Path      string
	CodexHome string
}

func (profile Profile) command() (command, error) {
	c, err := resolve(profile.Kind, profile.Path)
	if err != nil || profile.Kind != store.KindCodexCLI || profile.CodexHome == "" {
		return c, err
	}
	if !filepath.IsAbs(profile.CodexHome) {
		return command{}, errors.New("cli: invalid_codex_profile_directory")
	}
	home := filepath.Clean(profile.CodexHome)
	if err := os.MkdirAll(home, 0o700); err != nil {
		return command{}, errors.New("cli: codex_profile_directory_failed")
	}
	info, err := os.Lstat(home)
	if err != nil || !info.IsDir() {
		return command{}, errors.New("cli: codex_profile_directory_failed")
	}
	if runtime.GOOS != "windows" && info.Mode().Perm() != 0o700 {
		if err := os.Chmod(home, 0o700); err != nil {
			return command{}, errors.New("cli: codex_profile_directory_failed")
		}
	}
	c.env = append(c.env, "CODEX_HOME="+home)
	// Codex scopes its keyring entry to this home and uses a private file in
	// the same directory on systems without a keyring.
	c.args = withOverrides(c.args, []string{`cli_auth_credentials_store="auto"`})
	return c, nil
}
