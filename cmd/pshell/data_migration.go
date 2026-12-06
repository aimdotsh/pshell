//go:build darwin || windows || linux

// Modified for pshell in 2026 under the Apache License, Version 2.0.

package main

import (
	"errors"
	"os"
	"path/filepath"

	"pshell/internal/buildinfo"
	"pshell/internal/datadir"
)

// legacyDataName is the default profile directory an earlier version used.
const legacyDataName = "motty"

// migrateLegacyDataDirectory moves a default profile left by an earlier version
// to the current name before anything opens it. It runs only for a release that
// uses the platform's default location, so an explicit or portable directory is
// never touched.
//
// An existing current profile is never overwritten, and a move that fails leaves
// the legacy directory in place so the next start tries again. In that case the
// legacy directory is returned as a fallback so this run still reads the data.
func migrateLegacyDataDirectory() (fallback string, err error) {
	if buildinfo.Development || datadir.Current().Dir != "" {
		return "", nil
	}
	config, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	current := filepath.Join(config, buildinfo.DataName)
	legacy := filepath.Join(config, legacyDataName)
	if err := migrateLegacyProfileDir(current, legacy, os.Rename); err != nil {
		if isConfigurationFile(filepath.Join(legacy, "config.db")) {
			return legacy, err
		}
		return "", err
	}
	return "", nil
}

// migrateLegacyProfileDir moves legacy to current when legacy holds a profile
// and current does not. An empty current directory left by an interrupted run is
// replaced; anything else at the current name is left for a person to resolve.
// rename is os.Rename in the program and is injectable so a test can reproduce a
// failed move.
func migrateLegacyProfileDir(current, legacy string, rename func(string, string) error) error {
	legacyInfo, err := os.Lstat(legacy)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	if !legacyInfo.IsDir() || !isConfigurationFile(filepath.Join(legacy, "config.db")) {
		return nil
	}
	currentInfo, err := os.Lstat(current)
	switch {
	case err == nil:
		if !currentInfo.IsDir() {
			return nil
		}
		empty, err := emptyDirectory(current)
		if err != nil {
			return err
		}
		if !empty {
			return nil
		}
		if err := os.Remove(current); err != nil {
			return err
		}
	case !errors.Is(err, os.ErrNotExist):
		return err
	}
	return rename(legacy, current)
}

func isConfigurationFile(path string) bool {
	info, err := os.Stat(path)
	return err == nil && !info.IsDir()
}

func emptyDirectory(path string) (bool, error) {
	entries, err := os.ReadDir(path)
	if err != nil {
		return false, err
	}
	return len(entries) == 0, nil
}
