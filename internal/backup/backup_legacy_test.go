// Modified for pshell in 2026 under the Apache License, Version 2.0.

package backup

import (
	"encoding/json"
	"errors"
	"reflect"
	"testing"
)

// sealLegacy makes a backup the way an earlier version did: the envelope is
// bound to the old brand marker, which is also what a reader must build the
// additional data from.
func sealLegacy(t *testing.T, document Document, password string) []byte {
	t.Helper()
	plain, err := json.Marshal(document)
	if err != nil {
		t.Fatal(err)
	}
	return sealUnderFormat(t, plain, legacyFormat, password)
}

func sealUnderFormat(t *testing.T, plain []byte, format, password string) []byte {
	t.Helper()
	file := envelope{Format: format, Version: version, KDF: defaultKDF}
	file.KDF.Salt = []byte("0123456789abcdef")
	gcm, err := newGCM(file.KDF.key(password))
	if err != nil {
		t.Fatal(err)
	}
	file.Nonce = make([]byte, gcm.NonceSize())
	file.Data = gcm.Seal(nil, file.Nonce, plain, file.additional())
	data, err := json.Marshal(file)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func TestALegacyBackupOpensAndANewOneUsesTheNewMarker(t *testing.T) {
	const password = "correct horse battery"
	want := sample()
	legacy := sealLegacy(t, want, password)
	got, err := Open(legacy, password)
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("a legacy backup = %+v, %v", got, err)
	}

	sealed, err := Seal(want, password)
	if err != nil {
		t.Fatal(err)
	}
	var header envelope
	if err := json.Unmarshal(sealed, &header); err != nil {
		t.Fatal(err)
	}
	if header.Format != Format {
		t.Fatalf("Seal wrote format %q", header.Format)
	}
	if got, err := Open(sealed, password); err != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("a new backup = %+v, %v", got, err)
	}
}

func TestALegacyBackupWithTheWrongPasswordOrChangedMarkerIsRefused(t *testing.T) {
	const password = "correct horse battery"
	legacy := sealLegacy(t, sample(), password)
	if _, err := Open(legacy, "wrong horse battery"); !errors.Is(err, ErrWrongPassword) {
		t.Fatalf("wrong password = %v", err)
	}
	var file envelope
	if err := json.Unmarshal(legacy, &file); err != nil {
		t.Fatal(err)
	}
	// The marker is part of the additional data: rewriting it must not let a
	// reader open the file under the new name.
	file.Format = Format
	relabelled, err := json.Marshal(file)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := Open(relabelled, password); !errors.Is(err, ErrWrongPassword) {
		t.Fatalf("a relabelled legacy backup = %v", err)
	}
}

func TestALegacyBackupOfAFutureVersionIsTooNew(t *testing.T) {
	data := sealUnderFormat(t, []byte(`{}`), legacyFormat, "correct horse battery")
	var file envelope
	if err := json.Unmarshal(data, &file); err != nil {
		t.Fatal(err)
	}
	file.Version = version + 1
	newer, err := json.Marshal(file)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := Open(newer, "correct horse battery"); !errors.Is(err, ErrTooNew) {
		t.Fatalf("a legacy backup from a newer version = %v", err)
	}
}

func TestOpenEnvelopeAnyAcceptsOnlyTheListedFormats(t *testing.T) {
	data := sealUnderFormat(t, []byte(`{}`), "custom-format", "correct horse battery")
	if _, err := OpenEnvelopeAny([]string{Format, legacyFormat}, version, data, "correct horse battery"); !errors.Is(err, ErrNotBackup) {
		t.Fatalf("an unlisted format = %v", err)
	}
	if _, err := OpenEnvelopeAny([]string{"custom-format"}, version, data, "correct horse battery"); err != nil {
		t.Fatalf("the listed format = %v", err)
	}
}
