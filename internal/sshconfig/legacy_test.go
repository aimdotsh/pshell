// Modified for pshell in 2026 under the Apache License, Version 2.0.

package sshconfig

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const (
	legacyFenceBegin = "# --- motty: begin synced hosts (edits here sync back into motty) ---"
	legacyFenceEnd   = "# --- motty: end synced hosts ---"
)

func TestALegacyFenceIsStillTheManagedRegionAndIsUpgradedOnSave(t *testing.T) {
	config, path := loadText(t, `Host mine
    HostName mine.example

`+legacyFenceBegin+`
Host web
    HostName web.example
`+legacyFenceEnd+`
`)
	if got := config.Ownership("web"); got != Managed {
		t.Fatalf("Ownership(web) = %v, want Managed", got)
	}
	if err := config.Apply(Edit{Alias: "api", HostName: str("api.example")}); err != nil {
		t.Fatal(err)
	}
	got := saved(t, config, path)
	for _, want := range []string{managedBegin, managedEnd, "Host web", "Host api"} {
		if !strings.Contains(got, want) {
			t.Fatalf("the saved file is missing %q:\n%s", want, got)
		}
	}
	if strings.Contains(got, "motty") {
		t.Fatalf("the old fence survived the save:\n%s", got)
	}
}

func TestALegacyBackupIsLeftExactlyAsItWas(t *testing.T) {
	config, path := loadText(t, "Host a\n    HostName a.example\n")
	legacy := path + legacyBackupSuffix
	const older = "the copy an earlier version kept\n"
	if err := os.WriteFile(legacy, []byte(older), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := config.Apply(Edit{Alias: "a", User: str("u")}); err != nil {
		t.Fatal(err)
	}
	if err := config.Save(); err != nil {
		t.Fatal(err)
	}
	if data, err := os.ReadFile(legacy); err != nil || string(data) != older {
		t.Fatalf("the legacy backup changed: %q, %v", data, err)
	}
	backup, err := os.ReadFile(filepath.Join(filepath.Dir(path), "config"+backupSuffix))
	if err != nil || !strings.Contains(string(backup), "HostName a.example") {
		t.Fatalf("the new backup is %q, %v", backup, err)
	}
}
