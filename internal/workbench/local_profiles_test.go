// Copyright 2026 pshell contributors
// SPDX-License-Identifier: Apache-2.0

package workbench

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"pshell/internal/vault"
)

func TestLocalProfileCreationKeepsDefaultAndRequiresItsOwnPassword(t *testing.T) {
	base := t.TempDir()
	original := filepath.Join(base, "config.db")
	if err := os.WriteFile(original, []byte("existing configuration"), 0o600); err != nil {
		t.Fatal(err)
	}
	if ProfilePasswordRequired(base) || HasAdditionalProfiles(base) {
		t.Fatal("the legacy directory should start as the default profile")
	}
	if _, err := createLocalProfile(base, "../\nqa", "test profile password"); !errors.Is(err, errProfileName) {
		t.Fatalf("invalid name error = %v", err)
	}
	if _, err := createLocalProfile(base, "Personal", "1234567"); !errors.Is(err, errLockPasswordTooShort) {
		t.Fatalf("named profile accepted a password shorter than eight characters: %v", err)
	}
	one, err := createLocalProfile(base, "Personal", "first test password")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := createLocalProfile(base, " personal ", "second test password"); !errors.Is(err, errProfileDuplicate) {
		t.Fatalf("duplicate name error = %v", err)
	}
	two, err := createLocalProfile(base, "Work", "second test password")
	if err != nil {
		t.Fatal(err)
	}
	profiles, err := localProfiles(base)
	if err != nil || len(profiles) != 3 || profiles[0].Dir != base || profiles[1] != one || profiles[2] != two {
		t.Fatalf("profile catalog corrupted: %+v, %v", profiles, err)
	}
	if one.Dir == two.Dir || filepath.Dir(one.Dir) != filepath.Join(base, profileDirName) {
		t.Fatal("profile directories must be distinct children of the catalog")
	}
	lock, err := readLockVerifier(filepath.Join(one.Dir, profileLockFile))
	if err != nil {
		t.Fatal(err)
	}
	if err := lock.verify("second test password"); !errors.Is(err, errLockWrongPassword) {
		t.Fatalf("one profile accepted another profile's password: %v", err)
	}
	if err := lock.verify("first test password"); err != nil {
		t.Fatal(err)
	}
	existing, err := os.ReadFile(original)
	if err != nil || string(existing) != "existing configuration" {
		t.Fatalf("default configuration changed: %v", err)
	}
	if err := os.Remove(filepath.Join(one.Dir, profileLockFile)); err != nil {
		t.Fatal(err)
	}
	if !ProfilePasswordRequired(one.Dir) || !newApplicationProtection(filepath.Join(one.Dir, "config.db")).locked.Load() {
		t.Fatal("a missing verifier must not open a named profile")
	}
}

func TestLocalProfilesKeepWorkbenchAndVaultDataSeparate(t *testing.T) {
	base := t.TempDir()
	passwords := []string{"first test password", "second test password"}
	names := []string{"Personal", "Work"}
	seed := testOptions(t)
	opened := make([]*State, 0, len(names))
	for i, name := range names {
		profile, err := createLocalProfile(base, name, passwords[i])
		if err != nil {
			t.Fatal(err)
		}
		opts := seed
		opts.KnownHostsPath = filepath.Join(profile.Dir, "known_hosts")
		opts.StatePath = filepath.Join(profile.Dir, "config.db")
		opts.Keystore = vault.FileKeystore{Path: filepath.Join(profile.Dir, "vault.key")}
		ready := 0
		opts.ProfileUnlocked = func() { ready++ }
		state := newTestState(t, opts)
		t.Cleanup(state.Close)
		if !state.ProfileLocked() || state.config != nil || state.secrets.vault != nil || ready != 0 {
			t.Fatal("profile data opened before password verification")
		}
		if err := finishAppLock(t, state, appLockUnlock, passwords[i], ""); err != nil {
			t.Fatal(err)
		}
		if state.ProfileLocked() || state.config == nil || state.secrets.vault == nil || ready != 1 {
			t.Fatal("profile was not activated once after successful verification")
		}
		if err := finishAppLock(t, state, appLockDisable, passwords[i], ""); !errors.Is(err, errAppLocked) {
			t.Fatalf("managed profile lock can be disabled: %v", err)
		}
		if _, ok, err := state.secrets.vault.Get("test-login"); ok || err != nil {
			t.Fatalf("fresh profile reused an existing credential: found=%t, %v", ok, err)
		}
		if err := state.secrets.vault.Set("test-login", "fixture for "+name); err != nil {
			t.Fatal(err)
		}
		opened = append(opened, state)
	}
	for i, state := range opened {
		value, ok, err := state.secrets.vault.Get("test-login")
		if err != nil || !ok || value != "fixture for "+names[i] {
			t.Fatalf("profile %d read another profile's credential: found=%t, %v", i, ok, err)
		}
	}
}
