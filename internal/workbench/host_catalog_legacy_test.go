// Modified for pshell in 2026 under the Apache License, Version 2.0.

package workbench

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/vivaui/viva/app"
	"pshell/internal/backup"
)

func TestALegacyEncryptedHostCatalogStillImportsWithItsSecrets(t *testing.T) {
	const password = "legacy-catalog-passphrase"
	document := hostCatalogDocument{
		Format:  legacyHostCatalogFormat,
		Version: hostCatalogSchemaVersion,
		Hosts: []savedHost{{
			ID: "host_legacy", Label: "Legacy", Address: "legacy.example.com", User: "me", Port: 22,
		}},
		Secrets: []hostCatalogSecret{{
			Name: hostSecretName("host_legacy", hostPasswordPart), Value: "legacy-pw",
		}},
	}
	plain, err := json.Marshal(document)
	if err != nil {
		t.Fatal(err)
	}
	sealed, err := backup.SealEnvelope(legacyHostCatalogEncryptedFormat, hostCatalogEncryptedVersion, plain, password)
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "legacy-encrypted.json")
	if err := os.WriteFile(path, sealed, 0o600); err != nil {
		t.Fatal(err)
	}

	options := freshOptions(t)
	options.OpenFiles = func(app.OpenFileOptions) ([]string, error) { return []string{path}, nil }
	state := New(options)
	t.Cleanup(state.Close)
	state.Click(hitImportHostCatalog)
	if state.modal != modalForm {
		t.Fatalf("an encrypted catalog did not ask for its password: modal=%v", state.modal)
	}
	fillForm(state, password)
	state.Click(hitFormSubmit)
	if state.modal != modalNone {
		t.Fatalf("the legacy catalog did not open: %q", state.form.dialogError)
	}
	if len(state.hosts) != 1 || state.hosts[0].Label != "Legacy" {
		t.Fatalf("hosts = %+v", state.hosts)
	}
	if value, found, err := state.secrets.vault.Get(hostSecretName("host_legacy", hostPasswordPart)); err != nil || !found || value != "legacy-pw" {
		t.Fatalf("imported secret = %q, %v, %v", value, found, err)
	}
}

func TestHostCatalogWritesOnlyTheCurrentFormatMarkers(t *testing.T) {
	state := newTestState(t, testOptions(t))
	document, err := state.buildHostCatalogDocument(state.hosts, false)
	if err != nil {
		t.Fatal(err)
	}
	if document.Format != "pshell-host-catalog" || strings.Contains(document.Format, "motty") {
		t.Fatalf("plain catalog format = %q", document.Format)
	}
	if hostCatalogEncryptedFormat != "pshell-host-catalog-encrypted" || strings.Contains(hostCatalogEncryptedFormat, "motty") {
		t.Fatalf("encrypted catalog format = %q", hostCatalogEncryptedFormat)
	}
}
