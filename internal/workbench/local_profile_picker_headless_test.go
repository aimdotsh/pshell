//go:build windows || darwin || linux

// Copyright 2026 pshell contributors
// SPDX-License-Identifier: Apache-2.0

package workbench

import (
	"errors"
	"testing"

	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/headless"
)

func TestLocalProfilePickerShowsExistingAndNewProfileControls(t *testing.T) {
	base := t.TempDir()
	other, err := createLocalProfile(base, "Work", "isolated test password")
	if err != nil {
		t.Fatal(err)
	}
	profiles, err := localProfiles(base)
	if err != nil {
		t.Fatal(err)
	}
	picker := newLocalProfilePicker(base, []string{"zh-CN"}, appearanceDark, profiles, nil)
	// Stop at native window activation. A separate test verifies password
	// verification and deferred workbench loading in the selected directory.
	var selected LocalProfile
	picker.open = func(profile LocalProfile) error {
		selected = profile
		return errors.New("fixture ends before opening a workbench")
	}
	view, err := headless.Open(picker.config(), nil, headless.Options{Scale: 1})
	if err != nil {
		t.Fatal(err)
	}
	defer view.Close()

	click := func(label string) {
		t.Helper()
		for _, hit := range view.Snapshot().Hits {
			if hit.Role != gfx.RoleButton || hit.Label != label {
				continue
			}
			if err := view.Click(hit.Bounds.X+hit.Bounds.Width/2, hit.Bounds.Y+hit.Bounds.Height/2); err != nil {
				t.Fatal(err)
			}
			return
		}
		t.Fatalf("missing profile button %q", label)
	}
	click(picker.messages.Profiles.Default)
	if selected.Dir != base {
		t.Fatal("default button did not select the existing profile")
	}
	click(other.Name)
	if selected != other {
		t.Fatal("named profile button selected the wrong directory")
	}
	click(picker.messages.Profiles.Create)
	if !picker.creating {
		t.Fatal("create button did not open the password form")
	}
	if !picker.passwordField.Secure || !picker.confirmField.Secure {
		t.Fatal("profile creation exposed password fields")
	}
	click(picker.messages.Profiles.Create)
	if picker.problem != picker.messages.Profiles.NameInvalid {
		t.Fatalf("empty name validation = %q", picker.problem)
	}
	click(picker.messages.AppLock.Cancel)
	if picker.creating {
		t.Fatal("cancel did not return to the profile list")
	}
}
