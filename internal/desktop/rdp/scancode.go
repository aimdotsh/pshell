// Modified for pshell in 2026 under the Apache License, Version 2.0.

package rdp

import "pshell/internal/desktop"

// Keys are sent as scancodes of the PC/AT set 1, which every RDP server maps
// through the keyboard layout it was told about (US English). An extended key
// (the grey ones: arrows, Home, the Windows key) is 0xE000 plus its code, the
// form rdpcore.Client.SendKeyboard takes.
const extended = 0xE000

// scancode is a key's code and whether Shift has to be down for the character
// asked for on a US keyboard.
type scancode struct {
	code  uint16
	shift bool
}

// namedKeys are the keys that are not characters.
var namedKeys = [...]uint16{
	desktop.KeyEnter:     0x1C,
	desktop.KeyTab:       0x0F,
	desktop.KeyBackspace: 0x0E,
	desktop.KeyEscape:    0x01,
	desktop.KeyDelete:    extended | 0x53,
	desktop.KeyInsert:    extended | 0x52,
	desktop.KeyHome:      extended | 0x47,
	desktop.KeyEnd:       extended | 0x4F,
	desktop.KeyPageUp:    extended | 0x49,
	desktop.KeyPageDown:  extended | 0x51,
	desktop.KeyLeft:      extended | 0x4B,
	desktop.KeyRight:     extended | 0x4D,
	desktop.KeyUp:        extended | 0x48,
	desktop.KeyDown:      extended | 0x50,
	desktop.KeyShift:     0x2A,
	desktop.KeyControl:   0x1D,
	desktop.KeyAlt:       0x38,
	desktop.KeyMeta:      extended | 0x5B,
	desktop.KeyCapsLock:  0x3A,
	desktop.KeyMenu:      extended | 0x5D,
}

// keyCode is the scancode of a named key, 0 if it has none.
func keyCode(key desktop.Key) uint16 {
	if key >= desktop.KeyF1 && key <= desktop.KeyF12 {
		index := uint16(key - desktop.KeyF1)
		if index < 10 {
			return 0x3B + index
		}
		return 0x57 + index - 10 // F11, F12
	}
	if int(key) < len(namedKeys) {
		return namedKeys[key]
	}
	return 0
}

// The rows of a US keyboard, unshifted and with Shift held, from the scancode
// each starts at.
var usRows = [...]struct {
	first          uint16
	plain, shifted string
}{
	{0x02, "1234567890-=", "!@#$%^&*()_+"},
	{0x10, "qwertyuiop[]", "QWERTYUIOP{}"},
	{0x1E, "asdfghjkl;'`", "ASDFGHJKL:\"~"},
	{0x2B, "\\", "|"},
	{0x2C, "zxcvbnm,./", "ZXCVBNM<>?"},
	{0x39, " ", " "},
}

var runeCodes = func() map[rune]scancode {
	table := make(map[rune]scancode, 100)
	for _, row := range usRows {
		for index, r := range row.plain {
			table[r] = scancode{code: row.first + uint16(index)}
		}
		for index, r := range row.shifted {
			if _, taken := table[r]; !taken {
				table[r] = scancode{code: row.first + uint16(index), shift: true}
			}
		}
	}
	return table
}()

// runeCode is the key that types r on a US keyboard.
func runeCode(r rune) (scancode, bool) {
	code, ok := runeCodes[r]
	return code, ok
}

// physicalKey 表示直接按物理键位发送原始扫描码，不注入合成 Shift，由远端系统自己的键盘布局解释。
type physicalKey struct {
	code uint16
}

// isLayoutKey 判断扫描码是否属于主键盘区字母/数字/标点键（含 0x56 ISO 附加键与空格），
// 排除小键盘按键（0x47..0x53、0x37、0xE035、0xE01C），使小键盘依然按其生成的字符发送而不受远端 NumLock 状态干扰。
func isLayoutKey(scan uint16) bool {
	if scan&extended != 0 {
		return false
	}
	switch {
	case scan >= 0x02 && scan <= 0x0D: // 1..0 - =
		return true
	case scan >= 0x10 && scan <= 0x1B: // Q..P [ ]
		return true
	case scan >= 0x1E && scan <= 0x29: // A..L ; ' `
		return true
	case scan >= 0x2B && scan <= 0x35: // \ Z..M , . /
		return true
	case scan == 0x39 || scan == 0x56: // Space 与 ISO 102nd 键 (< > |)
		return true
	}
	return false
}

// routeKey 决定按键事件在 RDP 中的发送路径：
// 1. 命名功能键走 keyCode；
// 2. 带有主键盘区物理扫描码的按键优先原样发送物理扫描码（修复非美式键盘布局标点错位与非拉丁宿主布局漏键）；
// 3. 其余字符按键回退为美式字符映射（含必要合成 Shift）或 Unicode 事件。
func routeKey(event desktop.KeyEvent) (phys physicalKey, hasPhys bool, mapped scancode, hasMapped bool) {
	if event.Key != 0 {
		if code := keyCode(event.Key); code != 0 {
			return physicalKey{code: code}, true, scancode{}, false
		}
		return physicalKey{}, false, scancode{}, false
	}
	if isLayoutKey(event.Scan) {
		return physicalKey{code: event.Scan}, true, scancode{}, false
	}
	// macOS can name a raw punctuation key by its full-width glyph
	// without providing a PC scan. Forward the key for nested mstsc and
	// let the remote layout/IME apply modifiers. Never rewrite SendText.
	if event.Scan == 0 {
		switch event.Rune {
		case '。', '．':
			return physicalKey{code: 0x34}, true, scancode{}, false
		case '／':
			return physicalKey{code: 0x35}, true, scancode{}, false
		}
	}
	if event.Rune != 0 {
		if code, ok := runeCode(event.Rune); ok {
			return physicalKey{}, false, code, true
		}
	}
	return physicalKey{}, false, scancode{}, false
}
