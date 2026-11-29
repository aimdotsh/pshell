//go:build !windows

// Modified for pshell in 2026 under the Apache License, Version 2.0.

package workbench

import (
	"context"
	"strings"
	"testing"

	"github.com/creack/pty"
	"pshell/internal/serial"
)

func TestSerialHostRejectsAPseudoTerminal(t *testing.T) {
	master, slave, err := pty.Open()
	if err != nil {
		t.Skipf("no pseudo-terminal: %v", err)
	}
	defer master.Close()
	defer slave.Close()

	shell, err := openStream(context.Background(), streamRequest{
		Host: Host{Address: slave.Name(), Protocol: protocolSerial, Line: serial.Default},
	})
	if shell != nil {
		shell.Close()
	}
	if err == nil || !strings.Contains(err.Error(), "serial") {
		t.Fatalf("unexpected serial result: %v", err)
	}
}
