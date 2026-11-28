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
