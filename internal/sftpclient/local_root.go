// Modified for pshell in 2026 under the Apache License, Version 2.0.

package sftpclient

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// A download that organizes itself under a folder of the user's own (a
// server's folder and a day's folder inside the download root) writes through
// folders this process owns. A link planted in one of them, before the
// transfer or while it runs, would otherwise carry the download out of the
// download root: the plain path is followed by every mkdir the worker makes.
//
// The root bounds the write. Every folder the worker creates below it is made
// with a real mkdir that refuses to follow a link, and every path it writes
// is checked against the root before the file is opened.

// PathWithinRoot reports whether path lies inside root. The comparison is
// component-wise, so a root that is itself a volume root ("/" or "C:\") still
// holds its descendants, and a path that leaves the root is refused.
func PathWithinRoot(root, path string) bool {
	if root == "" {
		return true
	}
	resolvedRoot, ok := resolveExisting(root)
	if !ok {
		return false
	}
	resolved, ok := resolveExisting(path)
	if !ok {
		return false
	}
	relative, err := filepath.Rel(resolvedRoot, resolved)
	if err != nil || filepath.IsAbs(relative) {
		return false
	}
	if relative == "." {
		return true
	}
	return relative != ".." && !strings.HasPrefix(relative, ".."+string(filepath.Separator))
}

// resolveExisting resolves the links of the longest part of path that exists,
// keeping the rest as it was written. A folder that is about to be made is
// resolved through the folder that holds it.
func resolveExisting(path string) (string, bool) {
	current := filepath.Clean(path)
	remaining := ""
	for {
		resolved, err := filepath.EvalSymlinks(current)
		if err == nil {
			if remaining == "" {
				return resolved, true
			}
			return filepath.Join(resolved, remaining), true
		}
		// A path that exists but cannot be resolved is a dangling link (or
		// unreadable); either way it does not lead inside the root, and it
		// must not be mistaken for a folder that is simply not there yet.
		if _, lstatErr := os.Lstat(current); lstatErr == nil {
			return "", false
		}
		parent := filepath.Dir(current)
		if parent == current {
			return "", false
		}
		remaining = filepath.Join(filepath.Base(current), remaining)
		current = parent
	}
}

// PrepareLocalFolder creates the folder path, keeping it inside root when one
// is given. A level that already exists must be a real folder: a link is
// refused rather than followed, and a level another transfer made first is
// used after it was checked.
func PrepareLocalFolder(path, root string, perm os.FileMode) error {
	return prepareLocalFolder(path, root, perm)
}

// prepareLocalFolder creates the folder path, keeping it inside root when one
// is given. A level that already exists must be a real folder: a link is
// refused rather than followed.
func prepareLocalFolder(path, root string, perm os.FileMode) error {
	if root == "" {
		return os.MkdirAll(path, perm)
	}
	root = filepath.Clean(root)
	path = filepath.Clean(path)
	relative, err := filepath.Rel(root, path)
	if err != nil || filepath.IsAbs(relative) {
		return fmt.Errorf("%w: %s", ErrPathTraversal, path)
	}
	if relative == ".." || strings.HasPrefix(relative, ".."+string(filepath.Separator)) {
		return fmt.Errorf("%w: %s", ErrPathTraversal, path)
	}
	if err := os.MkdirAll(root, 0o755); err != nil {
		return err
	}
	current := root
	for _, part := range strings.Split(relative, string(filepath.Separator)) {
		if part == "" || part == "." {
			continue
		}
		current = filepath.Join(current, part)
		info, err := os.Lstat(current)
		switch {
		case os.IsNotExist(err):
			if err := os.Mkdir(current, perm); err != nil && !os.IsExist(err) {
				return err
			}
			// Another transfer may have made the same folder first; the check
			// below decides whether it may be used.
			info, err = os.Lstat(current)
			if err != nil {
				return err
			}
		case err != nil:
			return err
		}
		if info.Mode()&os.ModeSymlink != 0 {
			return fmt.Errorf("%w: %s", ErrSymbolicLink, current)
		}
		if !info.IsDir() {
			return &ConflictError{Path: current}
		}
	}
	return nil
}

// verifyLocalParent checks the folder a file is about to be written into.
// A folder that was swapped for a link after it was made would take the write
// out of the root.
func verifyLocalParent(path, root string) error {
	if root == "" {
		return nil
	}
	parent := filepath.Dir(filepath.Clean(path))
	info, err := os.Lstat(parent)
	if err != nil {
		return err
	}
	if info.Mode()&os.ModeSymlink != 0 {
		return fmt.Errorf("%w: %s", ErrSymbolicLink, parent)
	}
	if !info.IsDir() {
		return &ConflictError{Path: parent}
	}
	if !PathWithinRoot(root, parent) {
		return fmt.Errorf("%w: %s", ErrPathTraversal, parent)
	}
	return nil
}
