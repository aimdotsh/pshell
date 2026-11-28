//go:build !darwin && !windows && !linux

// Modified for pshell in 2026 under the Apache License, Version 2.0.

package main

import "log"

func main() {
	log.Fatal("pshell: the interactive shell currently requires the macOS or Windows Viva backend")
}
