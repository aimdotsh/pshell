//go:build darwin || windows || linux

// Modified for pshell in 2026 under the Apache License, Version 2.0.

package main

import (
	"context"
	"flag"
	"fmt"
	"net/http"
	"os"
	"os/signal"

	"pshell/internal/ai/mcp"
)

// runMCPBridge lets a client that only speaks MCP over stdio use the running
// application: `pshell mcp-bridge --url http://127.0.0.1:PORT/mcp`, with the
// token in PSHELL_MCP_TOKEN (a flag would show in the process list).
func runMCPBridge(args []string) int {
	flags := flag.NewFlagSet("mcp-bridge", flag.ContinueOnError)
	url := flags.String("url", "", "the MCP endpoint shown in Settings")
	if err := flags.Parse(args); err != nil {
		return 2
	}
	token := os.Getenv("PSHELL_MCP_TOKEN")
	if *url == "" || token == "" {
		fmt.Fprintln(os.Stderr, "usage: PSHELL_MCP_TOKEN=... pshell mcp-bridge --url http://127.0.0.1:PORT/mcp")
		return 2
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	if err := mcp.Bridge(ctx, os.Stdin, os.Stdout, *url, token, http.DefaultClient); err != nil && ctx.Err() == nil {
		fmt.Fprintln(os.Stderr, "pshell mcp-bridge:", err)
		return 1
	}
	return 0
}
