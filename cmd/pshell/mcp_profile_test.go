//go:build darwin || windows || linux

// Copyright 2026 pshell contributors
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestMCPServeDoesNotOpenLockedProfileData(t *testing.T) {
	dir := t.TempDir()
	// The marker still requires protection if the profile verifier is missing.
	if err := os.WriteFile(filepath.Join(dir, "pshell-profile.json"), []byte(`{"name":"Fixture"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if code := runMCPServe([]string{"--data-dir", dir}); code != 1 {
		t.Fatalf("locked profile MCP exit code = %d", code)
	}
	if _, err := os.Stat(filepath.Join(dir, "ai.db")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("mcp-serve touched the locked profile AI database: %v", err)
	}
}
