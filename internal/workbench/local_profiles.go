// Copyright 2026 pshell contributors
// SPDX-License-Identifier: Apache-2.0

package workbench

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"
)

const (
	profileDirName  = "profiles"
	profileMetadata = "pshell-profile.json"
	profileLockFile = "app-lock.json"
)

var (
	errProfileName      = errors.New("invalid profile name")
	errProfileDuplicate = errors.New("a profile with this name already exists")
)

// LocalProfile describes a local workbench configuration. The default profile
// uses the existing application directory and has no separate metadata file.
type LocalProfile struct {
	Name string
	Dir  string
}

// IsManagedProfile reports whether the directory is a separately created profile.
// An unreadable marker is treated as present, so it cannot disable protection.
func IsManagedProfile(dir string) bool {
	if dir == "" {
		return false
	}
	_, err := os.Lstat(filepath.Join(dir, profileMetadata))
	return !errors.Is(err, os.ErrNotExist)
}

// ProfilePasswordRequired checks whether the directory must be unlocked before
// an entry point accesses its workbench data. Fail closed on unreadable locks.
func ProfilePasswordRequired(dir string) bool {
	if dir == "" {
		return false
	}
	lock, err := readLockVerifier(filepath.Join(dir, profileLockFile))
	return err != nil || lock.Version != 0 || IsManagedProfile(dir)
}

// HasAdditionalProfiles reports whether a background launch needs a profile
// choice. A read error also needs the picker so the problem can be shown.
func HasAdditionalProfiles(base string) bool {
	profiles, err := localProfiles(base)
	return err != nil || len(profiles) > 1
}

type profileDetails struct {
	Name string `json:"name"`
}

func validProfileName(name string) bool {
	n := utf8.RuneCountInString(name)
	return n > 0 && n <= 48 && utf8.ValidString(name) && strings.IndexFunc(name, unicode.IsControl) < 0
}

func validateProfilePassword(password string) error {
	if utf8.RuneCountInString(password) < 8 {
		return errLockPasswordTooShort
	}
	return validateNewLockPassword(password)
}

func localProfiles(base string) ([]LocalProfile, error) {
	profiles := []LocalProfile{{Dir: base}}
	path := filepath.Join(base, profileDirName)
	info, err := os.Lstat(path)
	if errors.Is(err, os.ErrNotExist) {
		return profiles, nil
	}
	if err != nil {
		return profiles, err
	}
	if !info.IsDir() {
		return profiles, errors.New("profile storage is not a directory")
	}
	entries, err := os.ReadDir(path)
	if err != nil {
		return profiles, err
	}
	var broken error
	for _, entry := range entries {
		id, decodeErr := hex.DecodeString(entry.Name())
		if decodeErr != nil || len(id) != 16 || !entry.IsDir() {
			continue
		}
		dir := filepath.Join(path, entry.Name())
		name, err := readProfileName(dir)
		if err != nil {
			broken = err
			continue
		}
		profiles = append(profiles, LocalProfile{Name: name, Dir: dir})
	}
	slices.SortFunc(profiles[1:], func(a, b LocalProfile) int {
		return strings.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name))
	})
	return profiles, broken
}

func readProfileName(dir string) (string, error) {
	path := filepath.Join(dir, profileMetadata)
	info, err := os.Lstat(path)
	if err != nil {
		return "", err
	}
	if !info.Mode().IsRegular() {
		return "", fmt.Errorf("invalid profile metadata in %s", filepath.Base(dir))
	}
	file, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer file.Close()
	data, err := io.ReadAll(io.LimitReader(file, 4097))
	if err != nil {
		return "", err
	}
	var meta profileDetails
	if len(data) > 4096 || json.Unmarshal(data, &meta) != nil || !validProfileName(meta.Name) {
		return "", fmt.Errorf("invalid profile metadata in %s", filepath.Base(dir))
	}
	return meta.Name, nil
}

// createLocalProfile runs under the application's root instance claim. A profile
// becomes visible only after both its metadata and password verifier exist.
func createLocalProfile(base, name, password string) (LocalProfile, error) {
	name = strings.TrimSpace(name)
	if !validProfileName(name) {
		return LocalProfile{}, errProfileName
	}
	if err := validateProfilePassword(password); err != nil {
		return LocalProfile{}, err
	}
	profiles, err := localProfiles(base)
	if err != nil {
		return LocalProfile{}, err
	}
	for _, profile := range profiles {
		if strings.EqualFold(profile.Name, name) {
			return LocalProfile{}, errProfileDuplicate
		}
	}
	verifier, err := newLockVerifier(password, "")
	if err != nil {
		return LocalProfile{}, err
	}
	parent := filepath.Join(base, profileDirName)
	if err := os.MkdirAll(parent, 0o700); err != nil {
		return LocalProfile{}, err
	}
	staging, err := os.MkdirTemp(parent, ".creating-")
	if err != nil {
		return LocalProfile{}, err
	}
	defer os.RemoveAll(staging)
	if err := verifier.save(filepath.Join(staging, profileLockFile)); err != nil {
		return LocalProfile{}, err
	}
	data, err := json.Marshal(profileDetails{Name: name})
	if err != nil {
		return LocalProfile{}, err
	}
	if err := os.WriteFile(filepath.Join(staging, profileMetadata), data, 0o600); err != nil {
		return LocalProfile{}, err
	}
	id := make([]byte, 16)
	if _, err := rand.Read(id); err != nil {
		return LocalProfile{}, err
	}
	dir := filepath.Join(parent, hex.EncodeToString(id))
	if err := os.Rename(staging, dir); err != nil {
		return LocalProfile{}, err
	}
	return LocalProfile{Name: name, Dir: dir}, nil
}
