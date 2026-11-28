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
	return &workbench.DevelopmentSource{Directory: filepath.Join(config, "motty")}, nil
}
