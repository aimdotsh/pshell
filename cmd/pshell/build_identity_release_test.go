//go:build !dev

// Modified for pshell in 2026 under the Apache License, Version 2.0.

package main

import (
	"testing"

	"pshell/internal/buildinfo"
)

// A plain go run is a release build even when it comes from a development tree.
func TestPlainBuildKeepsReleaseIdentity(t *testing.T) {
	if buildinfo.ProductName != "pshell" || mainWindowTitle() != "pshell" {
		t.Fatalf("ProductName = %q, window title = %q", buildinfo.ProductName, mainWindowTitle())
	}
}
