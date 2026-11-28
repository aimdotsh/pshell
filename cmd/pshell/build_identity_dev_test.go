//go:build dev

// Modified for pshell in 2026 under the Apache License, Version 2.0.

package main

import (
	"testing"

	"pshell/internal/buildinfo"
)

func TestDevBuildUsesDevelopmentIdentity(t *testing.T) {
	if buildinfo.ProductName != "pshell Dev" || mainWindowTitle() != "pshell Dev" {
		t.Fatalf("ProductName = %q, window title = %q", buildinfo.ProductName, mainWindowTitle())
	}
}
