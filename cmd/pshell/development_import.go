//go:build darwin || windows || linux

// Modified for pshell in 2026 under the Apache License, Version 2.0.

package main

import (
	"os"
	"path/filepath"

	"pshell/internal/buildinfo"
	"pshell/internal/workbench"
)

func developmentImportSource(explicitDir string) (*workbench.DevelopmentSource, error) {
	if !buildinfo.Development || explicitDir != "" {
		return nil, nil
	}
	config, err := os.UserConfigDir()
	if err != nil {
		return nil, err
	}
	return &workbench.DevelopmentSource{Directory: developmentImportDirectory(config)}, nil
}

// developmentImportDirectory picks the profile a development build offers to
// import from: the current name first, then the directory an earlier version
// used, which is only a candidate when it still holds a config.db.
func developmentImportDirectory(config string) string {
	current := filepath.Join(config, "pshell")
	if info, err := os.Stat(filepath.Join(current, "config.db")); err == nil && !info.IsDir() {
		return current
	}
	legacy := filepath.Join(config, legacyDataName)
	if info, err := os.Stat(filepath.Join(legacy, "config.db")); err == nil && !info.IsDir() {
		return legacy
	}
	return current
}
