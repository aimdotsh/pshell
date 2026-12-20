// Copyright 2026 pshell contributors
// SPDX-License-Identifier: Apache-2.0

package tools

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"unicode/utf8"
)

// 远程桌面视觉操控（Computer Use）工具名称常量。
const (
	NameDesktopScreenshot = "desktop_screenshot"
	NameDesktopMouse      = "desktop_mouse"
	NameDesktopKeyboard   = "desktop_keyboard"
)

// 远程桌面鼠标与键盘动作枚举。
const (
	MouseClick       = "click"
	MouseDoubleClick = "double_click"
	MouseRightClick  = "right_click"
	MouseMiddleClick = "middle_click"
	MouseMove        = "move"
	MouseDown        = "mouse_down"
	MouseUp          = "mouse_up"
	MouseDrag        = "drag"
	MouseScroll      = "scroll"

	MouseButtonLeft   = "left"
	MouseButtonRight  = "right"
	MouseButtonMiddle = "middle"

	KeyboardType  = "type"
	KeyboardKey   = "key"
	KeyboardPaste = "paste"
)

// 远程桌面工具参数边界与默认值。
const (
	MaxDesktopWaitMS       = 10000
	MaxDesktopSettleMS     = 5000
	DefaultDesktopSettleMS = 350
	DefaultScreenshotEdge  = 1280
	MinScreenshotEdge      = 640
	MaxScreenshotEdge      = 2560
	MaxDesktopCoordinate   = 16384
	MaxDesktopScroll       = 20
	MaxDesktopTextBytes    = 16384
	MaxDesktopKeyLen       = 128
	MaxDesktopKeyRepeat    = 20
)

// DesktopScreenshotArgs 定义远程桌面截屏工具的参数。
type DesktopScreenshotArgs struct {
	Session      string `json:"session,omitempty"`
	WaitMS       int    `json:"wait_ms,omitempty"`
	MaxEdge      int    `json:"max_edge,omitempty"`
	WithClickRef bool   `json:"-"`
}

// DesktopMouseArgs 定义远程桌面鼠标控制工具的参数。
type DesktopMouseArgs struct {
	Session        string `json:"session,omitempty"`
	Action         string `json:"action"`
	X              int    `json:"x,omitempty"`
	Y              int    `json:"y,omitempty"`
	HasTarget      bool   `json:"-"`
	FromX          int    `json:"from_x,omitempty"`
	FromY          int    `json:"from_y,omitempty"`
	HasFrom        bool   `json:"-"`
	ImageWidth     int    `json:"image_width,omitempty"`
	ImageHeight    int    `json:"image_height,omitempty"`
	CropRef        string `json:"-"`
	NativePixels   bool   `json:"-"`
	Button         string `json:"button,omitempty"`
	ScrollX        int    `json:"scroll_x,omitempty"`
	ScrollY        int    `json:"scroll_y,omitempty"`
	Screenshot     bool   `json:"screenshot"`
	SettleMS       int    `json:"settle_ms,omitempty"`
	AdaptiveSettle bool   `json:"-"`
}

// DesktopKeyboardArgs 定义远程桌面键盘与文本输入工具的参数。
type DesktopKeyboardArgs struct {
	Session        string `json:"session,omitempty"`
	Action         string `json:"action"`
	Text           string `json:"text,omitempty"`
	Key            string `json:"key,omitempty"`
	Repeat         int    `json:"repeat,omitempty"`
	Nested         *bool  `json:"nested,omitempty"`
	Screenshot     bool   `json:"screenshot"`
	SettleMS       int    `json:"settle_ms,omitempty"`
	AdaptiveSettle bool   `json:"-"`
}

// DesktopKeyChord 表示解析后的单个按键或修饰键组合。
type DesktopKeyChord struct {
	Modifiers []string // 规范化修饰键名："ctrl", "alt", "shift", "win"
	Key       string   // 规范化功能键名（如 "enter", "f4", "tab"），与 Rune 二选一
	Rune      rune     // 单字符按键（小写），与 Key 二选一
}

var desktopSpecs = []Spec{
	{
		Name:        NameDesktopScreenshot,
		Description: "Capture the current screen of a graphical remote desktop session (RDP or VNC) as an image, with image_width, image_height, desktop_width and desktop_height. Call this first before clicking or typing on a remote desktop so you can see the live GUI and use exact pixel coordinates in [0, image_width-1] x [0, image_height-1].",
		Schema: json.RawMessage(`{"type":"object","properties":{` +
			`"session":{"type":"string","maxLength":256,"description":"Session id from list_sessions. Defaults to the active session."},` +
			`"wait_ms":{"type":"integer","minimum":0,"maximum":10000,"default":0,"description":"Optional milliseconds to wait before capturing (e.g. for an animation or page load)."},` +
			`"max_edge":{"type":"integer","minimum":640,"maximum":2560,"default":1280,"description":"Maximum pixel length of the longer screenshot edge."}` +
			`},"additionalProperties":false}`),
		Kind: Read,
	},
	{
		Name:        NameDesktopMouse,
		Description: "Move, click, double-click, right-click, drag or scroll the mouse on a graphical remote desktop (RDP or VNC). Pass x and y in the pixel coordinates of the latest desktop_screenshot (0..image_width-1, 0..image_height-1); they scale automatically to native desktop size. When screenshot is true (default), a fresh screenshot is returned.",
		Schema: json.RawMessage(`{"type":"object","properties":{` +
			`"session":{"type":"string","maxLength":256,"description":"Session id from list_sessions. Defaults to the active session."},` +
			`"action":{"type":"string","enum":["click","double_click","right_click","middle_click","move","mouse_down","mouse_up","drag","scroll"],"description":"Pointer action to perform."},` +
			`"x":{"type":"integer","minimum":0,"maximum":16384,"description":"Target X coordinate in screenshot pixel coordinates."},` +
			`"y":{"type":"integer","minimum":0,"maximum":16384,"description":"Target Y coordinate in screenshot pixel coordinates."},` +
			`"from_x":{"type":"integer","minimum":0,"maximum":16384,"description":"Optional drag start X coordinate (for action=\"drag\")."},` +
			`"from_y":{"type":"integer","minimum":0,"maximum":16384,"description":"Optional drag start Y coordinate (for action=\"drag\")."},` +
			`"image_width":{"type":"integer","minimum":1,"maximum":16384,"description":"Optional width of the screenshot x/y were measured on."},` +
			`"image_height":{"type":"integer","minimum":1,"maximum":16384,"description":"Optional height of the screenshot x/y were measured on."},` +
			`"button":{"type":"string","enum":["left","right","middle"],"default":"left","description":"Mouse button for mouse_down, mouse_up or drag."},` +
			`"scroll_x":{"type":"integer","minimum":-20,"maximum":20,"default":0,"description":"Horizontal wheel notches for action=\"scroll\" (positive scrolls right)."},` +
			`"scroll_y":{"type":"integer","minimum":-20,"maximum":20,"default":0,"description":"Vertical wheel notches for action=\"scroll\" (positive scrolls down, negative scrolls up)."},` +
			`"screenshot":{"type":"boolean","default":true,"description":"Capture and return an updated screenshot after the action."},` +
			`"settle_ms":{"type":"integer","minimum":0,"maximum":5000,"default":350,"description":"Milliseconds to wait before taking the post-action screenshot."}` +
			`},"required":["action"],"additionalProperties":false}`),
		Kind: Exec,
	},
	{
		Name:        NameDesktopKeyboard,
		Description: "Type text, paste text, or press a key or shortcut chord (e.g. \"Enter\", \"Tab\", \"Escape\", \"Win\", \"Ctrl+C\", \"Ctrl+V\", \"Alt+Tab\", \"Win+R\", \"Alt+F4\") on a graphical remote desktop (RDP or VNC). Focus the target field with desktop_mouse first when typing. Returns a fresh screenshot when screenshot is true (default).",
		Schema: json.RawMessage(`{"type":"object","properties":{` +
			`"session":{"type":"string","maxLength":256,"description":"Session id from list_sessions. Defaults to the active session."},` +
			`"action":{"type":"string","enum":["type","key","paste"],"description":"\"type\" sends Unicode characters; \"paste\" sets the remote clipboard and presses Ctrl+V; \"key\" presses a key or modifier chord."},` +
			`"text":{"type":"string","minLength":1,"maxLength":16384,"description":"Text to type or paste (required for \"type\" and \"paste\")."},` +
			`"key":{"type":"string","minLength":1,"maxLength":128,"description":"Key or plus-joined chord for action=\"key\", e.g. \"Enter\", \"Escape\", \"Tab\", \"Up\", \"F5\", \"Ctrl+A\", \"Ctrl+Shift+Esc\", \"Win+E\"."},` +
			`"repeat":{"type":"integer","minimum":1,"maximum":20,"default":1,"description":"How many times to press the key when action=\"key\"."},` +
			`"nested":{"type":"boolean","description":"Set true when targeting an inner nested mstsc/RDP window inside a jump host so outer-captured shortcuts (Alt+Tab, Win, Ctrl+Alt+Del) map to inner mstsc equivalents and paste uses IME-safe Unicode typing; set false to target the outer desktop."},` +
			`"screenshot":{"type":"boolean","default":true,"description":"Capture and return an updated screenshot after the action."},` +
			`"settle_ms":{"type":"integer","minimum":0,"maximum":5000,"default":350,"description":"Milliseconds to wait before taking the post-action screenshot."}` +
			`},"required":["action"],"additionalProperties":false}`),
		Kind: Exec,
	},
}

func isDesktopTool(name string) bool {
	return name == NameDesktopScreenshot || name == NameDesktopMouse || name == NameDesktopKeyboard
}

// DecodeDesktopScreenshot 校验并解码 desktop_screenshot 参数。
func DecodeDesktopScreenshot(raw []byte) (DesktopScreenshotArgs, error) {
	return decodeDesktopScreenshot(raw, DefaultScreenshotEdge)
}

func DecodeDesktopOCRScreenshot(raw []byte) (DesktopScreenshotArgs, error) {
	args, err := decodeDesktopScreenshot(raw, MaxScreenshotEdge)
	args.WithClickRef = true
	return args, err
}

func decodeDesktopScreenshot(raw []byte, defaultEdge int) (DesktopScreenshotArgs, error) {
	var w struct {
		Session *string `json:"session"`
		WaitMS  *int    `json:"wait_ms"`
		MaxEdge *int    `json:"max_edge"`
	}
	if err := decode(raw, &w); err != nil {
		return DesktopScreenshotArgs{}, err
	}
	args := DesktopScreenshotArgs{MaxEdge: defaultEdge}
	var err error
	if args.Session, err = session(w.Session); err != nil {
		return args, err
	}
	if w.WaitMS != nil {
		if *w.WaitMS < 0 || *w.WaitMS > MaxDesktopWaitMS {
			return args, fmt.Errorf("wait_ms must be between 0 and %d", MaxDesktopWaitMS)
		}
		args.WaitMS = *w.WaitMS
	}
	if w.MaxEdge != nil {
		if *w.MaxEdge < MinScreenshotEdge || *w.MaxEdge > MaxScreenshotEdge {
			return args, fmt.Errorf("max_edge must be between %d and %d", MinScreenshotEdge, MaxScreenshotEdge)
		}
		args.MaxEdge = *w.MaxEdge
	}
	return args, nil
}

// DecodeDesktopMouse 校验并解码 desktop_mouse 参数。
func DecodeDesktopMouse(raw []byte) (DesktopMouseArgs, error) {
	return decodeDesktopMouse(raw, false)
}

func DecodeDesktopOCRMouse(raw []byte) (DesktopMouseArgs, error) {
	return decodeDesktopMouse(raw, true)
}

func decodeDesktopMouse(raw []byte, allowCrop bool) (DesktopMouseArgs, error) {
	var w struct {
		Session     *string `json:"session"`
		Action      *string `json:"action"`
		X           *int    `json:"x"`
		Y           *int    `json:"y"`
		FromX       *int    `json:"from_x"`
		FromY       *int    `json:"from_y"`
		ImageWidth  *int    `json:"image_width"`
		ImageHeight *int    `json:"image_height"`
		CropRef     *string `json:"crop_ref"`
		Button      *string `json:"button"`
		ScrollX     *int    `json:"scroll_x"`
		ScrollY     *int    `json:"scroll_y"`
		Screenshot  *bool   `json:"screenshot"`
		SettleMS    *int    `json:"settle_ms"`
	}
	if err := decode(raw, &w); err != nil {
		return DesktopMouseArgs{}, err
	}
	args := DesktopMouseArgs{
		Button:         MouseButtonLeft,
		Screenshot:     true,
		SettleMS:       DefaultDesktopSettleMS,
		AdaptiveSettle: w.SettleMS == nil,
	}
	var err error
	if args.Session, err = session(w.Session); err != nil {
		return args, err
	}
	if w.CropRef != nil {
		if !allowCrop {
			return args, errors.New("crop_ref is available only in local OCR mode")
		}
		if !validDesktopRef(*w.CropRef) {
			return args, errors.New("crop_ref must be the exact identifier from the approved desktop image")
		}
		args.CropRef = *w.CropRef
	}
	if w.Action == nil || strings.TrimSpace(*w.Action) == "" {
		return args, errors.New("action is required")
	}
	args.Action = strings.TrimSpace(*w.Action)
	switch args.Action {
	case MouseClick, MouseDoubleClick, MouseRightClick, MouseMiddleClick, MouseMove, MouseDown, MouseUp, MouseDrag, MouseScroll:
	default:
		return args, fmt.Errorf("unsupported mouse action %q", args.Action)
	}
	if (w.X == nil) != (w.Y == nil) {
		return args, errors.New("x and y must be provided together")
	}
	if w.X != nil {
		if *w.X < 0 || *w.X > MaxDesktopCoordinate || *w.Y < 0 || *w.Y > MaxDesktopCoordinate {
			return args, fmt.Errorf("x and y must be between 0 and %d", MaxDesktopCoordinate)
		}
		args.X, args.Y, args.HasTarget = *w.X, *w.Y, true
	} else if args.Action != MouseScroll {
		return args, fmt.Errorf("x and y are required for action %q", args.Action)
	}
	if (w.FromX == nil) != (w.FromY == nil) {
		return args, errors.New("from_x and from_y must be provided together")
	}
	if w.FromX != nil {
		if args.Action != MouseDrag {
			return args, errors.New("from_x and from_y are only supported for action \"drag\"")
		}
		if *w.FromX < 0 || *w.FromX > MaxDesktopCoordinate || *w.FromY < 0 || *w.FromY > MaxDesktopCoordinate {
			return args, fmt.Errorf("from_x and from_y must be between 0 and %d", MaxDesktopCoordinate)
		}
		args.FromX, args.FromY, args.HasFrom = *w.FromX, *w.FromY, true
	}
	if (w.ImageWidth == nil) != (w.ImageHeight == nil) {
		return args, errors.New("image_width and image_height must be provided together")
	}
	if w.ImageWidth != nil {
		if *w.ImageWidth < 1 || *w.ImageWidth > MaxDesktopCoordinate || *w.ImageHeight < 1 || *w.ImageHeight > MaxDesktopCoordinate {
			return args, fmt.Errorf("image_width and image_height must be between 1 and %d", MaxDesktopCoordinate)
		}
		args.ImageWidth, args.ImageHeight = *w.ImageWidth, *w.ImageHeight
	}
	if w.Button != nil {
		switch *w.Button {
		case MouseButtonLeft, MouseButtonRight, MouseButtonMiddle:
			args.Button = *w.Button
		default:
			return args, fmt.Errorf("button must be %q, %q or %q", MouseButtonLeft, MouseButtonRight, MouseButtonMiddle)
		}
	}
	if w.ScrollX != nil {
		args.ScrollX = *w.ScrollX
	}
	if w.ScrollY != nil {
		args.ScrollY = *w.ScrollY
	}
	if args.Action == MouseScroll {
		if args.ScrollX == 0 && args.ScrollY == 0 {
			return args, errors.New("scroll requires non-zero scroll_x or scroll_y")
		}
		if args.ScrollX < -MaxDesktopScroll || args.ScrollX > MaxDesktopScroll || args.ScrollY < -MaxDesktopScroll || args.ScrollY > MaxDesktopScroll {
			return args, fmt.Errorf("scroll_x and scroll_y must be between -%d and %d", MaxDesktopScroll, MaxDesktopScroll)
		}
	} else if args.ScrollX != 0 || args.ScrollY != 0 {
		return args, errors.New("scroll_x and scroll_y are only supported for action \"scroll\"")
	}
	if w.Screenshot != nil {
		args.Screenshot = *w.Screenshot
	}
	if w.SettleMS != nil {
		if *w.SettleMS < 0 || *w.SettleMS > MaxDesktopSettleMS {
			return args, fmt.Errorf("settle_ms must be between 0 and %d", MaxDesktopSettleMS)
		}
		args.SettleMS = *w.SettleMS
	}
	return args, nil
}

// DecodeDesktopKeyboard 校验并解码 desktop_keyboard 参数。
func DecodeDesktopKeyboard(raw []byte) (DesktopKeyboardArgs, error) {
	var w struct {
		Session    *string `json:"session"`
		Action     *string `json:"action"`
		Text       *string `json:"text"`
		Key        *string `json:"key"`
		Repeat     *int    `json:"repeat"`
		Nested     *bool   `json:"nested"`
		Screenshot *bool   `json:"screenshot"`
		SettleMS   *int    `json:"settle_ms"`
	}
	if err := decode(raw, &w); err != nil {
		return DesktopKeyboardArgs{}, err
	}
	args := DesktopKeyboardArgs{
		Repeat:         1,
		Screenshot:     true,
		SettleMS:       DefaultDesktopSettleMS,
		AdaptiveSettle: w.SettleMS == nil,
	}
	var err error
	if args.Session, err = session(w.Session); err != nil {
		return args, err
	}
	if w.Action == nil || strings.TrimSpace(*w.Action) == "" {
		return args, errors.New("action is required")
	}
	args.Action = strings.TrimSpace(*w.Action)
	switch args.Action {
	case KeyboardType, KeyboardPaste:
		if w.Key != nil {
			return args, fmt.Errorf("key is not allowed when action is %q", args.Action)
		}
		if w.Repeat != nil && *w.Repeat != 1 {
			return args, fmt.Errorf("repeat is only supported when action is %q", KeyboardKey)
		}
		if w.Text == nil || *w.Text == "" {
			return args, fmt.Errorf("text is required when action is %q", args.Action)
		}
		if len(*w.Text) > MaxDesktopTextBytes {
			return args, fmt.Errorf("text is longer than %d bytes", MaxDesktopTextBytes)
		}
		if err := text("text", *w.Text, true); err != nil {
			return args, err
		}
		args.Text = *w.Text
	case KeyboardKey:
		if w.Text != nil {
			return args, errors.New("text is not allowed when action is \"key\"")
		}
		if w.Key == nil || strings.TrimSpace(*w.Key) == "" {
			return args, errors.New("key is required when action is \"key\"")
		}
		if len(*w.Key) > MaxDesktopKeyLen {
			return args, fmt.Errorf("key is longer than %d bytes", MaxDesktopKeyLen)
		}
		if _, err := ParseDesktopKeyChord(*w.Key); err != nil {
			return args, err
		}
		args.Key = strings.TrimSpace(*w.Key)
		if w.Repeat != nil {
			if *w.Repeat < 1 || *w.Repeat > MaxDesktopKeyRepeat {
				return args, fmt.Errorf("repeat must be between 1 and %d", MaxDesktopKeyRepeat)
			}
			args.Repeat = *w.Repeat
		}
	default:
		return args, fmt.Errorf("unsupported keyboard action %q", args.Action)
	}
	if w.Nested != nil {
		nested := *w.Nested
		args.Nested = &nested
	}
	if w.Screenshot != nil {
		args.Screenshot = *w.Screenshot
	}
	if w.SettleMS != nil {
		if *w.SettleMS < 0 || *w.SettleMS > MaxDesktopSettleMS {
			return args, fmt.Errorf("settle_ms must be between 0 and %d", MaxDesktopSettleMS)
		}
		args.SettleMS = *w.SettleMS
	}
	return args, nil
}

// ParseDesktopKeyChord 解析形如 "Enter"、"Ctrl+C"、"Ctrl+Shift+Esc"、"Win+R" 的按键描述。
func ParseDesktopKeyChord(raw string) (DesktopKeyChord, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return DesktopKeyChord{}, errors.New("key cannot be empty")
	}
	// 处理单独按下 "+" 字符的情况。
	if trimmed == "+" {
		return DesktopKeyChord{Rune: '+'}, nil
	}
	parts := strings.Split(trimmed, "+")
	var chord DesktopKeyChord
	seenMod := map[string]bool{}
	for index, part := range parts {
		token := strings.TrimSpace(part)
		if token == "" {
			return DesktopKeyChord{}, fmt.Errorf("invalid key chord %q", raw)
		}
		last := index == len(parts)-1
		if !last {
			mod, ok := normalizeDesktopModifier(token)
			if !ok {
				return DesktopKeyChord{}, fmt.Errorf("unknown modifier %q in key chord %q", token, raw)
			}
			if !seenMod[mod] {
				seenMod[mod] = true
				chord.Modifiers = append(chord.Modifiers, mod)
			}
			continue
		}
		if keyName, ok := normalizeDesktopNamedKey(token); ok {
			chord.Key = keyName
			return chord, nil
		}
		if mod, ok := normalizeDesktopModifier(token); ok && len(chord.Modifiers) == 0 {
			// 允许单独点击 "Win" / "Super" 打开开始菜单。
			chord.Key = mod
			return chord, nil
		}
		if utf8.RuneCountInString(token) == 1 {
			r, _ := utf8.DecodeRuneInString(token)
			if r >= 0x20 && r != 0x7f {
				if r >= 'A' && r <= 'Z' && len(chord.Modifiers) > 0 {
					r = r + ('a' - 'A')
				}
				chord.Rune = r
				return chord, nil
			}
		}
		return DesktopKeyChord{}, fmt.Errorf("unknown key %q in key chord %q", token, raw)
	}
	return DesktopKeyChord{}, fmt.Errorf("invalid key chord %q", raw)
}

func normalizeDesktopModifier(s string) (string, bool) {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "ctrl", "control", "ctl":
		return "ctrl", true
	case "alt", "option", "opt", "menu_mod":
		return "alt", true
	case "shift":
		return "shift", true
	case "win", "windows", "super", "meta", "cmd", "command":
		return "win", true
	}
	return "", false
}

func normalizeDesktopNamedKey(s string) (string, bool) {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "enter", "return", "kp_enter":
		return "enter", true
	case "tab":
		return "tab", true
	case "backspace", "bksp", "bs":
		return "backspace", true
	case "esc", "escape":
		return "escape", true
	case "del", "delete":
		return "delete", true
	case "ins", "insert":
		return "insert", true
	case "home":
		return "home", true
	case "end":
		return "end", true
	case "pageup", "page_up", "pgup", "prior":
		return "pageup", true
	case "pagedown", "page_down", "pgdn", "next":
		return "pagedown", true
	case "left", "arrowleft", "arrow_left":
		return "left", true
	case "right", "arrowright", "arrow_right":
		return "right", true
	case "up", "arrowup", "arrow_up":
		return "up", true
	case "down", "arrowdown", "arrow_down":
		return "down", true
	case "space", "spacebar":
		return "space", true
	case "capslock", "caps_lock":
		return "capslock", true
	case "apps", "contextmenu", "context_menu", "menu":
		return "menu", true
	case "f1", "f2", "f3", "f4", "f5", "f6", "f7", "f8", "f9", "f10", "f11", "f12":
		return strings.ToLower(strings.TrimSpace(s)), true
	}
	return "", false
}

// ResolveNestedDesktopChord 将在窗口化/双跳嵌套 mstsc 中会被外层堡垒机 Windows 截获的系统级快捷键转换为 Microsoft mstsc 官方内层透传快捷键，并拦截无法安全透传的 Win+<Key> 组合以防止误操作外层桌面。
func ResolveNestedDesktopChord(chord DesktopKeyChord) (DesktopKeyChord, string, error) {
	hasMod := func(target string) bool {
		for _, m := range chord.Modifiers {
			if m == target {
				return true
			}
		}
		return false
	}
	modCount := len(chord.Modifiers)

	// 单独按下 Win 键 -> 映射为 Alt+Home（打开内层 mstsc 开始菜单）。
	if modCount == 0 && chord.Key == "win" {
		return DesktopKeyChord{Modifiers: []string{"alt"}, Key: "home"}, "Alt+Home", nil
	}
	// Ctrl+Esc -> 同样映射为 Alt+Home（打开内层开始菜单）。
	if modCount == 1 && hasMod("ctrl") && chord.Key == "escape" {
		return DesktopKeyChord{Modifiers: []string{"alt"}, Key: "home"}, "Alt+Home", nil
	}
	// 任何带 Win 修饰键的组合（如 Win+R、Win+E、Win+X、Win+D）在嵌套 mstsc 中都会被第一层堡垒机直接拦截，必须阻断以防误在堡垒机执行命令。
	if hasMod("win") {
		return DesktopKeyChord{}, "", errors.New("Win+<key> shortcuts are intercepted by the outer jump-host Windows in a nested mstsc session; use key=\"Alt+Home\" to open the inner Start menu, click the inner taskbar/UI directly, or set nested=false to target the outer desktop")
	}
	// Alt+Tab -> Alt+PageUp（在内层 mstsc 正向切换窗口）。
	if modCount == 1 && hasMod("alt") && chord.Key == "tab" {
		return DesktopKeyChord{Modifiers: []string{"alt"}, Key: "pageup"}, "Alt+PageUp", nil
	}
	// Alt+Shift+Tab -> Alt+PageDown（在内层 mstsc 反向切换窗口）。
	if modCount == 2 && hasMod("alt") && hasMod("shift") && chord.Key == "tab" {
		return DesktopKeyChord{Modifiers: []string{"alt"}, Key: "pagedown"}, "Alt+PageDown", nil
	}
	// Alt+Esc -> Alt+Insert（在内层 mstsc 按打开顺序循环切换窗口）。
	if modCount == 1 && hasMod("alt") && chord.Key == "escape" {
		return DesktopKeyChord{Modifiers: []string{"alt"}, Key: "insert"}, "Alt+Insert", nil
	}
	// Alt+Space -> Alt+Delete（打开内层 mstsc 当前窗口菜单）。
	if modCount == 1 && hasMod("alt") && (chord.Key == "space" || chord.Rune == ' ') {
		return DesktopKeyChord{Modifiers: []string{"alt"}, Key: "delete"}, "Alt+Delete", nil
	}
	// Ctrl+Alt+Del -> Ctrl+Alt+End（向内层 mstsc 发送安全选项组合键）。
	if modCount == 2 && hasMod("ctrl") && hasMod("alt") && chord.Key == "delete" {
		return DesktopKeyChord{Modifiers: []string{"ctrl", "alt"}, Key: "end"}, "Ctrl+Alt+End", nil
	}
	return chord, "", nil
}
