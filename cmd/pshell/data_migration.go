//go:build darwin || windows || linux

// Modified for pshell in 2026 under the Apache License, Version 2.0.

package main

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"

	"pshell/internal/buildinfo"
	"pshell/internal/datadir"
)

// legacyDataName is the default profile directory an earlier version used.
const legacyDataName = "motty"

// migrateLegacyDataDirectory moves a default profile left by an earlier version
// to the current name.
//
// It must run while this process holds the instance claim, and only in the copy
// that holds it: see startupEntry. The claim of the default location names the
// application, not the directory the profile lives in, so it stays the same
// across the move; a second copy of the program finds the claim taken and hands
// off instead of moving a directory this one is using.
//
// A move that cannot be made is reported to the caller, which ends the run. The
// profile of the earlier version is left where it is and is never opened for
// writing, and the next start tries the move again.
func migrateLegacyDataDirectory() error {
	if buildinfo.Development || datadir.Current().Dir != "" {
		// A development build keeps its own namespace, and an explicit or
		// portable directory is the one the user chose; the earlier default
		// profile is not ours to move in either case.
		return nil
	}
	config, err := os.UserConfigDir()
	if err != nil {
		return err
	}
	current := filepath.Join(config, buildinfo.DataName)
	legacy := filepath.Join(config, legacyDataName)
	if err := migrateLegacyProfile(current, legacy); err != nil {
		return fmt.Errorf("pshell: the profile of an earlier version at %s could not be moved to %s: %w; close any program that is using it and start pshell again", legacy, current, err)
	}
	return nil
}

// migrateLegacyProfile moves legacy to current when legacy holds a profile and
// current holds none. A rename makes the move whole or leaves it untouched.
//
// A current directory that already holds anything is kept as it is: it is the
// profile the user works with now. Only an empty current directory, left by an
// interrupted run, is replaced.
func migrateLegacyProfile(current, legacy string) error {
	moving, err := legacyProfileToMove(current, legacy)
	if err != nil {
		return err
	}
	if !moving {
		return nil
	}
	if info, err := os.Lstat(current); err == nil {
		if !info.IsDir() {
			return nil
		}
		if err := os.Remove(current); err != nil {
			return err
		}
	} else if !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	return os.Rename(legacy, current)
}

// legacyProfileToMove says whether the earlier profile is to be moved: it holds
// a profile of its own, and the current name holds none or only an empty
// directory.
func legacyProfileToMove(current, legacy string) (bool, error) {
	legacyInfo, err := os.Lstat(legacy)
	if errors.Is(err, fs.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if !legacyInfo.IsDir() || !isConfigurationFile(filepath.Join(legacy, "config.db")) {
		return false, nil
	}
	currentInfo, err := os.Lstat(current)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return true, nil
	case err != nil:
		return false, err
	case !currentInfo.IsDir():
		return false, nil
	}
	entries, err := os.ReadDir(current)
	if err != nil {
		return false, err
	}
	return len(entries) == 0, nil
}

func isConfigurationFile(path string) bool {
	info, err := os.Stat(path)
	return err == nil && !info.IsDir()
}
