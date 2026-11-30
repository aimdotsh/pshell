// Modified for pshell in 2026 under the Apache License, Version 2.0.

// Package skills reads explicitly selected workflows from a profile's skills folder.
package skills

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"unicode/utf8"

	"gopkg.in/yaml.v3"
)

const (
	folder = "skills"
	file   = "SKILL.md"
	limit  = 64 << 10
)

var skillName = regexp.MustCompile(`^[a-z0-9]+(-[a-z0-9]+)*$`)

func validName(name string) bool { return len(name) <= 64 && skillName.MatchString(name) }

// Folder creates the profile's skills folder so the user can install workflows.
func Folder(profile string) (string, error) {
	root, err := os.OpenRoot(profile)
	if err != nil {
		return "", err
	}
	defer root.Close()
	if err := root.Mkdir(folder, 0o700); err != nil && !errors.Is(err, fs.ErrExist) {
		return "", err
	}
	if err := requireDirectory(root, folder); err != nil {
		return "", err
	}
	return filepath.Join(profile, folder), nil
}

// List returns installed skill names in directory order by name.
func List(profile string) ([]string, error) {
	root, err := openSkills(profile)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	defer root.Close()
	entries, err := fs.ReadDir(root.FS(), ".")
	if err != nil {
		return nil, err
	}
	var names []string
	for _, entry := range entries {
		name := entry.Name()
		if !entry.IsDir() || !validName(name) {
			continue
		}
		info, err := root.Lstat(filepath.Join(name, file))
		if err == nil && info.Mode().IsRegular() {
			names = append(names, name)
		}
	}
	return names, nil
}

// Load reads the Markdown instructions of one named skill. Frontmatter may
// describe the workflow, but may never change the application's tool access.
func Load(profile, name string) (string, error) {
	if !validName(name) {
		return "", errors.New("use up to 64 lowercase letters, digits and single hyphens for the skill name")
	}
	root, err := openSkills(profile)
	if err != nil {
		return "", err
	}
	defer root.Close()
	if err := requireDirectory(root, name); err != nil {
		return "", err
	}
	data, err := readSkillFile(root, filepath.Join(name, file))
	if err != nil {
		return "", err
	}
	return skillBody(data, name)
}

func readSkillFile(root *os.Root, path string) ([]byte, error) {
	info, err := root.Lstat(path)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, errors.New("SKILL.md must be a regular file")
	}
	if info.Size() > limit {
		return nil, errors.New("SKILL.md exceeds 64 KiB")
	}
	f, err := root.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, limit+1))
	if err != nil {
		return nil, err
	}
	if len(data) > limit {
		return nil, errors.New("SKILL.md exceeds 64 KiB")
	}
	return data, nil
}

func skillBody(data []byte, name string) (string, error) {
	if !utf8.Valid(data) || strings.ContainsRune(string(data), 0) {
		return "", errors.New("SKILL.md must be UTF-8 text")
	}
	body, err := instructions(strings.TrimPrefix(strings.ReplaceAll(string(data), "\r\n", "\n"), "\ufeff"), name)
	if err != nil {
		return "", err
	}
	if body = strings.TrimSpace(body); body == "" {
		return "", errors.New("SKILL.md has no instructions")
	}
	return body, nil
}

func openSkills(profile string) (*os.Root, error) {
	root, err := os.OpenRoot(profile)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	if err := requireDirectory(root, folder); err != nil {
		return nil, err
	}
	return root.OpenRoot(folder)
}

func requireDirectory(root *os.Root, path string) error {
	info, err := root.Lstat(path)
	if err != nil {
		return err
	}
	if !info.IsDir() {
		return fmt.Errorf("%s must be a directory", path)
	}
	return nil
}

func instructions(value, name string) (string, error) {
	value, hasFrontmatter := strings.CutPrefix(value, "---\n")
	if !hasFrontmatter {
		return value, nil
	}
	frontmatter, body, found := strings.Cut("\n"+value, "\n---\n")
	if !found {
		return "", errors.New("SKILL.md frontmatter is missing its closing ---")
	}
	var metadata struct {
		Name string `yaml:"name"`
	}
	if err := yaml.Unmarshal([]byte(frontmatter), &metadata); err != nil {
		return "", errors.New("SKILL.md frontmatter is invalid YAML")
	}
	if metadata.Name != "" && metadata.Name != name {
		return "", errors.New("SKILL.md name must match its folder name")
	}
	return body, nil
}
