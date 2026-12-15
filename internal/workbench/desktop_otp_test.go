// Copyright 2026 pshell contributors
// SPDX-License-Identifier: Apache-2.0

package workbench

import (
	"sync"
	"testing"
	"time"

	"pshell/internal/desktop"
	"pshell/internal/otp"
	"pshell/internal/vault"
)

type fakeOTPDesktop struct {
	capturableDesktop
	mu    sync.Mutex
	texts []string
	keys  []desktop.KeyEvent
}

func (d *fakeOTPDesktop) SendText(text string) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.texts = append(d.texts, text)
	return nil
}

func (d *fakeOTPDesktop) SendKey(event desktop.KeyEvent) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.keys = append(d.keys, event)
	return nil
}

func TestDesktopFillOTPButton(t *testing.T) {
	state, _ := otpState(t)

	host := Host{
		ID:        99,
		CatalogID: "rdp-otp-host",
		Label:     "bjcg",
		Protocol:  protocolRDP,
		Address:   "10.0.0.10",
		Port:      3389,
		User:      "administrator",
	}
	secret, err := otp.Parse(testOTPSeed)
	if err != nil {
		t.Fatalf("otp.Parse: %v", err)
	}
	if err := state.secrets.vault.Apply([]vault.Change{{Name: otpName(host), Value: secret.String()}}); err != nil {
		t.Fatalf("vault.Apply: %v", err)
	}

	state.options.WallNow = func() time.Time { return time.Unix(59, 0) }
	remote := &fakeOTPDesktop{capturableDesktop: *newCapturableDesktop(1024, 768)}
	session := &Session{ID: 7, HostID: host.ID, host: host, desk: newDesktopView(remote, false)}
	defer session.desk.close()

	state.fillDesktopOTP(session)
	remote.mu.Lock()
	defer remote.mu.Unlock()
	if len(remote.texts) != 1 || remote.texts[0] != testOTPCode {
		t.Fatalf("fillDesktopOTP sent %v, want [%q]", remote.texts, testOTPCode)
	}
	if len(remote.keys) != 2 || remote.keys[0].Key != desktop.KeyEnter || !remote.keys[0].Down || remote.keys[1].Down {
		t.Fatalf("fillDesktopOTP keys = %+v, want Enter press+release", remote.keys)
	}
	if state.status != state.messages.Desktop.OTPFilled {
		t.Fatalf("status = %q, want %q", state.status, state.messages.Desktop.OTPFilled)
	}
}
