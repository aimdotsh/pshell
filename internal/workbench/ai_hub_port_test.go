//go:build windows || darwin || linux

// Modified for pshell in 2026 under the Apache License, Version 2.0.

package workbench

import (
	"net"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"pshell/internal/ai/mcp"
	"pshell/internal/ai/store"
)

func TestAnOccupiedMCPPortReplacesTheToken(t *testing.T) {
	occupied, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer occupied.Close()
	path := filepath.Join(t.TempDir(), "ai.db")
	db, err := store.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	oldToken := mcp.GenerateToken()
	for key, value := range map[string]string{
		"ai.mcp.enabled": "on", "ai.mcp.token": oldToken,
		"ai.mcp.port": strconv.Itoa(occupied.Addr().(*net.TCPAddr).Port),
	} {
		if err := db.SetSetting(key, value); err != nil {
			t.Fatal(err)
		}
	}
	hub := NewAIHub(path)
	defer hub.Close()
	if err := hub.Reconfigure(); err != nil {
		t.Fatal(err)
	}
	if hub.Address() == "" || strings.Contains(hub.Address(), occupied.Addr().String()+"/mcp") {
		t.Fatalf("unexpected MCP address %q", hub.Address())
	}
	token, _, err := db.Setting("ai.mcp.token")
	if err != nil || len(token) < mcp.MinTokenLen || token == oldToken || token != hub.token {
		t.Fatal("the hub did not activate and persist a replacement token")
	}
}

// The address the settings page shows is the one a client was configured with;
// it must survive the application quitting and starting again.
func TestTheMCPAddressSurvivesARestart(t *testing.T) {
	path := filepath.Join(t.TempDir(), "ai.db")
	start := func() (*AIHub, string) {
		t.Helper()
		db, err := store.Open(path)
		if err != nil {
			t.Fatal(err)
		}
		for key, value := range map[string]string{"ai.mcp.enabled": "on", "ai.mcp.mode": "observe"} {
			if err := db.SetSetting(key, value); err != nil {
				t.Fatal(err)
			}
		}
		db.Close()
		hub := NewAIHub(path)
		if err := hub.Reconfigure(); err != nil {
			t.Fatal(err)
		}
		address := hub.Address()
		if address == "" {
			t.Fatal("the hub did not start")
		}
		return hub, address
	}
	first, address := start()
	first.Close()
	second, again := start()
	defer second.Close()
	if again != address {
		t.Fatalf("the address changed from %s to %s across a restart", address, again)
	}
	// The port that was taken is the one the settings carry, so the next start
	// asks for it instead of the default again.
	db, err := store.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	remembered, _, err := db.Setting("ai.mcp.port")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := strconv.Atoi(remembered); err != nil {
		t.Fatalf("remembered port %q is not a number", remembered)
	}
	if !strings.HasSuffix(address, ":"+remembered+"/mcp") {
		t.Fatalf("address %q does not carry the remembered port %q", address, remembered)
	}
}
