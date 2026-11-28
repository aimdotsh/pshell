// Copyright 2026 pshell contributors
// SPDX-License-Identifier: Apache-2.0

package gate

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"

	"pshell/internal/ai/llm"
	"pshell/internal/ai/risk"
	"pshell/internal/ai/tools"
)

// DesktopShot 描述一次远程桌面画面抓拍结果及其坐标空间信息。
type DesktopShot struct {
	Image         llm.Image
	ImageWidth    int
	ImageHeight   int
	DesktopWidth  int
	DesktopHeight int
	Protocol      string
}

// DesktopActionResult 描述一次远程桌面鼠标或键盘操作的执行摘要与可选跟拍画面。
type DesktopActionResult struct {
	Summary string
	Shot    *DesktopShot
}

// DesktopBackend 是支持图形化远程桌面 Computer Use 操控的后端扩展接口。
type DesktopBackend interface {
	DesktopScreenshot(ctx context.Context, args tools.DesktopScreenshotArgs) (DesktopShot, error)
	DesktopMouse(ctx context.Context, args tools.DesktopMouseArgs) (DesktopActionResult, error)
	DesktopKeyboard(ctx context.Context, args tools.DesktopKeyboardArgs) (DesktopActionResult, error)
}

// ClassifyDesktopMouse 评估一次远程桌面鼠标操控动作的风险等级。
func ClassifyDesktopMouse(args tools.DesktopMouseArgs) risk.Assessment {
	switch args.Action {
	case tools.MouseMove, tools.MouseScroll:
		return risk.Assessment{Level: risk.Low}
	default:
		return risk.Assessment{
			Level:   risk.Medium,
			Reasons: []string{"interacts with the remote desktop GUI"},
		}
	}
}

// ClassifyDesktopKeyboard 评估一次远程桌面键盘输入动作的风险等级。
func ClassifyDesktopKeyboard(args tools.DesktopKeyboardArgs) risk.Assessment {
	if args.Action == tools.KeyboardKey {
		if chord, err := tools.ParseDesktopKeyChord(args.Key); err == nil && isHighRiskDesktopChord(chord) {
			return risk.Assessment{
				Level:   risk.High,
				Reasons: []string{"sends a system or window-closing shortcut (" + args.Key + ") on the remote desktop"},
			}
		}
	}
	return risk.Assessment{
		Level:   risk.Medium,
		Reasons: []string{"sends keyboard input to the remote desktop"},
	}
}

func isHighRiskDesktopChord(chord tools.DesktopKeyChord) bool {
	hasMod := func(m string) bool { return slices.Contains(chord.Modifiers, m) }
	switch {
	case hasMod("alt") && chord.Key == "f4":
		return true
	case hasMod("ctrl") && hasMod("alt") && chord.Key == "delete":
		return true
	case hasMod("win") && (chord.Rune == 'r' || chord.Rune == 'x'):
		return true
	case hasMod("shift") && chord.Key == "delete":
		return true
	}
	return false
}

func summarizeDesktopMouse(args tools.DesktopMouseArgs) string {
	switch args.Action {
	case tools.MouseScroll:
		if args.HasTarget {
			return fmt.Sprintf("desktop scroll (%d, %d) at (%d, %d)", args.ScrollX, args.ScrollY, args.X, args.Y)
		}
		return fmt.Sprintf("desktop scroll (%d, %d)", args.ScrollX, args.ScrollY)
	case tools.MouseDrag:
		if args.HasFrom {
			return fmt.Sprintf("desktop drag %s (%d, %d) -> (%d, %d)", args.Button, args.FromX, args.FromY, args.X, args.Y)
		}
		return fmt.Sprintf("desktop drag %s to (%d, %d)", args.Button, args.X, args.Y)
	case tools.MouseDown, tools.MouseUp:
		return fmt.Sprintf("desktop %s %s at (%d, %d)", args.Action, args.Button, args.X, args.Y)
	default:
		return fmt.Sprintf("desktop %s at (%d, %d)", args.Action, args.X, args.Y)
	}
}

func summarizeDesktopKeyboard(args tools.DesktopKeyboardArgs) string {
	switch args.Action {
	case tools.KeyboardKey:
		if args.Repeat > 1 {
			return fmt.Sprintf("desktop key %s (x%d)", args.Key, args.Repeat)
		}
		return "desktop key " + args.Key
	default:
		preview := strings.ReplaceAll(args.Text, "\n", `\n`)
		if runes := []rune(preview); len(runes) > 48 {
			preview = string(runes[:48]) + "…"
		}
		return fmt.Sprintf("desktop %s %q (%d bytes)", args.Action, preview, len(args.Text))
	}
}

func formatDesktopResult(actionSummary string, shot *DesktopShot) Result {
	if shot == nil {
		return Result{Text: actionSummary}
	}
	meta := struct {
		Action         string `json:"action,omitempty"`
		ImageWidth     int    `json:"image_width"`
		ImageHeight    int    `json:"image_height"`
		DesktopWidth   int    `json:"desktop_width"`
		DesktopHeight  int    `json:"desktop_height"`
		Protocol       string `json:"protocol,omitempty"`
		CoordinateNote string `json:"coordinate_note"`
	}{
		Action:         actionSummary,
		ImageWidth:     shot.ImageWidth,
		ImageHeight:    shot.ImageHeight,
		DesktopWidth:   shot.DesktopWidth,
		DesktopHeight:  shot.DesktopHeight,
		Protocol:       shot.Protocol,
		CoordinateNote: "Use x in [0, image_width-1] and y in [0, image_height-1] for desktop_mouse; coordinates are automatically scaled to desktop_width x desktop_height.",
	}
	structured, _ := json.Marshal(meta)
	var images []llm.Image
	if len(shot.Image.Data) > 0 && shot.Image.MediaType != "" {
		images = []llm.Image{shot.Image}
	}
	return Result{
		Text:       string(structured),
		Structured: structured,
		Images:     images,
	}
}

func (g Gate) runDesktopTool(ctx context.Context, name string, raw []byte) (Result, bool) {
	switch name {
	case tools.NameDesktopScreenshot, tools.NameDesktopMouse, tools.NameDesktopKeyboard:
	default:
		return Result{}, false
	}
	desktopBackend, ok := g.Backend.(DesktopBackend)
	if !ok {
		return Result{Text: "remote desktop control is unavailable on this backend", IsError: true}, true
	}
	switch name {
	case tools.NameDesktopScreenshot:
		args, err := tools.DecodeDesktopScreenshot(raw)
		if err != nil {
			return failure(err), true
		}
		if args.Session, err = g.targetSession(args.Session); err != nil {
			return failure(err), true
		}
		shot, err := desktopBackend.DesktopScreenshot(ctx, args)
		if err != nil {
			return failure(err), true
		}
		return formatDesktopResult("", &shot), true
	case tools.NameDesktopMouse:
		args, err := tools.DecodeDesktopMouse(raw)
		if err != nil {
			return failure(err), true
		}
		if args.Session, err = g.targetSession(args.Session); err != nil {
			return failure(err), true
		}
		assessment := ClassifyDesktopMouse(args)
		if denied := g.ask(ctx, name, tools.Exec, args.Session, summarizeDesktopMouse(args), assessment); denied != nil {
			return *denied, true
		}
		out, err := desktopBackend.DesktopMouse(ctx, args)
		if err != nil {
			return failure(err), true
		}
		return formatDesktopResult(out.Summary, out.Shot), true
	case tools.NameDesktopKeyboard:
		args, err := tools.DecodeDesktopKeyboard(raw)
		if err != nil {
			return failure(err), true
		}
		if args.Session, err = g.targetSession(args.Session); err != nil {
			return failure(err), true
		}
		assessment := ClassifyDesktopKeyboard(args)
		if denied := g.ask(ctx, name, tools.Exec, args.Session, summarizeDesktopKeyboard(args), assessment); denied != nil {
			return *denied, true
		}
		out, err := desktopBackend.DesktopKeyboard(ctx, args)
		if err != nil {
			return failure(err), true
		}
		return formatDesktopResult(out.Summary, out.Shot), true
	}
	return Result{}, false
}
