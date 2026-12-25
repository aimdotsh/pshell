// Created for pshell in 2026 under the Apache License, Version 2.0.

package rdp

import (
	"testing"

	"pshell/internal/desktop"
)

// 验证物理扫描码优先路由：
// 1. 非美式键盘（如德语/法语/日语或中文标点环境）按下主键盘区标点或 ISO 0x56 键时，原样发送物理扫描码且不注入合成 Shift；
// 2. macOS / Windows 按下句号键 '.' (0x34) 时即使宿主报告了非拉丁字符（如 '。' 或 'ю'），依然稳定发送物理扫描码 0x34；
// 3. 小键盘数字/小数点（如 0x53）不走物理扫描码直通，而是按其产生的字符 '.' 发送美式扫描码 0x34，避免受远端 NumLock 关闭影响。
func TestRouteKeyPrefersPhysicalScancodeForMainBlockAndCharacterForNumpad(t *testing.T) {
	// 1. 非拉丁宿主布局按下物理 '.' 键（扫描码 0x34，字符 'ю' 或 '。'）-> 发送物理扫描码 0x34
	phys, hasPhys, _, hasMapped := routeKey(desktop.KeyEvent{Rune: '。', Scan: 0x34, Down: true})
	if !hasPhys || hasMapped || phys.code != 0x34 {
		t.Fatalf("main-block period with fullwidth rune: hasPhys=%v phys=0x%X hasMapped=%v, want phys 0x34", hasPhys, phys.code, hasMapped)
	}

	// 2. 法语 AZERTY 未按 Shift 按下数字行 '2' 键（字符 'é'，或者 '&' 位于 0x02）-> 发送物理 0x02 而非合成 Shift+7
	phys, hasPhys, _, hasMapped = routeKey(desktop.KeyEvent{Rune: '&', Scan: 0x02, Down: true})
	if !hasPhys || hasMapped || phys.code != 0x02 {
		t.Fatalf("AZERTY '&' on key 0x02: hasPhys=%v phys=0x%X hasMapped=%v, want phys 0x02 without synthetic Shift", hasPhys, phys.code, hasMapped)
	}

	// 3. ISO 键盘附加键 0x56 -> 发送物理 0x56
	phys, hasPhys, _, _ = routeKey(desktop.KeyEvent{Rune: '<', Scan: 0x56, Down: true})
	if !hasPhys || phys.code != 0x56 {
		t.Fatalf("ISO 0x56 key: hasPhys=%v phys=0x%X, want 0x56", hasPhys, phys.code)
	}

	// 4. 小键盘小数点（Scan 0x53, Rune '.'）-> 回退按字符 '.' 映射为 0x34
	_, hasPhys, mapped, hasMapped := routeKey(desktop.KeyEvent{Rune: '.', Scan: 0x53, Down: true})
	if hasPhys || !hasMapped || mapped.code != 0x34 || mapped.shift {
		t.Fatalf("numpad decimal: hasPhys=%v hasMapped=%v mapped=%+v, want mapped 0x34 unshifted", hasPhys, hasMapped, mapped)
	}

	// 5. 无物理扫描码的合成按键仍走美式字符映射（如 '!' 携带 shift=true）
	_, hasPhys, mapped, hasMapped = routeKey(desktop.KeyEvent{Rune: '!', Down: true})
	if hasPhys || !hasMapped || mapped.code != 0x02 || !mapped.shift {
		t.Fatalf("synthetic '!': hasPhys=%v hasMapped=%v mapped=%+v, want mapped 0x02 shifted", hasPhys, hasMapped, mapped)
	}
}
