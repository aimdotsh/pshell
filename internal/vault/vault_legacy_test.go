// Modified for pshell in 2026 under the Apache License, Version 2.0.

package vault

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"testing"
)

// legacySeal seals plain the way an earlier version did: the record id is the
// keyed hash of the name under the legacy brand string.
func legacySeal(key []byte, plain plainRecord) (record, error) {
	gcm, err := newGCM(key)
	if err != nil {
		return record{}, err
	}
	data, err := json.Marshal(plain)
	if err != nil {
		return record{}, err
	}
	id := legacyRecordID(key, plain.Name)
	nonce := make([]byte, gcm.NonceSize())
	nonce = bytes.Repeat([]byte{5}, len(nonce))
	return record{ID: id, Data: gcm.Seal(nonce, nonce, data, id)}, nil
}

// legacyRecordsVault writes a vault of the current file layout whose records
// carry the old brand's ids.
func legacyRecordsVault(t *testing.T, secrets map[string]string) (string, *memoryKeystore, []byte) {
	t.Helper()
	keys := &memoryKeystore{}
	key := bytes.Repeat([]byte{7}, keySize)
	if err := keys.Store(KeyService, KeyAccount, key); err != nil {
		t.Fatal(err)
	}
	file := fileData{Version: fileVersion}
	for name, value := range secrets {
		sealed, err := legacySeal(key, plainRecord{Name: name, Value: value, Stamp: "s1"})
		if err != nil {
			t.Fatal(err)
		}
		file.Records = append(file.Records, sealed)
	}
	path := filepath.Join(t.TempDir(), "vault.json")
	data, err := json.MarshalIndent(file, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	data = append(data, '\n')
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatal(err)
	}
	return path, keys, key
}

func recordIDPresent(t *testing.T, path string, key []byte, name string) (legacy, current bool) {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var file fileData
	if err := json.Unmarshal(data, &file); err != nil {
		t.Fatal(err)
	}
	old, now := legacyRecordID(key, name), recordID(key, name)
	for _, entry := range file.Records {
		if bytes.Equal(entry.ID, old) {
			legacy = true
		}
		if bytes.Equal(entry.ID, now) {
			current = true
		}
	}
	return legacy, current
}

func TestLegacyRecordIDsAreRead(t *testing.T) {
	path, keys, _ := legacyRecordsVault(t, map[string]string{"a": "alpha", "b": "bee"})
	vault, err := Open(path, keys)
	if err != nil {
		t.Fatal(err)
	}
	for name, want := range map[string]string{"a": "alpha", "b": "bee"} {
		got, found, err := vault.Get(name)
		if err != nil || !found || got != want {
			t.Fatalf("Get(%q) = %q, %v, %v", name, got, found, err)
		}
	}
	names, err := vault.Names()
	if err != nil || len(names) != 2 || names[0] != "a" || names[1] != "b" {
		t.Fatalf("Names = %v, %v", names, err)
	}
	if vault.Len() != 2 {
		t.Fatalf("Len = %d", vault.Len())
	}
}

func TestAWriteReplacesTheLegacyIDWithTheCurrentOne(t *testing.T) {
	path, keys, key := legacyRecordsVault(t, map[string]string{"a": "alpha", "b": "bee"})
	vault, err := Open(path, keys)
	if err != nil {
		t.Fatal(err)
	}
	if err := vault.Set("a", "changed"); err != nil {
		t.Fatal(err)
	}
	legacy, current := recordIDPresent(t, path, key, "a")
	if legacy || !current {
		t.Fatalf("after Set: legacy id present=%v, current id present=%v", legacy, current)
	}
	if legacy, current := recordIDPresent(t, path, key, "b"); !legacy || current {
		t.Fatalf("an untouched record: legacy id present=%v, current id present=%v", legacy, current)
	}
	if got, found, err := vault.Get("a"); err != nil || !found || got != "changed" {
		t.Fatalf("Get after Set = %q, %v, %v", got, found, err)
	}
	if got, found, err := vault.Get("b"); err != nil || !found || got != "bee" {
		t.Fatalf("the untouched secret = %q, %v, %v", got, found, err)
	}
}

func TestDeleteAndMergeWorkOnLegacyIDs(t *testing.T) {
	path, keys, key := legacyRecordsVault(t, map[string]string{"a": "alpha", "b": "bee"})
	vault, err := Open(path, keys)
	if err != nil {
		t.Fatal(err)
	}
	vault.SetStamper(func() (string, error) { return "s2", nil })
	if err := vault.Delete("a"); err != nil {
		t.Fatal(err)
	}
	if legacy, current := recordIDPresent(t, path, key, "a"); legacy || !current {
		t.Fatalf("a stamped delete did not re-seal with the current id: legacy=%v current=%v", legacy, current)
	}
	if _, found, err := vault.Get("a"); err != nil || found {
		t.Fatalf("the deleted secret = found %v, err %v", found, err)
	}

	// Merge by name: the legacy record is replaced in place, with the new id,
	// and no duplicate is created.
	applied, err := vault.Merge([]Secret{{Name: "b", Value: "theirs", Stamp: "s3"}})
	if err != nil || len(applied) != 1 {
		t.Fatalf("Merge = %+v, %v", applied, err)
	}
	if legacy, current := recordIDPresent(t, path, key, "b"); legacy || !current {
		t.Fatalf("after Merge: legacy id present=%v, current id present=%v", legacy, current)
	}
	names, _ := vault.Names()
	if len(names) != 1 || names[0] != "b" {
		t.Fatalf("Merge duplicated a name: Names = %v", names)
	}
	if got, found, err := vault.Get("b"); err != nil || !found || got != "theirs" {
		t.Fatalf("Get after Merge = %q, %v, %v", got, found, err)
	}

	// Merging the same name again updates the one record.
	if _, err := vault.Merge([]Secret{{Name: "b", Value: "later", Stamp: "s4"}}); err != nil {
		t.Fatal(err)
	}
	secrets := mustExport(t, vault)
	live := 0
	for _, secret := range secrets {
		if secret.Name != "b" || secret.Deleted {
			continue
		}
		live++
		if secret.Value != "later" {
			t.Fatalf("the updated record holds %q", secret.Value)
		}
	}
	if live != 1 {
		t.Fatalf("a second merge left %d live records for b: %+v", live, secrets)
	}
}

func TestAMixedVaultReadsBothIDFormats(t *testing.T) {
	path, keys, _ := legacyRecordsVault(t, map[string]string{"old": "from-legacy"})
	vault, err := Open(path, keys)
	if err != nil {
		t.Fatal(err)
	}
	if err := vault.Set("new", "from-current"); err != nil {
		t.Fatal(err)
	}
	reopened, err := Open(path, keys)
	if err != nil {
		t.Fatal(err)
	}
	for name, want := range map[string]string{"old": "from-legacy", "new": "from-current"} {
		if got, found, err := reopened.Get(name); err != nil || !found || got != want {
			t.Fatalf("Get(%q) = %q, %v, %v", name, got, found, err)
		}
	}
	names, _ := reopened.Names()
	if len(names) != 2 {
		t.Fatalf("Names = %v", names)
	}
	secrets := mustExport(t, reopened)
	if len(secrets) != 2 || secrets[0].Name != "new" || secrets[1].Name != "old" {
		t.Fatalf("Export = %+v", secrets)
	}
}

func TestATamperedLegacyRecordIsCorrupt(t *testing.T) {
	path, keys, _ := legacyRecordsVault(t, map[string]string{"a": "alpha"})
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var file fileData
	if err := json.Unmarshal(data, &file); err != nil {
		t.Fatal(err)
	}
	file.Records[0].Data[len(file.Records[0].Data)-1] ^= 1
	tampered, err := json.Marshal(file)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, tampered, 0o600); err != nil {
		t.Fatal(err)
	}
	vault, err := Open(path, keys)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := vault.Get("a"); !errors.Is(err, ErrCorrupt) {
		t.Fatalf("a flipped bit in a legacy record = %v", err)
	}
	if _, err := vault.Names(); !errors.Is(err, ErrCorrupt) {
		t.Fatalf("Names over a damaged legacy record = %v", err)
	}
}

func TestALegacyWrappedKeyIsOpenedAndConverted(t *testing.T) {
	path := legacyVault(t, "correct horse", map[string]string{"a": "alpha"})
	keys := &memoryKeystore{}
	vault, err := Open(path, keys)
	if err != nil {
		t.Fatal(err)
	}
	if err := vault.ConvertLegacy("wrong horse"); !errors.Is(err, ErrWrongPassword) {
		t.Fatalf("a wrong password = %v", err)
	}
	if err := vault.ConvertLegacy("correct horse"); err != nil {
		t.Fatalf("the legacy AAD was not accepted: %v", err)
	}
	if got, found, err := vault.Get("a"); err != nil || !found || got != "alpha" {
		t.Fatalf("after converting = %q, %v, %v", got, found, err)
	}
}
