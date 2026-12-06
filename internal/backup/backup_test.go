// Modified for pshell in 2026 under the Apache License, Version 2.0.

package backup

import (
	"bytes"
	"encoding/json"
	"errors"
	"reflect"
	"strings"
	"testing"
	"time"

	"pshell/internal/configstore"
	"pshell/internal/vault"
)

func sample() Document {
	return Document{
		Created: time.Unix(1_700_000_000, 0).UTC(),
		Device:  "0a1b2c3d",
		Records: []configstore.Record{
			{Kind: "host", ID: "h1", Stamp: "00018bcfe56800.0000.0a1b2c3d", Payload: json.RawMessage(`{"d":{"label":"Production","address":"prod.example.com"}}`)},
			{Kind: "host", ID: "h2", Stamp: "00018bcfe56801.0000.0a1b2c3d", Deleted: true},
		},
		KnownHosts: "prod.example.com ssh-ed25519 AAAA\n",
		Secrets: []vault.Secret{
			{Name: "password:deploy@prod.example.com:22", Value: "hunter2", Stamp: "00018bcfe56800.0001.0a1b2c3d"},
			{Name: "otp:deploy@prod.example.com:22", Value: "otpauth://totp/x?secret=ABC", Stamp: "00018bcfe56800.0002.0a1b2c3d"},
			{Name: "password:gone", Stamp: "00018bcfe56802.0000.0a1b2c3d", Deleted: true},
		},
	}
}

func TestASealedBackupOpensWithItsPasswordAndHidesEverythingElse(t *testing.T) {
	sealed, err := Seal(sample(), "correct horse")
	if err != nil {
		t.Fatal(err)
	}
	for _, leak := range []string{"hunter2", "prod.example.com", "Production", "otpauth", "ssh-ed25519"} {
		if bytes.Contains(sealed, []byte(leak)) {
			t.Fatalf("the sealed file shows %q", leak)
		}
	}
	opened, err := Open(sealed, "correct horse")
	if err != nil {
		t.Fatal(err)
	}
	want := sample()
	if !opened.Created.Equal(want.Created) || opened.Device != want.Device || opened.KnownHosts != want.KnownHosts ||
		!reflect.DeepEqual(opened.Records, want.Records) || !reflect.DeepEqual(opened.Secrets, want.Secrets) {
		t.Fatalf("opened %+v", opened)
	}
}

func TestTwoSealsOfTheSameBackupDiffer(t *testing.T) {
	a, _ := Seal(sample(), "correct horse")
	b, _ := Seal(sample(), "correct horse")
	if bytes.Equal(a, b) {
		t.Fatal("the salt and nonce are not fresh")
	}
}

func TestAWrongPasswordAndAChangedFileAreBothRefused(t *testing.T) {
	sealed, _ := Seal(sample(), "correct horse")
	if _, err := Open(sealed, "battery staple"); !errors.Is(err, ErrWrongPassword) {
		t.Fatalf("wrong password: %v", err)
	}
	var file envelope
	json.Unmarshal(sealed, &file)
	file.Data[len(file.Data)/2] ^= 1
	tampered, _ := json.Marshal(file)
	if _, err := Open(tampered, "correct horse"); !errors.Is(err, ErrWrongPassword) {
		t.Fatalf("changed data: %v", err)
	}
	// The readable costs are bound too: weakening them does not open anything.
	json.Unmarshal(sealed, &file)
	file.KDF.Time = 1
	cheaper, _ := json.Marshal(file)
	if _, err := Open(cheaper, "correct horse"); !errors.Is(err, ErrWrongPassword) {
		t.Fatalf("changed costs: %v", err)
	}
}

func TestOnlyBackupsOfThisProgramAreRecognised(t *testing.T) {
	for name, data := range map[string]string{
		"empty": "", "text": "hello", "other json": `{"format":"something-else"}`,
		"absurd cost": `{"format":"pshell-backup","version":2,"kdf":{"name":"argon2id","time":999999,"memory_kib":65536,"threads":4,"salt":"AAAAAAAAAAAAAAAAAAAAAA=="},"nonce":"AAAA","data":"AAAA"}`,
	} {
		if _, err := Open([]byte(data), "correct horse"); !errors.Is(err, ErrNotBackup) {
			t.Errorf("%s: %v", name, err)
		}
	}
	newer, _ := json.Marshal(envelope{Format: Format, Version: version + 1})
	if _, err := Open(newer, "correct horse"); !errors.Is(err, ErrTooNew) {
		t.Errorf("newer: %v", err)
	}
}

func TestAShortPasswordIsRefusedAtSealing(t *testing.T) {
	if _, err := Seal(sample(), strings.Repeat("a", MinPasswordLength-1)); !errors.Is(err, ErrWeakPassword) {
		t.Fatalf("err = %v", err)
	}
}

func TestNewBackupPasswordsRejectCommonAndRepeatedValues(t *testing.T) {
	for _, password := range []string{"  Password1234  ", strings.Repeat("密", 12), "七个字符太短了"} {
		if err := ValidateNewPassword(password); !errors.Is(err, ErrWeakPassword) {
			t.Fatalf("new password policy returned %v", err)
		}
	}
}

func TestAnOlderBackupWithAnEightCharacterPasswordStillOpens(t *testing.T) {
	const password = "old-pass"
	plain, err := json.Marshal(sample())
	if err != nil {
		t.Fatal(err)
	}
	file := envelope{Format: Format, Version: version, KDF: defaultKDF}
	file.KDF.Salt = make([]byte, saltSize)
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
	if got, err := Open(data, password); err != nil || !reflect.DeepEqual(got, sample()) {
		t.Fatalf("opening older backup: %v", err)
	}
}
