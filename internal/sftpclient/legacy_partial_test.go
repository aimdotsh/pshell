// Modified for pshell in 2026 under the Apache License, Version 2.0.

package sftpclient

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"testing"
)

// TestLegacyPartialNamesAreAdoptedOnResume checks the read-old side of the
// partial rename: an upload cut short by an earlier version continues from its
// old-brand partial, which is renamed to the current name first.
func TestLegacyPartialNamesAreAdoptedOnResume(t *testing.T) {
	worker, root := newProtocolWorker(t)
	payload := bytes.Repeat([]byte("legacy partial upload "), 1<<12)
	local := filepath.Join(t.TempDir(), "legacy.bin")
	if err := os.WriteFile(local, payload, 0o600); err != nil {
		t.Fatal(err)
	}
	prefix := int64(16 << 10)
	legacy := filepath.Join(root, legacyRemotePartialPath("legacy.bin", local))
	if err := os.WriteFile(legacy, payload[:prefix], 0o600); err != nil {
		t.Fatal(err)
	}
	id, queued := worker.QueueUpload(local, "legacy.bin", false, ExistingResume)
	result := queueResult(t, id, queued, worker)
	if result.Err != nil || result.Resumed != prefix || result.Bytes != int64(len(payload)) {
		t.Fatalf("result = %+v, want resumed %d of %d", result, prefix, len(payload))
	}
	if got, err := os.ReadFile(filepath.Join(root, "legacy.bin")); err != nil || !bytes.Equal(got, payload) {
		t.Fatalf("final = %d bytes, %v", len(got), err)
	}
	if _, err := os.Stat(legacy); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("the adopted legacy partial remains: %v", err)
	}
	if _, err := os.Stat(filepath.Join(root, remotePartialPath("legacy.bin", local))); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("the current partial remains: %v", err)
	}
}

// TestALegacyPartialOfAnotherSourceIsNotAdopted checks the source identity
// guard: another file's old partial is not offered to this upload.
func TestALegacyPartialOfAnotherSourceIsNotAdopted(t *testing.T) {
	worker, root := newProtocolWorker(t)
	payload := bytes.Repeat([]byte("legacy other source "), 1<<12)
	first := filepath.Join(t.TempDir(), "one.bin")
	second := filepath.Join(t.TempDir(), "two.bin")
	for _, path := range []string{first, second} {
		if err := os.WriteFile(path, payload, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	legacy := filepath.Join(root, legacyRemotePartialPath("target.bin", first))
	if err := os.WriteFile(legacy, payload[:1024], 0o600); err != nil {
		t.Fatal(err)
	}
	id, queued := worker.QueueUpload(second, "target.bin", false, ExistingResume)
	result := queueResult(t, id, queued, worker)
	if result.Err != nil || result.Bytes != int64(len(payload)) {
		t.Fatalf("result = %+v", result)
	}
	if _, err := os.Stat(legacy); err != nil {
		t.Fatalf("the other source's partial was touched: %v", err)
	}
}

// TestLegacyLocalPartialIsAdoptedOnResume covers the download side.
func TestLegacyLocalPartialIsAdoptedOnResume(t *testing.T) {
	worker, root := newProtocolWorker(t)
	content := []byte("0123456789abcdefghijklmnopqrstuvwxyz")
	if err := os.WriteFile(filepath.Join(root, "download.bin"), content, 0o600); err != nil {
		t.Fatal(err)
	}
	target := filepath.Join(t.TempDir(), "download.bin")
	prefix := content[:13]
	legacy := legacyLocalPartialPath(target)
	if err := os.WriteFile(legacy, prefix, 0o600); err != nil {
		t.Fatal(err)
	}
	id, queued := worker.QueueDownload("download.bin", target, false, ExistingResume)
	result := queueResult(t, id, queued, worker)
	if result.Err != nil || result.Resumed != int64(len(prefix)) || result.Bytes != int64(len(content)) {
		t.Fatalf("result = %+v", result)
	}
	if got, err := os.ReadFile(target); err != nil || !bytes.Equal(got, content) {
		t.Fatalf("content = %q, %v", got, err)
	}
	if _, err := os.Stat(legacy); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("the adopted legacy partial remains: %v", err)
	}
}

// TestANonResumeUploadIgnoresALegacyPartial keeps the write-new side strict:
// without ExistingResume the old partial is neither adopted nor removed.
func TestANonResumeUploadIgnoresALegacyPartial(t *testing.T) {
	worker, root := newProtocolWorker(t)
	payload := bytes.Repeat([]byte("fresh upload "), 1<<10)
	local := filepath.Join(t.TempDir(), "fresh.bin")
	if err := os.WriteFile(local, payload, 0o600); err != nil {
		t.Fatal(err)
	}
	legacy := filepath.Join(root, legacyRemotePartialPath("fresh.bin", local))
	stale := []byte("stale bytes")
	if err := os.WriteFile(legacy, stale, 0o600); err != nil {
		t.Fatal(err)
	}
	id, queued := worker.QueueUpload(local, "fresh.bin", false, ExistingReplace)
	result := queueResult(t, id, queued, worker)
	if result.Err != nil {
		t.Fatal(result.Err)
	}
	if got, err := os.ReadFile(filepath.Join(root, "fresh.bin")); err != nil || !bytes.Equal(got, payload) {
		t.Fatalf("final = %q, %v", got, err)
	}
	if got, err := os.ReadFile(legacy); err != nil || !bytes.Equal(got, stale) {
		t.Fatalf("the legacy partial was changed: %q, %v", got, err)
	}
}
