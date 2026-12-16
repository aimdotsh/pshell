// Copyright 2026 pshell contributors
// SPDX-License-Identifier: Apache-2.0

package workbench

import (
	"fmt"
	"testing"
	"time"

	"pshell/internal/vault"
)

func TestOTPIndexDoesNotWaitForVaultWrite(t *testing.T) {
	state, _ := otpState(t)
	saveProdTOTP(t, state)
	// ApplyWithCommit holds the vault mutex throughout the callback.
	done := make(chan struct{})
	go func() {
		defer close(done)
		_ = state.secrets.vault.ApplyWithCommit(nil, func() error {
			state.refreshOTPSeeds()
			state.refreshOTPSeeds()
			return nil
		})
	}()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("paint blocked on vault mutex")
	}
	waitOTPIndex(t, state)
	if !state.hostHasOTPSeedCached(state.hosts[0]) {
		t.Fatal("missing seed after write")
	}
}

func TestOTPIndexRejectsLateResults(t *testing.T) {
	state, _ := otpState(t)
	other, _ := otpState(t)
	saveProdTOTP(t, state)
	posted := make(chan func(), 1)
	state.SetPost(func(fn func()) { posted <- fn })
	for _, change := range []string{"revision", "profile"} {
		state.refreshOTPSeeds()
		select {
		case apply := <-posted:
			if change == "profile" {
				state.secrets.vault = other.secrets.vault
				state.refreshOTPSeeds()
			} else if err := state.secrets.vault.Set("other", "test"); err != nil {
				t.Fatal(err)
			}
			apply()
			if state.hostHasOTPSeedCached(state.hosts[0]) {
				t.Fatalf("accepted stale %s", change)
			}
		case <-time.After(3 * time.Second):
			t.Fatal("missing index callback")
		}
	}
}

func BenchmarkOTPIndex1000(b *testing.B) {
	_, options := newWorld(b)
	state := newTestState(b, options)
	changes := make([]vault.Change, 1000)
	hosts := make([]Host, len(changes))
	for i := range changes {
		hosts[i] = Host{ID: uint32(i + 1), CatalogID: fmt.Sprintf("fake-host-%04d", i), Protocol: protocolRDP}
		changes[i] = vault.Change{Name: otpName(hosts[i]), Value: testOTPSeed}
	}
	if err := state.secrets.vault.Apply(changes); err != nil {
		b.Fatal(err)
	}
	waitOTPIndex(b, state)
	b.Run("VaultNames", func(b *testing.B) {
		for b.Loop() {
			if names, err := state.secrets.vault.Names(); err != nil || len(names) != len(hosts) {
				b.Fatal(err)
			}
		}
	})
	b.Run("CachedFrame", func(b *testing.B) {
		for b.Loop() {
			state.refreshOTPSeeds()
			for _, host := range hosts {
				if !state.hostHasOTPSeedCached(host) {
					b.Fatal("missing seed")
				}
			}
		}
	})
}
