//go:build darwin || windows || linux

// Modified for pshell in 2026 under the Apache License, Version 2.0.

package main

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"pshell/internal/vault"
)

func writeProfileFile(t *testing.T, dir, name, content string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}

func profileFile(t *testing.T, dir, name string) string {
	t.Helper()
	content, err := os.ReadFile(filepath.Join(dir, name))
	if err != nil {
		t.Fatal(err)
	}
	return string(content)
}

func TestMigrateLegacyProfileMovesVaultWithItsKey(t *testing.T) {
	root := t.TempDir()
	legacy := filepath.Join(root, legacyDataName)
	current := filepath.Join(root, "pshell")
	if err := os.Mkdir(legacy, 0o700); err != nil {
		t.Fatal(err)
	}
	writeProfileFile(t, legacy, "config.db", "legacy")
	writeProfileFile(t, legacy, "known_hosts", "legacy known host")

	opened, err := vault.Open(filepath.Join(legacy, "vault.json"), vault.FileKeystore{Path: filepath.Join(legacy, "vault.key")})
	if err != nil {
		t.Fatal(err)
	}
	if err := opened.Set("host", "secret"); err != nil {
		t.Fatal(err)
	}

	if err := migrateLegacyProfileDir(current, legacy, os.Rename); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(legacy); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("the legacy directory remains after the move: %v", err)
	}
	if got := profileFile(t, current, "config.db"); got != "legacy" {
		t.Fatalf("config.db = %q, want the moved profile", got)
	}
	if got := profileFile(t, current, "known_hosts"); got != "legacy known host" {
		t.Fatalf("known_hosts = %q", got)
	}
	reopened, err := vault.Open(filepath.Join(current, "vault.json"), vault.FileKeystore{Path: filepath.Join(current, "vault.key")})
	if err != nil {
		t.Fatal(err)
	}
	value, ok, err := reopened.Get("host")
	if err != nil || !ok || value != "secret" {
		t.Fatalf("the moved vault lost its key: value=%q ok=%v err=%v", value, ok, err)
	}
}

func TestMigrateLegacyProfileKeepsAnExistingProfile(t *testing.T) {
	root := t.TempDir()
	legacy := filepath.Join(root, legacyDataName)
	current := filepath.Join(root, "pshell")
	for _, dir := range []string{legacy, current} {
		if err := os.Mkdir(dir, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	writeProfileFile(t, legacy, "config.db", "legacy")
	writeProfileFile(t, legacy, "known_hosts", "legacy")
	writeProfileFile(t, current, "config.db", "current")
	writeProfileFile(t, current, "known_hosts", "current")

	rename := func(string, string) error {
		t.Fatal("an existing current profile must never be moved over")
		return nil
	}
	if err := migrateLegacyProfileDir(current, legacy, rename); err != nil {
		t.Fatal(err)
	}
	if got := profileFile(t, current, "config.db"); got != "current" {
		t.Fatalf("the current profile was replaced: config.db = %q", got)
	}
	if got := profileFile(t, current, "known_hosts"); got != "current" {
		t.Fatalf("the current profile was replaced: known_hosts = %q", got)
	}
	if got := profileFile(t, legacy, "config.db"); got != "legacy" {
		t.Fatalf("the legacy profile was disturbed: config.db = %q", got)
	}
}

func TestMigrateLegacyProfileReplacesAnEmptyCurrentDirectory(t *testing.T) {
	root := t.TempDir()
	legacy := filepath.Join(root, legacyDataName)
	current := filepath.Join(root, "pshell")
	if err := os.Mkdir(legacy, 0o700); err != nil {
		t.Fatal(err)
	}
	writeProfileFile(t, legacy, "config.db", "legacy")
	if err := os.Mkdir(current, 0o700); err != nil {
		t.Fatal(err)
	}

	if err := migrateLegacyProfileDir(current, legacy, os.Rename); err != nil {
		t.Fatal(err)
	}
	if got := profileFile(t, current, "config.db"); got != "legacy" {
		t.Fatalf("the legacy profile was not moved into the empty directory: %q", got)
	}
	if _, err := os.Stat(legacy); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("the legacy directory remains after the move: %v", err)
	}
}

func TestMigrateLegacyProfileCanRetryAfterAFailedMove(t *testing.T) {
	root := t.TempDir()
	legacy := filepath.Join(root, legacyDataName)
	current := filepath.Join(root, "pshell")
	if err := os.Mkdir(legacy, 0o700); err != nil {
		t.Fatal(err)
	}
	writeProfileFile(t, legacy, "config.db", "legacy")

	boom := errors.New("rename failed")
	calls := 0
	rename := func(old, new string) error {
		calls++
		if calls == 1 {
			return boom
		}
		return os.Rename(old, new)
	}
	if err := migrateLegacyProfileDir(current, legacy, rename); !errors.Is(err, boom) {
		t.Fatalf("first move = %v, want %v", err, boom)
	}
	if got := profileFile(t, legacy, "config.db"); got != "legacy" {
		t.Fatalf("a failed move damaged the legacy profile: %q", got)
	}
	if _, err := os.Stat(current); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("a failed move created the current directory: %v", err)
	}

	if err := migrateLegacyProfileDir(current, legacy, rename); err != nil {
		t.Fatal(err)
	}
	if got := profileFile(t, current, "config.db"); got != "legacy" {
		t.Fatalf("the retried move lost the profile: %q", got)
	}
	if calls != 2 {
		t.Fatalf("move attempts = %d, want 2", calls)
	}
}

func TestMigrateLegacyProfileIgnoresADirectoryWithoutAProfile(t *testing.T) {
	root := t.TempDir()
	legacy := filepath.Join(root, legacyDataName)
	current := filepath.Join(root, "pshell")
	if err := os.Mkdir(legacy, 0o700); err != nil {
		t.Fatal(err)
	}
	writeProfileFile(t, legacy, "known_hosts", "kept")

	rename := func(string, string) error {
		t.Fatal("a directory without config.db must not be moved")
		return nil
	}
	if err := migrateLegacyProfileDir(current, legacy, rename); err != nil {
		t.Fatal(err)
	}
	if got := profileFile(t, legacy, "known_hosts"); got != "kept" {
		t.Fatalf("the untouchable directory was changed: %q", got)
	}
}
