// Copyright 2026 pshell contributors
// SPDX-License-Identifier: Apache-2.0

package gate

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"sync"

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
	ClickRef      string
}

// DesktopActionResult 描述一次远程桌面鼠标或键盘操作的执行摘要与可选跟拍画面。
type DesktopActionResult struct {
	Summary string
	Shot    *DesktopShot
	// ShotError describes a follow-up capture failure after the action succeeded.
	ShotError error
}

// DesktopBackend 是支持图形化远程桌面 Computer Use 操控的后端扩展接口。
type DesktopBackend interface {
	DesktopScreenshot(ctx context.Context, args tools.DesktopScreenshotArgs) (DesktopShot, error)
	DesktopMouse(ctx context.Context, args tools.DesktopMouseArgs) (DesktopActionResult, error)
	DesktopKeyboard(ctx context.Context, args tools.DesktopKeyboardArgs) (DesktopActionResult, error)
}

// DesktopDisclosure records which sessions the user agreed to share with
// this request's recipient. A new request starts with no decisions.
type DesktopDisclosure struct {
	recipient string
	mu        sync.Mutex
	decisions map[desktopDisclosureKey]bool
	needsOCR  map[string]bool
}

type desktopDisclosureKey struct {
	session, tool, extent string
}

const desktopOCRTextDisclosure = "text recognized from the screen"

func NewDesktopDisclosure(recipient string) *DesktopDisclosure {
	return &DesktopDisclosure{recipient: recipient, decisions: make(map[desktopDisclosureKey]bool), needsOCR: make(map[string]bool)}
}

func (g Gate) approveDesktopDisclosure(ctx context.Context, session string) *Result {
	tool, data := tools.NameDesktopScreenshot, "screenshots"
	if g.DesktopOCR {
		tool, data = tools.NameDesktopInspect, desktopOCRTextDisclosure
	}
	return g.approveDesktopSharing(ctx, session, tool, data)
}

func (g Gate) approveDesktopSharing(ctx context.Context, session, tool, data string) *Result {
	if g.Approver == nil || session == "" {
		return &Result{Text: "sharing remote desktop " + data + " requires a named session and explicit approval", IsError: true, Denied: true}
	}

	recipient := "the connected MCP client"
	disclosure := g.DesktopDisclosure
	scope := ""
	if disclosure != nil {
		recipient = disclosure.recipient
		scope = " for this request"
		disclosure.mu.Lock()
		defer disclosure.mu.Unlock()
	}
	if ctx.Err() != nil {
		result := failure(ctx.Err())
		return &result
	}
	key := desktopDisclosureKey{session: session, tool: tool, extent: data}
	declined := &Result{Text: "the user declined to share " + data + " from this session", IsError: true, Denied: true}
	if disclosure != nil {
		if approved, decided := disclosure.decisions[key]; decided {
			if approved {
				return nil
			}
			return declined
		}
	}

	label := g.sessionLabel(session)
	if g.Target == nil {
		sessions, err := g.Backend.Sessions(ctx)
		if err != nil {
			result := failure(err)
			return &result
		}
		index := slices.IndexFunc(sessions, func(info SessionInfo) bool { return info.ID == session && info.Desktop && info.Ready })
		if index == -1 {
			return &Result{Text: "the requested desktop session is unavailable", IsError: true}
		}
		if info := sessions[index]; info.Title != "" {
			label = info.Title
			if info.Address != "" {
				label += " · " + info.Address
			}
		}
	}
	approved, _, err := g.Approver(ctx, Request{
		Tool: tool, Kind: tools.Read, Session: session, SessionLabel: label,
		Summary:    "Share " + data + " from this remote desktop with " + recipient + scope,
		Assessment: risk.Assessment{Level: risk.High, Reasons: []string{"the screen may contain credentials or private information"}},
	})
	if err != nil {
		return &Result{Text: "remote desktop sharing approval failed: " + err.Error(), IsError: true, Denied: true}
	}
	if ctx.Err() != nil {
		result := failure(ctx.Err())
		return &result
	}
	if disclosure != nil {
		disclosure.decisions[key] = approved
		if approved && g.DesktopOCR && tool == tools.NameDesktopScreenshot {
			// The full-screen prompt names both images and recognized text. Keep
			// any previous, explicit decision about text sharing in this request.
			textKey := desktopDisclosureKey{session: session, tool: tools.NameDesktopInspect, extent: desktopOCRTextDisclosure}
			if _, decided := disclosure.decisions[textKey]; !decided {
				disclosure.decisions[textKey] = true
			}
		}
	}
	if !approved {
		return declined
	}
	return nil
}

func (g Gate) desktopImageNeedsOCR(session string) bool {
	if !g.DesktopOCR || g.DesktopDisclosure == nil {
		return false
	}
	d := g.DesktopDisclosure
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.needsOCR[session]
}

func (g Gate) requireDesktopOCR(session string, required bool) {
	if !g.DesktopOCR || g.DesktopDisclosure == nil {
		return
	}
	d := g.DesktopDisclosure
	d.mu.Lock()
	defer d.mu.Unlock()
	if required {
		d.needsOCR[session] = true
	} else {
		delete(d.needsOCR, session)
	}
}

func desktopReadBeforeAnotherImage() Result {
	return Result{Text: "An image was already shared. Read the current state with desktop_inspect before requesting another image. You can still click using a current image ref.", IsError: true}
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

func formatDesktopShot(actionSummary string, shot *DesktopShot) Result {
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
		ClickRef       string `json:"crop_ref,omitempty"`
		CoordinateNote string `json:"coordinate_note"`
	}{
		Action:         actionSummary,
		ImageWidth:     shot.ImageWidth,
		ImageHeight:    shot.ImageHeight,
		DesktopWidth:   shot.DesktopWidth,
		DesktopHeight:  shot.DesktopHeight,
		Protocol:       shot.Protocol,
		ClickRef:       shot.ClickRef,
		CoordinateNote: "Use x in [0, image_width-1] and y in [0, image_height-1] for desktop_mouse; coordinates are automatically scaled to desktop_width x desktop_height.",
	}
	if shot.ClickRef != "" {
		meta.CoordinateNote = "Full desktop image. To click, use desktop_mouse with crop_ref and x/y measured in this image, up to image_width - 1 and image_height - 1. Return to desktop_inspect to verify the result before requesting another image."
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

func (out DesktopActionResult) result(screenshot bool) Result {
	if !screenshot {
		return Result{Text: out.Summary}
	}
	if out.ShotError != nil {
		details := struct {
			Action          string `json:"action"`
			ScreenshotError string `json:"screenshot_error"`
		}{Action: out.Summary, ScreenshotError: out.ShotError.Error()}
		structured, _ := json.Marshal(details)
		return Result{Text: string(structured), Structured: structured}
	}
	return formatDesktopShot(out.Summary, out.Shot)
}

func (g Gate) runDesktopTool(ctx context.Context, name string, raw []byte) (Result, bool) {
	if name == tools.NameDesktopInspect || name == tools.NameDesktopClick {
		return g.runDesktopOCR(ctx, name, raw), true
	}
	if name == tools.NameDesktopCrop {
		return g.runDesktopCrop(ctx, raw), true
	}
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
		decode := tools.DecodeDesktopScreenshot
		if g.DesktopOCR {
			decode = tools.DecodeDesktopOCRScreenshot
		}
		args, err := decode(raw)
		if err != nil {
			return failure(err), true
		}
		if args.Session, err = g.targetSession(args.Session); err != nil {
			return failure(err), true
		}
		if g.desktopImageNeedsOCR(args.Session) {
			return desktopReadBeforeAnotherImage(), true
		}
		var denied *Result
		if g.DesktopOCR {
			denied = g.approveDesktopSharing(ctx, args.Session, name, "full-screen images and recognized screen text")
		} else {
			denied = g.approveDesktopDisclosure(ctx, args.Session)
		}
		if denied != nil {
			return *denied, true
		}
		shot, err := desktopBackend.DesktopScreenshot(ctx, args)
		if err != nil {
			return failure(err), true
		}
		result := formatDesktopShot("", &shot)
		if len(result.Images) != 0 {
			g.requireDesktopOCR(args.Session, true)
		}
		return result, true
	case tools.NameDesktopMouse:
		decode := tools.DecodeDesktopMouse
		if g.DesktopOCR {
			decode = tools.DecodeDesktopOCRMouse
		}
		args, err := decode(raw)
		if err != nil {
			return failure(err), true
		}
		if args.Session, err = g.targetSession(args.Session); err != nil {
			return failure(err), true
		}
		if g.DesktopOCR {
			args.Screenshot = false
			switch {
			case args.Action == tools.MouseScroll && args.CropRef == "":
				args.NativePixels = true
			case args.Action == tools.MouseClick && args.CropRef != "":
				return g.runDesktopCropClick(ctx, args), true
			default:
				return Result{Text: "local OCR mouse uses scroll or a click with crop_ref from an approved desktop image; use desktop_click for text refs", IsError: true, Denied: true}, true
			}
		}
		assessment := ClassifyDesktopMouse(args)
		if denied := g.ask(ctx, name, tools.Exec, args.Session, summarizeDesktopMouse(args), assessment); denied != nil {
			return *denied, true
		}
		if args.Screenshot {
			if denied := g.approveDesktopDisclosure(ctx, args.Session); denied != nil {
				return *denied, true
			}
		}
		out, err := desktopBackend.DesktopMouse(ctx, args)
		if err != nil {
			return failure(err), true
		}
		return out.result(args.Screenshot), true
	case tools.NameDesktopKeyboard:
		args, err := tools.DecodeDesktopKeyboard(raw)
		if err != nil {
			return failure(err), true
		}
		if g.DesktopOCR {
			args.Screenshot = false
		}
		if args.Session, err = g.targetSession(args.Session); err != nil {
			return failure(err), true
		}
		assessment := ClassifyDesktopKeyboard(args)
		if denied := g.ask(ctx, name, tools.Exec, args.Session, summarizeDesktopKeyboard(args), assessment); denied != nil {
			return *denied, true
		}
		if args.Screenshot {
			if denied := g.approveDesktopDisclosure(ctx, args.Session); denied != nil {
				return *denied, true
			}
		}
		out, err := desktopBackend.DesktopKeyboard(ctx, args)
		if err != nil {
			return failure(err), true
		}
		return out.result(args.Screenshot), true
	}
	return Result{}, false
}
