//go:build darwin || windows || linux

// Modified for pshell in 2026 under the Apache License, Version 2.0.

package main

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/vivaui/viva/app/singleinstance"
	"pshell/internal/buildinfo"
	"pshell/internal/vault"
)

// defaultProfilePaths redirects the platform's user configuration directory to a
// directory of the test and returns the profile paths inside it. A test never
// touches the real configuration directory.
func defaultProfilePaths(t *testing.T) (current, legacy string) {
	t.Helper()
	if buildinfo.Development {
		t.Skip("the release moves the earlier profile; a development build keeps its own")
	}
	base := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", base) // Linux
	t.Setenv("HOME", base)            // macOS: $HOME/Library/Application Support
	t.Setenv("APPDATA", base)         // Windows: %AppData%
	t.Setenv("PSHELL_DATA_DIR", "")
	config, err := os.UserConfigDir()
	if err != nil {
		t.Fatal(err)
	}
	return filepath.Join(config, buildinfo.DataName), filepath.Join(config, legacyDataName)
}

// testClaimID names a claim of the test's own, so a test never meets the
// installed program's claim.
func testClaimID(t *testing.T) string {
	return fmt.Sprintf("pshell-test-%s-%d-%d", t.Name(), os.Getpid(), time.Now().UnixNano())
}

func claimForTest(t *testing.T, id string) func() (bool, *singleinstance.Instance, error) {
	return func() (bool, *singleinstance.Instance, error) {
		instance, primary, err := singleinstance.SingleInstance(id, nil, func([]string) {})
		return primary, instance, err
	}
}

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

func TestMigrateLegacyDataDirectoryMovesVaultWithItsKey(t *testing.T) {
	current, legacy := defaultProfilePaths(t)
	if err := os.MkdirAll(legacy, 0o700); err != nil {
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

	if err := migrateLegacyDataDirectory(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(legacy); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("the earlier directory remains after the move: %v", err)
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

func TestMigrateLegacyDataDirectoryKeepsAnExistingProfile(t *testing.T) {
	current, legacy := defaultProfilePaths(t)
	for _, dir := range []string{legacy, current} {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	writeProfileFile(t, legacy, "config.db", "legacy")
	writeProfileFile(t, legacy, "known_hosts", "legacy")
	writeProfileFile(t, current, "config.db", "current")
	writeProfileFile(t, current, "known_hosts", "current")

	if err := migrateLegacyDataDirectory(); err != nil {
		t.Fatal(err)
	}
	if got := profileFile(t, current, "config.db"); got != "current" {
		t.Fatalf("the current profile was replaced: config.db = %q", got)
	}
	if got := profileFile(t, current, "known_hosts"); got != "current" {
		t.Fatalf("the current profile was replaced: known_hosts = %q", got)
	}
	if got := profileFile(t, legacy, "config.db"); got != "legacy" {
		t.Fatalf("the earlier profile was disturbed: config.db = %q", got)
	}
}

func TestMigrateLegacyDataDirectoryReplacesAnEmptyCurrentDirectory(t *testing.T) {
	current, legacy := defaultProfilePaths(t)
	if err := os.MkdirAll(legacy, 0o700); err != nil {
		t.Fatal(err)
	}
	writeProfileFile(t, legacy, "config.db", "legacy")
	if err := os.MkdirAll(current, 0o700); err != nil {
		t.Fatal(err)
	}

	if err := migrateLegacyDataDirectory(); err != nil {
		t.Fatal(err)
	}
	if got := profileFile(t, current, "config.db"); got != "legacy" {
		t.Fatalf("the earlier profile was not moved into the empty directory: %q", got)
	}
	if _, err := os.Stat(legacy); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("the earlier directory remains after the move: %v", err)
	}
}

func TestMigrateLegacyDataDirectoryIgnoresADirectoryWithoutAProfile(t *testing.T) {
	current, legacy := defaultProfilePaths(t)
	if err := os.MkdirAll(legacy, 0o700); err != nil {
		t.Fatal(err)
	}
	writeProfileFile(t, legacy, "known_hosts", "kept")

	if err := migrateLegacyDataDirectory(); err != nil {
		t.Fatal(err)
	}
	if got := profileFile(t, legacy, "known_hosts"); got != "kept" {
		t.Fatalf("the directory without a profile was changed: %q", got)
	}
	if _, err := os.Stat(current); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("a directory without a profile was moved: %v", err)
	}
}

// TestStartupEntryStopsOnAFailedMoveAndRetries runs the startup entry: the
// instance claim, then the move. A move that cannot be made must end the run
// without writing the earlier profile, and the next start must finish the move.
func TestStartupEntryStopsOnAFailedMoveAndRetries(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("directory permissions do not stop a rename on Windows")
	}
	if os.Geteuid() == 0 {
		t.Skip("root can move a directory out of a read-only parent")
	}
	current, legacy := defaultProfilePaths(t)
	id := testClaimID(t)
	// Warm the claim directory so that only the profile move, not the claim,
	// depends on the configuration directory's permissions.
	if warm, primary, err := singleinstance.SingleInstance(id, nil, func([]string) {}); err != nil || !primary {
		t.Fatalf("warming the claim: %v", err)
	} else {
		warm.Close()
	}
	if err := os.MkdirAll(legacy, 0o700); err != nil {
		t.Fatal(err)
	}
	writeProfileFile(t, legacy, "config.db", "legacy")

	config := filepath.Dir(current)
	if err := os.Chmod(config, 0o500); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(config, 0o700) })
	primary, held, err := startupEntry(claimForTest(t, id), migrateLegacyDataDirectory)
	if err == nil || !strings.Contains(err.Error(), "could not be moved") {
		t.Fatalf("startup = %v, want a failed move", err)
	}
	if primary || held != nil {
		t.Fatalf("a failed move still started the run: primary=%v claim=%v", primary, held)
	}
	if got := profileFile(t, legacy, "config.db"); got != "legacy" {
		t.Fatalf("a failed move changed the earlier profile: %q", got)
	}
	if _, err := os.Stat(current); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("a failed move made a current profile: %v", err)
	}

	// The next start, once the obstruction is gone, finishes the move.
	if err := os.Chmod(config, 0o700); err != nil {
		t.Fatal(err)
	}
	primary, held, err = startupEntry(claimForTest(t, id), migrateLegacyDataDirectory)
	if err != nil || !primary || held == nil {
		t.Fatalf("retried startup primary=%v claim=%v err=%v", primary, held, err)
	}
	defer held.Close()
	if got := profileFile(t, current, "config.db"); got != "legacy" {
		t.Fatalf("the retried move lost the profile: %q", got)
	}
	if _, err := os.Stat(legacy); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("the earlier directory remains after the retried move: %v", err)
	}
}

// TestStartupEntryMovesOnlyAfterItHoldsTheClaim pins the order: the move runs
// after a successful claim, and never for a copy that gives up the claim.
func TestStartupEntryMovesOnlyAfterItHoldsTheClaim(t *testing.T) {
	var order []string
	move := func() error { order = append(order, "move"); return nil }
	running := func() (bool, *singleinstance.Instance, error) {
		order = append(order, "claim")
		return true, nil, nil
	}
	if primary, _, err := startupEntry(running, move); err != nil || !primary {
		t.Fatalf("running copy primary=%v err=%v", primary, err)
	}
	if !reflect.DeepEqual(order, []string{"claim", "move"}) {
		t.Fatalf("order = %v, want the claim before the move", order)
	}

	for name, claim := range map[string]func() (bool, *singleinstance.Instance, error){
		"another copy is running": func() (bool, *singleinstance.Instance, error) { return false, nil, nil },
		"the claim failed":        func() (bool, *singleinstance.Instance, error) { return false, nil, errors.New("claim failed") },
	} {
		t.Run(name, func(t *testing.T) {
			order = nil
			primary, _, _ := startupEntry(claim, move)
			if primary {
				t.Fatal("a copy without the claim started the run")
			}
			if len(order) != 0 {
				t.Fatalf("a copy without the claim moved the profile: %v", order)
			}
		})
	}
}

func TestStartupEntryReleasesTheClaimWhenTheMoveFails(t *testing.T) {
	id := testClaimID(t)
	boom := errors.New("move failed")
	primary, held, err := startupEntry(claimForTest(t, id), func() error { return boom })
	if !errors.Is(err, boom) || primary || held != nil {
		t.Fatalf("primary=%v claim=%v err=%v", primary, held, err)
	}
	// The failed start released the claim, so the next start can take it.
	instance, primaryAgain, err := singleinstance.SingleInstance(id, nil, func([]string) {})
	if err != nil || !primaryAgain {
		t.Fatalf("the failed start kept the claim: %v", err)
	}
	instance.Close()
}

const (
	startupHelperEnv = "PSHELL_STARTUP_HELPER"
	startupClaimEnv  = "PSHELL_STARTUP_CLAIM_ID"
	startupHoldEnv   = "PSHELL_STARTUP_HOLD"
)

// TestStartupSubprocessHelper is not a test: it is the child side of
// TestSecondCopyDoesNotMoveTheProfileTheFirstOneUses. It runs the same startup
// entry main runs, with a claim of its own so it never meets the installed
// program.
func TestStartupSubprocessHelper(t *testing.T) {
	if os.Getenv(startupHelperEnv) != "1" {
		t.Skip("helper process")
	}
	takeClaim := func() (bool, *singleinstance.Instance, error) {
		instance, primary, err := singleinstance.SingleInstance(os.Getenv(startupClaimEnv), nil, func([]string) {})
		return primary, instance, err
	}
	move := func() error {
		// The first copy holds off before the move so the second one starts
		// while the profile is still in the earlier place.
		if hold := os.Getenv(startupHoldEnv); hold != "" {
			if err := os.WriteFile(hold+"-claimed", []byte("claimed"), 0o600); err != nil {
				return err
			}
			deadline := time.Now().Add(10 * time.Second)
			for {
				if _, err := os.Stat(hold + "-release"); err == nil {
					break
				}
				if time.Now().After(deadline) {
					return errors.New("helper: the release file never appeared")
				}
				time.Sleep(10 * time.Millisecond)
			}
		}
		return migrateLegacyDataDirectory()
	}
	primary, held, err := startupEntry(takeClaim, move)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(3)
	}
	if !primary {
		fmt.Println("secondary")
		return
	}
	defer held.Close()
	fmt.Println("primary")
}

func TestSecondCopyDoesNotMoveTheProfileTheFirstOneUses(t *testing.T) {
	current, legacy := defaultProfilePaths(t)
	if err := os.MkdirAll(legacy, 0o700); err != nil {
		t.Fatal(err)
	}
	writeProfileFile(t, legacy, "config.db", "legacy")
	hold := filepath.Join(t.TempDir(), "hold")
	id := testClaimID(t)

	first := exec.Command(os.Args[0], "-test.run=^TestStartupSubprocessHelper$")
	first.Env = append(os.Environ(), startupHelperEnv+"=1", startupClaimEnv+"="+id, startupHoldEnv+"="+hold)
	if err := first.Start(); err != nil {
		t.Fatal(err)
	}
	stopped := false
	defer func() {
		if !stopped {
			_ = first.Process.Kill()
			_ = first.Wait()
		}
	}()
	waitForFile(t, hold+"-claimed")

	// The first copy holds the claim and pauses before the move. A second copy
	// starts now; it must hand over, not move the profile the first one uses.
	second := exec.Command(os.Args[0], "-test.run=^TestStartupSubprocessHelper$")
	second.Env = append(os.Environ(), startupHelperEnv+"=1", startupClaimEnv+"="+id)
	output, err := second.CombinedOutput()
	if err != nil {
		t.Fatalf("the second copy: %v\n%s", err, output)
	}
	if !strings.Contains(string(output), "secondary") {
		t.Fatalf("the second copy did not hand over: %q", output)
	}
	if _, err := os.Stat(current); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("the second copy made a profile: %v", err)
	}
	if got := profileFile(t, legacy, "config.db"); got != "legacy" {
		t.Fatalf("the second copy changed the earlier profile: %q", got)
	}

	// Releasing the first copy lets it finish the move.
	if err := os.WriteFile(hold+"-release", nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := first.Wait(); err != nil {
		t.Fatalf("the first copy: %v", err)
	}
	stopped = true
	if got := profileFile(t, current, "config.db"); got != "legacy" {
		t.Fatalf("the first copy did not finish the move: %q", got)
	}
	if _, err := os.Stat(legacy); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("the earlier directory remains after the move: %v", err)
	}
}
