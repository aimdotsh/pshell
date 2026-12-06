//go:build darwin || windows || linux

// Modified for pshell in 2026 under the Apache License, Version 2.0.

package main

import (
	"os"
	"path/filepath"
	"testing"

	"pshell/internal/buildinfo"
)

func TestDevelopmentImportDiscoveryIsLimitedToDefaultDevelopmentProfile(t *testing.T) {
	explicit, err := developmentImportSource(t.TempDir())
	if err != nil || explicit != nil {
		t.Fatalf("explicit profile must not discover real data: %+v %v", explicit, err)
	}
	source, err := developmentImportSource("")
	if err != nil {
		t.Fatal(err)
	}
	if buildinfo.Development {
		if source == nil || filepath.Base(source.Directory) != "pshell" {
			t.Fatalf("missing release source: %+v", source)
		}
	} else if source != nil {
		t.Fatal("release must not offer development migration")
	}
}

func TestDevelopmentImportDirectoryPrefersCurrentNameAndFallsBack(t *testing.T) {
	config := t.TempDir()
	if got := developmentImportDirectory(config); got != filepath.Join(config, "pshell") {
		t.Fatalf("with neither profile: %q", got)
	}
	legacy := filepath.Join(config, "motty")
	if err := os.MkdirAll(legacy, 0o700); err != nil {
		t.Fatal(err)
	}
	if got := developmentImportDirectory(config); got != filepath.Join(config, "pshell") {
		t.Fatalf("a legacy directory without config.db was offered: %q", got)
	}
	if err := os.WriteFile(filepath.Join(legacy, "config.db"), []byte("legacy"), 0o600); err != nil {
		t.Fatal(err)
	}
	if got := developmentImportDirectory(config); got != legacy {
		t.Fatalf("the legacy profile with config.db was not offered: %q", got)
	}
	current := filepath.Join(config, "pshell")
	if err := os.MkdirAll(current, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(current, "config.db"), []byte("current"), 0o600); err != nil {
		t.Fatal(err)
	}
	if got := developmentImportDirectory(config); got != current {
		t.Fatalf("the current profile did not win: %q", got)
	}
}
