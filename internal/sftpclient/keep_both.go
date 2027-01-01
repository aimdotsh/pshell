package sftpclient

import (
	"errors"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"strconv"
	"strings"
)

const maxCopyNames = 1000

func numberedCopy(name string, n int) string {
	ext := path.Ext(name)
	if ext == name {
		ext = ""
	}
	stem := strings.TrimSuffix(name, ext)
	if i := strings.LastIndex(stem, " ("); i > 0 && strings.HasSuffix(stem, ")") {
		if start, err := strconv.ParseUint(stem[i+2:len(stem)-1], 10, 32); err == nil && start > 0 {
			return fmt.Sprintf("%s (%d)%s", stem[:i], start+uint64(n), ext)
		}
	}
	return fmt.Sprintf("%s (%d)%s", stem, n, ext)
}

// create must itself be exclusive. Some SFTP servers report only generic
// failure for EEXIST, so check the directory entry after a failed attempt.
func createCopy(original string, remote bool, stat func(string) (os.FileInfo, error), create func(string) error) (string, error) {
	dir, name := filepath.Split(original)
	if remote {
		dir, name = path.Split(original)
	}
	candidate := original
	for n := 0; n <= maxCopyNames; n++ {
		if n > 0 {
			candidate = dir + numberedCopy(name, n)
		}
		err := create(candidate)
		if err == nil {
			return candidate, nil
		}
		if errors.Is(err, ErrCanceled) {
			return "", err
		}
		if !errors.Is(err, os.ErrExist) {
			if _, statErr := stat(candidate); statErr != nil {
				return "", fmt.Errorf("keep both: %s: %w", candidate, err)
			}
		}
	}
	return "", fmt.Errorf("keep both: no free name for %s after %d numbered copies", original, maxCopyNames)
}

func (worker *Worker) copyDestination(id uint64, original, actual string) {
	if original == actual {
		return
	}
	worker.mu.Lock()
	defer worker.mu.Unlock()
	if record := worker.transferLocked(id); record != nil {
		record.renamedPaths = append(record.renamedPaths, actual)
		s := &record.snapshot
		if s.Destination == original && s.Operation != OperationRemoteCopy {
			s.Destination = actual
		} else {
			s.LastCopy = actual
		}
	}
}
