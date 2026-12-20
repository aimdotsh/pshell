// Copyright 2026 pshell contributors
// SPDX-License-Identifier: Apache-2.0

package tools

import "testing"

func TestDecodeDesktopToolsAndKeyChords(t *testing.T) {
	shotArgs, err := DecodeDesktopScreenshot([]byte(`{"wait_ms":250,"max_edge":1600}`))
	if err != nil {
		t.Fatalf("DecodeDesktopScreenshot failed: %v", err)
	}
	if shotArgs.WaitMS != 250 || shotArgs.MaxEdge != 1600 {
		t.Fatalf("unexpected screenshot args: %+v", shotArgs)
	}

	mouseArgs, err := DecodeDesktopMouse([]byte(`{"action":"double_click","x":512,"y":384}`))
	if err != nil {
		t.Fatalf("DecodeDesktopMouse failed: %v", err)
	}
	if !mouseArgs.HasTarget || !mouseArgs.Screenshot || mouseArgs.SettleMS != DefaultDesktopSettleMS {
		t.Fatalf("unexpected mouse defaults: %+v", mouseArgs)
	}

	if _, err := DecodeDesktopMouse([]byte(`{"action":"click","x":10}`)); err == nil {
		t.Fatal("expected error when y is missing")
	}
	if _, err := DecodeDesktopMouse([]byte(`{"action":"scroll","scroll_x":0,"scroll_y":0}`)); err == nil {
		t.Fatal("expected error for zero scroll")
	}

	kbType, err := DecodeDesktopKeyboard([]byte(`{"action":"type","text":"你好 Windows\n"}`))
	if err != nil || kbType.Text != "你好 Windows\n" || !kbType.Screenshot {
		t.Fatalf("DecodeDesktopKeyboard type failed: %+v, err=%v", kbType, err)
	}

	kbChord, err := DecodeDesktopKeyboard([]byte(`{"action":"key","key":"Ctrl+Shift+Esc","screenshot":false}`))
	if err != nil || kbChord.Screenshot {
		t.Fatalf("DecodeDesktopKeyboard key failed: %+v, err=%v", kbChord, err)
	}

	chord, err := ParseDesktopKeyChord("Win+R")
	if err != nil || len(chord.Modifiers) != 1 || chord.Modifiers[0] != "win" || chord.Rune != 'r' {
		t.Fatalf("unexpected parsed Win+R chord: %+v, err=%v", chord, err)
	}
	if _, err := ParseDesktopKeyChord("InvalidModifier+A"); err == nil {
		t.Fatal("expected error for invalid modifier")
	}

	// 验证桌面工具已注册到 All() 与 InApp()，但不出现在无界面的 Headless() 目录中。
	if _, ok := Lookup(NameDesktopScreenshot); !ok {
		t.Fatal("desktop_screenshot missing from Lookup")
	}
	for _, spec := range Headless(HeadlessOptions{Commands: true, WriteFiles: true}) {
		if isDesktopTool(spec.Name) {
			t.Fatalf("headless catalog must not include GUI desktop tool %q", spec.Name)
		}
	}
}

func TestResolveNestedDesktopChordAndNestedArgs(t *testing.T) {
	kbNested, err := DecodeDesktopKeyboard([]byte(`{"action":"key","key":"Alt+Tab","nested":true}`))
	if err != nil || kbNested.Nested == nil || !*kbNested.Nested {
		t.Fatalf("DecodeDesktopKeyboard nested=true failed: %+v, err=%v", kbNested, err)
	}
	inspectLong, err := DecodeDesktopInspect([]byte(`{"wait_ms":3500}`))
	if err != nil || inspectLong.WaitMS != 3500 {
		t.Fatalf("DecodeDesktopInspect 3500ms failed: %+v, err=%v", inspectLong, err)
	}
	if _, err := DecodeDesktopInspect([]byte(`{"wait_ms":5001}`)); err == nil {
		t.Fatal("expected error for wait_ms > 5000")
	}

	mappings := []struct {
		in       string
		wantMods []string
		wantKey  string
		wantNote string
	}{
		{in: "Win", wantMods: []string{"alt"}, wantKey: "home", wantNote: "Alt+Home"},
		{in: "Ctrl+Esc", wantMods: []string{"alt"}, wantKey: "home", wantNote: "Alt+Home"},
		{in: "Alt+Tab", wantMods: []string{"alt"}, wantKey: "pageup", wantNote: "Alt+PageUp"},
		{in: "Alt+Shift+Tab", wantMods: []string{"alt"}, wantKey: "pagedown", wantNote: "Alt+PageDown"},
		{in: "Alt+Esc", wantMods: []string{"alt"}, wantKey: "insert", wantNote: "Alt+Insert"},
		{in: "Alt+Space", wantMods: []string{"alt"}, wantKey: "delete", wantNote: "Alt+Delete"},
		{in: "Ctrl+Alt+Delete", wantMods: []string{"ctrl", "alt"}, wantKey: "end", wantNote: "Ctrl+Alt+End"},
		{in: "Alt+F4", wantMods: []string{"alt"}, wantKey: "f4", wantNote: ""},
		{in: "Ctrl+C", wantMods: []string{"ctrl"}, wantKey: "", wantNote: ""},
	}
	for _, tc := range mappings {
		parsed, err := ParseDesktopKeyChord(tc.in)
		if err != nil {
			t.Fatalf("ParseDesktopKeyChord(%q): %v", tc.in, err)
		}
		got, note, err := ResolveNestedDesktopChord(parsed)
		if err != nil {
			t.Fatalf("ResolveNestedDesktopChord(%q) unexpected error: %v", tc.in, err)
		}
		if note != tc.wantNote || got.Key != tc.wantKey || len(got.Modifiers) != len(tc.wantMods) {
			t.Fatalf("ResolveNestedDesktopChord(%q) = (%+v, %q), want mods=%v key=%q note=%q", tc.in, got, note, tc.wantMods, tc.wantKey, tc.wantNote)
		}
	}

	for _, blocked := range []string{"Win+R", "Win+E", "Win+X", "Win+D", "Win+L"} {
		parsed, err := ParseDesktopKeyChord(blocked)
		if err != nil {
			t.Fatalf("ParseDesktopKeyChord(%q): %v", blocked, err)
		}
		if _, _, err := ResolveNestedDesktopChord(parsed); err == nil {
			t.Fatalf("expected outer-intercepted shortcut %q to be blocked in nested mstsc mode", blocked)
		}
	}
}
