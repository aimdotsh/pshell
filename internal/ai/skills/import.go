// Modified for pshell in 2026 under the Apache License, Version 2.0.

package skills

import (
	"bytes"
	"crypto/rand"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

// ErrImportConflict means the profile already has a different Skill with the name.
var ErrImportConflict = errors.New("a different Skill with this name is already installed")

// Import copies the SKILL.md selected by the user into the profile. source is
// the absolute path of a Skill directory or its SKILL.md. Re-importing the same
// data succeeds, while a different file with the same name is left in place.
func Import(profile, source string) (name, body string, err error) {
	if !filepath.IsAbs(source) {
		return "", "", errors.New("use an absolute path to the Skill folder or SKILL.md")
	}
	dir, entry := filepath.Clean(source), file
	if strings.EqualFold(filepath.Base(dir), file) {
		entry, dir = filepath.Base(dir), filepath.Dir(dir)
	}
	name = filepath.Base(dir)
	if !validName(name) {
		return name, "", errors.New("the Skill folder name must use up to 64 lowercase letters, digits and single hyphens")
	}
	selected, err := os.OpenRoot(dir)
	if err != nil {
		return name, "", err
	}
	defer selected.Close()
	data, err := readSkillFile(selected, entry)
	if err != nil {
		return name, "", err
	}
	body, err = skillBody(data, name)
	if err != nil {
		return name, "", err
	}
	if _, err := Folder(profile); err != nil {
		return name, "", err
	}
	root, err := openSkills(profile)
	if err != nil {
		return name, "", err
	}
	defer root.Close()
	if err := root.Mkdir(name, 0o700); err != nil && !errors.Is(err, fs.ErrExist) {
		return name, "", err
	}
	if err := requireDirectory(root, name); err != nil {
		return name, "", err
	}
	return name, body, installSkillFile(root, filepath.Join(name, file), data)
}

func installSkillFile(root *os.Root, target string, data []byte) error {
	staged := ".import-" + rand.Text()
	f, err := root.OpenFile(staged, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return err
	}
	defer root.Remove(staged)
	_, writeErr := f.Write(data)
	if err := errors.Join(writeErr, f.Close()); err != nil {
		return err
	}
	// Publish the complete file atomically without replacing an installed Skill.
	if err := root.Link(staged, target); !errors.Is(err, fs.ErrExist) {
		return err
	}
	inPlace, err := readSkillFile(root, target)
	if err != nil {
		return err
	}
	if !bytes.Equal(data, inPlace) {
		return ErrImportConflict
	}
	return nil
}
