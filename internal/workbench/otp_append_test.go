// Copyright 2026 pshell contributors
// SPDX-License-Identifier: Apache-2.0

package workbench

import (
	"context"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"pshell/internal/desktop"
	"pshell/internal/sshconn"
)

func TestOTPAppendPersistence(t *testing.T) {
	state, _ := otpState(t)
	for _, enabled := range []bool{false, true, false} {
		editProduction(t, state)
		if !state.editor.otpSaved {
			typeInto(state, hitDialogOTP, testOTPSeed)
		}
		if state.editor.otpAppendToPassword != enabled {
			state.Click(hitDialogOTPAppend)
		}
		state.Click(hitDialogSubmit)
		path := state.options.StatePath
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(string(data), testOTPSeed) || strings.Contains(string(data), "otp_append_to_password") != enabled {
			t.Fatal("unexpected seed or append field in saved state")
		}
		saved, _, err := loadState(path)
		if err != nil {
			t.Fatal(err)
		}
		var restored Host
		if !restored.applyTransport(saved.Hosts[0].savedTransport) || restored.OTPAppendToPassword != enabled {
			t.Fatalf("append did not round trip as %v", enabled)
		}
	}
}

func TestOTPAppendSSHRetry(t *testing.T) {
	for _, enabled := range []bool{false, true} {
		state, world := otpState(t)
		editProduction(t, state)
		typeInto(state, hitDialogOTP, testOTPSeed)
		if enabled {
			state.Click(hitDialogOTPAppend)
		}
		state.Click(hitDialogSubmit)
		const password = " p@ss "
		if err := state.secrets.vault.Set(prodPasswordName, password); err != nil {
			t.Fatal(err)
		}
		fake := connect(t, state, world)
		askForCode(state, fake, 1, "")
		want := password
		if enabled {
			want += testOTPCode
		}
		if !slices.Equal(fake.passwords, []string{want}) {
			t.Fatalf("wrong initial password (append %v)", enabled)
		}
		if !enabled {
			continue
		}
		askForCode(state, fake, 2, "Password: ")
		if state.modal != modalPassword {
			t.Fatal("expected retry")
		}
		if v, ok := vaultValue(t, state, prodPasswordName); !ok || v != password {
			t.Fatal("retry discarded base password")
		}
		state.passwordFields[0].Insert(password)
		state.secrets.save = true
		session := state.promptSession()
		state.options.WallNow = func() time.Time { return time.Unix(60, 0) }
		state.submitPassword()
		if !slices.Equal(fake.passwords, []string{want, password + "359152"}) || session.pendingSecretValue != password {
			t.Fatal("retry reused code or staged combined password")
		}
		askForCode(state, fake, 3, "Verification code: ")
		if state.modal != modalPassword || len(fake.passwords) != 2 {
			t.Fatal("answered a second OTP challenge")
		}
	}
}

func TestOTPAppendRDP(t *testing.T) {
	state, _ := otpState(t)
	state.options.Invalidate = func() {}
	got := make(chan string, 1)
	state.dialDesktop = func(ctx context.Context, request desktopRequest) (desktop.Session, error) {
		password, err := request.Ask()
		if err != nil {
			return nil, err
		}
		got <- password
		return newPictureOnly(), nil
	}
	host := addStreamHost(state, Host{CatalogID: prodCatalogID, Label: "Win", Address: "win.example.com", User: "alice", Protocol: protocolRDP, OTPAppendToPassword: true})
	if err := state.secrets.vault.Prepare(); err != nil {
		t.Fatal(err)
	}
	if err := state.secrets.vault.Set(otpName(host), testOTPSeed); err != nil {
		t.Fatal(err)
	}
	openHost(state)
	waitUntil(t, state, "RDP password", func() bool { return state.modal == modalPassword })
	state.passwordFields[0].Insert("rdp")
	state.submitPassword()
	waitUntil(t, state, "RDP credentials", func() bool { return len(got) > 0 })
	if <-got != "rdp"+testOTPCode {
		t.Fatal("RDP did not receive the combined password")
	}
}

func TestOTPAppendDoesNotPrefillSeparateField(t *testing.T) {
	state, _ := otpState(t)
	if err := state.secrets.vault.Prepare(); err != nil {
		t.Fatal(err)
	}
	if err := state.secrets.vault.Set(prodOTPName, testOTPSeed); err != nil {
		t.Fatal(err)
	}
	session := &Session{host: Host{CatalogID: prodCatalogID, OTPAppendToPassword: true}, attempt: 1, questions: []sshconn.Question{{Text: "Password:", Secret: true}, {Text: "Verification code:", Secret: true}}}
	state.preparePassword(session)
	if state.passwordFields[1].String() != "" {
		t.Fatal("prefilled a separate code")
	}
}
