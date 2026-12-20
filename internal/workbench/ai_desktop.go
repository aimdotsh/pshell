// Copyright 2026 pshell contributors
// SPDX-License-Identifier: Apache-2.0

package workbench

import (
	"context"
	"errors"
	"fmt"
	"image"
	"strings"
	"time"
	"unicode/utf8"

	"pshell/internal/ai/gate"
	"pshell/internal/ai/llm"
	"pshell/internal/ai/tools"
	"pshell/internal/desktop"
)

var (
	errNoDesktopSession = errors.New("this session is not a connected graphical remote desktop")
	errDesktopNotShell  = errors.New("this session is a graphical remote desktop (no shell terminal); use the available desktop tools")
)

const (
	defaultDesktopQuietWindow = 45 * time.Millisecond
	nestedDesktopQuietWindow  = 180 * time.Millisecond
	nestedDesktopSettleMS     = 900
	nestedUnicodePasteLimit   = 4096
)

func (b *aiBackend) isNestedDesktop(id uint32) bool {
	if b == nil || id == 0 {
		return false
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.nestedDesktops[id]
}

func (b *aiBackend) setNestedDesktop(id uint32, nested bool) {
	if b == nil || id == 0 {
		return
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	if !nested {
		delete(b.nestedDesktops, id)
		return
	}
	if b.nestedDesktops == nil {
		b.nestedDesktops = make(map[uint32]bool)
	}
	b.nestedDesktops[id] = true
}

var _ gate.DesktopBackend = (*aiBackend)(nil)

// aiDesktopScale 记录某次远程桌面截图时的图像尺寸与最近一次鼠标位置，供后续点击精确换算坐标。
type aiDesktopScale struct {
	imageWidth    int
	imageHeight   int
	desktopWidth  int
	desktopHeight int
	lastX         int
	lastY         int
	hasLastPoint  bool
}

// DesktopScreenshot 截取目标远程桌面的最新完整画面并编码为视觉模型可读的 JPEG。
func (b *aiBackend) DesktopScreenshot(ctx context.Context, args tools.DesktopScreenshotArgs) (gate.DesktopShot, error) {
	if args.WaitMS > 0 {
		if err := sleepWithContext(ctx, time.Duration(args.WaitMS)*time.Millisecond); err != nil {
			return gate.DesktopShot{}, err
		}
	}
	return b.captureDesktopShot(ctx, args.Session, args.MaxEdge, args.WithClickRef)
}

type aiDesktopFrame struct {
	id       uint32
	protocol string
	view     *desktopView
	remote   desktop.Session
	width    int
	height   int
	bgra     []byte
	resume   desktopFrameObservation
	capture  bool
}

// The callback owns the pixels until it returns, including when the RDP
// capture reused this request's buffer. OCR can consume them without JPEG.
func (b *aiBackend) withDesktopFrame(ctx context.Context, handle string, use func(aiDesktopFrame) error) error {
	target, err := aiCall(b.state, ctx, func() (aiDesktopFrame, error) {
		session, err := b.session(handle)
		if err != nil {
			return aiDesktopFrame{}, err
		}
		if session.desk == nil || session.desk.session == nil || session.desk.ended {
			return aiDesktopFrame{}, errNoDesktopSession
		}
		view := session.desk
		proto := view.session.Info().Protocol
		if proto == "" {
			proto = strings.ToUpper(string(session.host.Protocol))
		}
		resume := observeDesktopChange(view.session, !view.active && view.aiUsers == 0)
		b.holdDesktop(view)
		if _, ok := view.session.(desktop.ScreenCapturer); ok {
			return aiDesktopFrame{id: session.ID, protocol: proto, view: view, remote: view.session, resume: resume, capture: true}, nil
		}
		view.present()
		// 对未实现 ScreenCapturer 的自定义或测试桌面会话，回退从 UI surface 读取像素。
		w, h := view.surface.Size()
		if w <= 0 || h <= 0 {
			b.finishDesktopCall(view)
			return aiDesktopFrame{}, desktop.ErrNoScreen
		}
		bgra := make([]byte, w*h*4)
		for y := 0; y < h; y++ {
			for x := 0; x < w; x++ {
				blue, green, red, alpha, ok := view.surface.Pixel(x, y)
				if !ok {
					continue
				}
				at := (y*w + x) * 4
				bgra[at], bgra[at+1], bgra[at+2], bgra[at+3] = blue, green, red, alpha
			}
		}
		return aiDesktopFrame{id: session.ID, protocol: proto, view: view, remote: view.session, width: w, height: h, bgra: bgra}, nil
	})
	if err != nil {
		return err
	}
	defer b.finishDesktopCall(target.view)
	if target.capture {
		if target.resume.source != nil {
			if err := target.resume.settle(ctx, 200*time.Millisecond); err != nil {
				return err
			}
		}
		if capturer, ok := target.remote.(desktop.ScratchCapturer); ok {
			b.captureMu.Lock()
			defer b.captureMu.Unlock()
			target.width, target.height, target.bgra, err = capturer.CaptureScreenInto(b.capturePixels)
			if err == nil && cap(target.bgra) <= 64<<20 {
				b.capturePixels = target.bgra[:0]
				b.scheduleCapturePixelsTrimLocked()
			}
		} else {
			target.width, target.height, target.bgra, err = target.remote.(desktop.ScreenCapturer).CaptureScreen()
		}
		if err != nil {
			return err
		}
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	return use(target)
}

func (b *aiBackend) captureDesktopShot(ctx context.Context, handle string, maxEdge int, withClickRef bool) (shot gate.DesktopShot, err error) {
	if withClickRef {
		b.ocrMu.Lock()
		defer b.ocrMu.Unlock()
		delete(b.desktopImages, handle)
	}
	err = b.withDesktopFrame(ctx, handle, func(frame aiDesktopFrame) error {
		encoded, err := desktop.EncodeScreenshotJPEG(frame.width, frame.height, frame.bgra, maxEdge, desktop.DefaultScreenshotJPEGQuality)
		if err != nil {
			return err
		}
		shot = gate.DesktopShot{
			Image:      llm.Image{MediaType: llm.ImageJPEG, Data: encoded.JPEG},
			ImageWidth: encoded.ImageWidth, ImageHeight: encoded.ImageHeight,
			DesktopWidth: encoded.DesktopWidth, DesktopHeight: encoded.DesktopHeight,
			Protocol: frame.protocol,
		}
		if withClickRef {
			bounds, err := desktopRegionBounds(frame, nil)
			if err != nil {
				return err
			}
			shot.ClickRef = b.rememberDesktopImage(handle, frame, bounds, image.Pt(encoded.ImageWidth, encoded.ImageHeight), true)
			return nil
		}
		b.mu.Lock()
		if b.desktopScales == nil {
			b.desktopScales = make(map[uint32]aiDesktopScale)
		}
		prev := b.desktopScales[frame.id]
		prev.imageWidth = encoded.ImageWidth
		prev.imageHeight = encoded.ImageHeight
		prev.desktopWidth = encoded.DesktopWidth
		prev.desktopHeight = encoded.DesktopHeight
		b.desktopScales[frame.id] = prev
		b.mu.Unlock()
		return nil
	})
	return shot, err
}

// DesktopMouse 在目标远程桌面上执行指针移动、点击、双击、右键、拖拽或滚轮操作。
func (b *aiBackend) DesktopMouse(ctx context.Context, args tools.DesktopMouseArgs) (gate.DesktopActionResult, error) {
	type mouseTarget struct {
		id         uint32
		view       *desktopView
		remote     desktop.Session
		width      int
		height     int
		buttons    desktop.Buttons
		pointerX   int
		pointerY   int
		hasPointer bool
	}
	target, err := aiCall(b.state, ctx, func() (mouseTarget, error) {
		session, err := b.session(args.Session)
		if err != nil {
			return mouseTarget{}, err
		}
		if session.desk == nil || session.desk.session == nil || session.desk.ended {
			return mouseTarget{}, errNoDesktopSession
		}
		view := session.desk
		b.holdDesktop(view)
		view.present()
		w, h := view.session.Size()
		if w <= 0 || h <= 0 {
			w, h = view.width, view.height
		}
		if w <= 0 || h <= 0 {
			b.finishDesktopCall(view)
			return mouseTarget{}, desktop.ErrNoScreen
		}
		return mouseTarget{
			id:         session.ID,
			view:       view,
			remote:     view.session,
			width:      w,
			height:     h,
			buttons:    view.buttons,
			pointerX:   view.remoteX,
			pointerY:   view.remoteY,
			hasPointer: view.hasRemotePointer,
		}, nil
	})
	if err != nil {
		return gate.DesktopActionResult{}, err
	}

	defer b.finishDesktopCall(target.view)
	b.mu.Lock()
	scaleInfo := b.desktopScales[target.id]
	b.mu.Unlock()

	imgW, imgH := scaleInfo.imageWidth, scaleInfo.imageHeight
	if args.ImageWidth > 0 && args.ImageHeight > 0 {
		imgW, imgH = args.ImageWidth, args.ImageHeight
	}
	if imgW <= 0 || imgH <= 0 {
		// 若调用方尚未执行截屏，默认按标准截图长边缩放比例或原生尺寸换算。
		imgW, imgH = target.width, target.height
	}

	resolvePoint := func(x, y int) (int, int) {
		return desktop.ScalePointToDesktop(x, y, imgW, imgH, target.width, target.height)
	}

	rx, ry := target.width/2, target.height/2
	if scaleInfo.hasLastPoint {
		rx = min(max(scaleInfo.lastX, 0), target.width-1)
		ry = min(max(scaleInfo.lastY, 0), target.height-1)
	}
	if args.NativePixels && target.hasPointer {
		rx = min(max(target.pointerX, 0), target.width-1)
		ry = min(max(target.pointerY, 0), target.height-1)
	}
	if args.HasTarget {
		if args.NativePixels {
			if args.X >= target.width || args.Y >= target.height {
				return gate.DesktopActionResult{}, errors.New("scroll coordinates must be inside the remote desktop")
			}
			rx, ry = args.X, args.Y
		} else {
			rx, ry = resolvePoint(args.X, args.Y)
		}
	}

	btn := desktopButtonFor(args.Button)
	buttons := target.buttons
	var summary string
	if err := waitForDesktopInput(ctx, target.remote); err != nil {
		return gate.DesktopActionResult{}, err
	}
	if args.NativePixels {
		b.clearDesktopTargets(args.Session)
	}
	frame := observeDesktopChange(target.remote, args.Screenshot && args.AdaptiveSettle)

	switch args.Action {
	case tools.MouseMove:
		if err := target.remote.SendPointer(rx, ry, buttons); err != nil {
			return gate.DesktopActionResult{}, err
		}
		summary = fmt.Sprintf("moved pointer to desktop (%d, %d)", rx, ry)

	case tools.MouseClick, tools.MouseRightClick, tools.MouseMiddleClick:
		clickBtn := desktop.ButtonLeft
		switch args.Action {
		case tools.MouseRightClick:
			clickBtn = desktop.ButtonRight
		case tools.MouseMiddleClick:
			clickBtn = desktop.ButtonMiddle
		}
		buttons = 0
		if err := clickOnce(ctx, target.remote, rx, ry, clickBtn); err != nil {
			return gate.DesktopActionResult{}, err
		}
		summary = fmt.Sprintf("%s at desktop (%d, %d)", args.Action, rx, ry)

	case tools.MouseDoubleClick:
		buttons = 0
		if err := clickOnce(ctx, target.remote, rx, ry, desktop.ButtonLeft); err != nil {
			return gate.DesktopActionResult{}, err
		}
		if err := sleepWithContext(ctx, 45*time.Millisecond); err != nil {
			return gate.DesktopActionResult{}, err
		}
		if err := clickOnce(ctx, target.remote, rx, ry, desktop.ButtonLeft); err != nil {
			return gate.DesktopActionResult{}, err
		}
		summary = fmt.Sprintf("double_click at desktop (%d, %d)", rx, ry)

	case tools.MouseDown:
		buttons |= btn
		if err := target.remote.SendPointer(rx, ry, buttons); err != nil {
			return gate.DesktopActionResult{}, err
		}
		summary = fmt.Sprintf("mouse_down (%s) at desktop (%d, %d)", args.Button, rx, ry)

	case tools.MouseUp:
		buttons &^= btn
		if err := target.remote.SendPointer(rx, ry, buttons); err != nil {
			return gate.DesktopActionResult{}, err
		}
		summary = fmt.Sprintf("mouse_up (%s) at desktop (%d, %d)", args.Button, rx, ry)

	case tools.MouseDrag:
		fx, fy := rx, ry
		if args.HasFrom {
			fx, fy = resolvePoint(args.FromX, args.FromY)
		} else if scaleInfo.hasLastPoint {
			fx = min(max(scaleInfo.lastX, 0), target.width-1)
			fy = min(max(scaleInfo.lastY, 0), target.height-1)
		}
		buttons = 0
		if err := performDrag(ctx, target.remote, fx, fy, rx, ry, btn); err != nil {
			return gate.DesktopActionResult{}, err
		}
		summary = fmt.Sprintf("dragged (%s) from desktop (%d, %d) to (%d, %d)", args.Button, fx, fy, rx, ry)

	case tools.MouseScroll:
		if err := target.remote.SendWheel(rx, ry, desktop.Wheel{X: args.ScrollX, Y: args.ScrollY}, buttons); err != nil {
			return gate.DesktopActionResult{}, err
		}
		summary = fmt.Sprintf("scrolled (%d, %d) at desktop (%d, %d)", args.ScrollX, args.ScrollY, rx, ry)
	}

	b.mu.Lock()
	if b.desktopScales == nil {
		b.desktopScales = make(map[uint32]aiDesktopScale)
	}
	updated := b.desktopScales[target.id]
	updated.lastX, updated.lastY, updated.hasLastPoint = rx, ry, true
	b.desktopScales[target.id] = updated
	b.mu.Unlock()

	b.noteDesktopPointer(ctx, args.Session, target.view, rx, ry, buttons)
	return b.desktopActionResultWithTiming(ctx, args.Session, summary, args.Screenshot, args.SettleMS, args.AdaptiveSettle, b.isNestedDesktop(target.id), frame), nil
}

func (b *aiBackend) noteDesktopPointer(ctx context.Context, handle string, view *desktopView, x, y int, buttons desktop.Buttons) {
	_, _ = aiCall(b.state, ctx, func() (struct{}, error) {
		if session, err := b.session(handle); err == nil && session.desk == view {
			view.buttons = buttons
			view.remoteX, view.remoteY, view.hasRemotePointer = x, y, true
		}
		if b.state.options.Invalidate != nil {
			b.state.options.Invalidate()
		}
		return struct{}{}, nil
	})
}

// DesktopKeyboard 在目标远程桌面上执行 Unicode 文本输入、剪贴板粘贴或组合快捷键敲击。
func (b *aiBackend) DesktopKeyboard(ctx context.Context, args tools.DesktopKeyboardArgs) (gate.DesktopActionResult, error) {
	type keyboardTarget struct {
		id        uint32
		view      *desktopView
		remote    desktop.Session
		clipboard bool
		isRDP     bool
	}
	target, err := aiCall(b.state, ctx, func() (keyboardTarget, error) {
		session, err := b.session(args.Session)
		if err != nil {
			return keyboardTarget{}, err
		}
		if session.desk == nil || session.desk.session == nil || session.desk.ended {
			return keyboardTarget{}, errNoDesktopSession
		}
		view := session.desk
		b.holdDesktop(view)
		view.releaseInput()
		return keyboardTarget{
			id:        session.ID,
			view:      view,
			remote:    view.session,
			clipboard: view.clipboard,
			isRDP:     view.isRDP(),
		}, nil
	})
	if err != nil {
		return gate.DesktopActionResult{}, err
	}

	defer b.finishDesktopCall(target.view)
	nested := b.isNestedDesktop(target.id)
	if args.Nested != nil {
		nested = *args.Nested
		b.setNestedDesktop(target.id, nested)
	}
	// 在发送任何网络输入前先校验嵌套 mstsc 快捷键是否会被外层堡垒机截获，避免串台误操作。
	var chord tools.DesktopKeyChord
	var mappedKey string
	if args.Action == tools.KeyboardKey {
		chord, err = tools.ParseDesktopKeyChord(args.Key)
		if err != nil {
			return gate.DesktopActionResult{}, err
		}
		if nested {
			chord, mappedKey, err = tools.ResolveNestedDesktopChord(chord)
			if err != nil {
				return gate.DesktopActionResult{}, err
			}
		}
	}

	if err := waitForDesktopInput(ctx, target.remote); err != nil {
		return gate.DesktopActionResult{}, err
	}
	b.clearDesktopTargets(args.Session)
	frame := observeDesktopChange(target.remote, args.Screenshot && args.AdaptiveSettle)
	var summary string
	switch args.Action {
	case tools.KeyboardType:
		normalized := strings.ReplaceAll(args.Text, "\r\n", "\n")
		if err := target.remote.SendText(normalized); err != nil {
			return gate.DesktopActionResult{}, err
		}
		summary = fmt.Sprintf("typed %d bytes", len(normalized))

	case tools.KeyboardPaste:
		normalized := strings.ReplaceAll(args.Text, "\r\n", "\n")
		unicodeCap, hasUnicodeCap := target.remote.(desktop.UnicodeTextInput)
		// 嵌套 mstsc 下外层剪贴板就绪并不代表内层剪贴板已打通或同步，优先改走 IME-safe Unicode 注入以防粘贴内层旧剪贴板。
		if nested && hasUnicodeCap && unicodeCap.SupportsUnicodeInput() && utf8.RuneCountInString(normalized) <= nestedUnicodePasteLimit {
			if err := target.remote.SendText(normalized); err != nil {
				return gate.DesktopActionResult{}, err
			}
			summary = fmt.Sprintf("typed %d bytes via IME-safe Unicode input (nested desktop)", len(normalized))
			break
		}
		clipboardOK := false
		if target.clipboard {
			if synced, ok := target.remote.(desktop.SyncedClipboard); ok {
				clipboardOK = synced.SyncClipboardText(normalized, 150*time.Millisecond) == nil
			} else if target.remote.SetClipboard(normalized) == nil {
				if err := sleepWithContext(ctx, 40*time.Millisecond); err != nil {
					return gate.DesktopActionResult{}, err
				}
				clipboardOK = true
			}
		}
		if clipboardOK {
			if err := tapDesktopChord(ctx, target.remote, tools.DesktopKeyChord{Modifiers: []string{"ctrl"}, Rune: 'v'}); err != nil {
				return gate.DesktopActionResult{}, err
			}
			summary = fmt.Sprintf("pasted %d bytes via remote clipboard", len(normalized))
		} else {
			if err := target.remote.SendText(normalized); err != nil {
				return gate.DesktopActionResult{}, err
			}
			summary = fmt.Sprintf("typed %d bytes (clipboard unavailable)", len(normalized))
		}

	case tools.KeyboardKey:
		for i := 0; i < args.Repeat; i++ {
			if i > 0 {
				if err := sleepWithContext(ctx, 35*time.Millisecond); err != nil {
					return gate.DesktopActionResult{}, err
				}
			}
			if err := tapDesktopChord(ctx, target.remote, chord); err != nil {
				return gate.DesktopActionResult{}, err
			}
		}
		keyLabel := args.Key
		if mappedKey != "" {
			keyLabel = fmt.Sprintf("%s (mapped to %s for nested mstsc)", args.Key, mappedKey)
		}
		if args.Repeat > 1 {
			summary = fmt.Sprintf("pressed %s (%d times)", keyLabel, args.Repeat)
		} else {
			summary = "pressed " + keyLabel
		}
	}

	_, _ = aiCall(b.state, ctx, func() (struct{}, error) {
		if b.state.options.Invalidate != nil {
			b.state.options.Invalidate()
		}
		return struct{}{}, nil
	})

	return b.desktopActionResultWithTiming(ctx, args.Session, summary, args.Screenshot, args.SettleMS, args.AdaptiveSettle, nested, frame), nil
}

func waitForDesktopInput(ctx context.Context, session desktop.Session) error {
	scheduler, ok := session.(desktop.InputScheduler)
	if !ok {
		return ctx.Err()
	}
	ready := make(chan struct{})
	if err := scheduler.ScheduleInput(false, func() { close(ready) }); err != nil {
		return err
	}
	select {
	case <-ready:
		return ctx.Err()
	case <-session.Done():
		return errNoDesktopSession
	case <-ctx.Done():
		return ctx.Err()
	}
}

type desktopFrameObservation struct {
	source  desktop.PictureChangeSource
	changed <-chan struct{}
}

func observeDesktopChange(session desktop.Session, enabled bool) desktopFrameObservation {
	if source, ok := session.(desktop.PictureChangeSource); enabled && ok {
		return desktopFrameObservation{source: source, changed: source.NextPictureChange()}
	}
	return desktopFrameObservation{}
}

func (frame desktopFrameObservation) settle(ctx context.Context, limit time.Duration) error {
	return frame.settleWithQuiet(ctx, limit, defaultDesktopQuietWindow)
}

func (frame desktopFrameObservation) settleWithQuiet(ctx context.Context, limit, quietWindow time.Duration) error {
	if frame.source == nil || limit <= 0 {
		return sleepWithContext(ctx, limit)
	}
	if quietWindow <= 0 {
		quietWindow = defaultDesktopQuietWindow
	}
	deadline := time.NewTimer(limit)
	defer deadline.Stop()
	quiet := time.NewTimer(limit)
	defer quiet.Stop()
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-deadline.C:
			return nil
		case <-quiet.C:
			return nil
		case <-frame.changed:
			frame.changed = frame.source.NextPictureChange()
			quiet.Reset(quietWindow)
		}
	}
}

func (b *aiBackend) desktopActionResultWithTiming(ctx context.Context, session, summary string, screenshot bool, settleMS int, adaptiveSettle, nested bool, frame desktopFrameObservation) gate.DesktopActionResult {
	out := gate.DesktopActionResult{Summary: summary}
	if !screenshot {
		return out
	}
	quietWindow := defaultDesktopQuietWindow
	if nested {
		quietWindow = nestedDesktopQuietWindow
		if adaptiveSettle && settleMS < nestedDesktopSettleMS {
			settleMS = nestedDesktopSettleMS
		}
	}
	if err := frame.settleWithQuiet(ctx, time.Duration(settleMS)*time.Millisecond, quietWindow); err != nil {
		out.ShotError = err
		return out
	}
	shot, err := b.captureDesktopShot(ctx, session, tools.DefaultScreenshotEdge, false)
	if err != nil {
		out.ShotError = err
		return out
	}
	out.Shot = &shot
	return out
}

func desktopButtonFor(name string) desktop.Buttons {
	switch name {
	case tools.MouseButtonRight:
		return desktop.ButtonRight
	case tools.MouseButtonMiddle:
		return desktop.ButtonMiddle
	default:
		return desktop.ButtonLeft
	}
}

func clickOnce(ctx context.Context, remote desktop.Session, x, y int, button desktop.Buttons) error {
	if err := remote.SendPointer(x, y, 0); err != nil {
		return err
	}
	if err := remote.SendPointer(x, y, button); err != nil {
		return err
	}
	if err := sleepWithContext(ctx, 20*time.Millisecond); err != nil {
		_ = remote.SendPointer(x, y, 0)
		return err
	}
	return remote.SendPointer(x, y, 0)
}

func performDrag(ctx context.Context, remote desktop.Session, fromX, fromY, toX, toY int, button desktop.Buttons) error {
	if err := remote.SendPointer(fromX, fromY, 0); err != nil {
		return err
	}
	if err := remote.SendPointer(fromX, fromY, button); err != nil {
		return err
	}
	const steps = 6
	for step := 1; step <= steps; step++ {
		if err := sleepWithContext(ctx, 12*time.Millisecond); err != nil {
			_ = remote.SendPointer(toX, toY, 0)
			return err
		}
		cx := fromX + (toX-fromX)*step/steps
		cy := fromY + (toY-fromY)*step/steps
		if err := remote.SendPointer(cx, cy, button); err != nil {
			_ = remote.SendPointer(cx, cy, 0)
			return err
		}
	}
	return remote.SendPointer(toX, toY, 0)
}

func tapDesktopChord(ctx context.Context, remote desktop.Session, chord tools.DesktopKeyChord) error {
	mods := make([]desktop.Key, 0, len(chord.Modifiers))
	for _, m := range chord.Modifiers {
		if key, ok := desktopModifierKey(m); ok {
			mods = append(mods, key)
		}
	}
	mainEvent, err := desktopMainKeyEvent(chord)
	if err != nil {
		return err
	}
	for _, mod := range mods {
		if err := remote.SendKey(desktop.KeyEvent{Key: mod, Down: true}); err != nil {
			return err
		}
	}
	mainEvent.Down = true
	if err := remote.SendKey(mainEvent); err != nil {
		for i := len(mods) - 1; i >= 0; i-- {
			_ = remote.SendKey(desktop.KeyEvent{Key: mods[i], Down: false})
		}
		return err
	}
	_ = sleepWithContext(ctx, 12*time.Millisecond)
	mainEvent.Down = false
	firstErr := remote.SendKey(mainEvent)
	for i := len(mods) - 1; i >= 0; i-- {
		if err := remote.SendKey(desktop.KeyEvent{Key: mods[i], Down: false}); err != nil && firstErr == nil {
			firstErr = err
		}
	}
	return firstErr
}

func desktopModifierKey(mod string) (desktop.Key, bool) {
	switch mod {
	case "ctrl":
		return desktop.KeyControl, true
	case "alt":
		return desktop.KeyAlt, true
	case "shift":
		return desktop.KeyShift, true
	case "win":
		return desktop.KeyMeta, true
	}
	return desktop.KeyNone, false
}

func desktopMainKeyEvent(chord tools.DesktopKeyChord) (desktop.KeyEvent, error) {
	if chord.Rune != 0 {
		return desktop.KeyEvent{Rune: chord.Rune}, nil
	}
	switch chord.Key {
	case "enter":
		return desktop.KeyEvent{Key: desktop.KeyEnter}, nil
	case "tab":
		return desktop.KeyEvent{Key: desktop.KeyTab}, nil
	case "backspace":
		return desktop.KeyEvent{Key: desktop.KeyBackspace}, nil
	case "escape":
		return desktop.KeyEvent{Key: desktop.KeyEscape}, nil
	case "delete":
		return desktop.KeyEvent{Key: desktop.KeyDelete}, nil
	case "insert":
		return desktop.KeyEvent{Key: desktop.KeyInsert}, nil
	case "home":
		return desktop.KeyEvent{Key: desktop.KeyHome}, nil
	case "end":
		return desktop.KeyEvent{Key: desktop.KeyEnd}, nil
	case "pageup":
		return desktop.KeyEvent{Key: desktop.KeyPageUp}, nil
	case "pagedown":
		return desktop.KeyEvent{Key: desktop.KeyPageDown}, nil
	case "left":
		return desktop.KeyEvent{Key: desktop.KeyLeft}, nil
	case "right":
		return desktop.KeyEvent{Key: desktop.KeyRight}, nil
	case "up":
		return desktop.KeyEvent{Key: desktop.KeyUp}, nil
	case "down":
		return desktop.KeyEvent{Key: desktop.KeyDown}, nil
	case "space":
		return desktop.KeyEvent{Rune: ' '}, nil
	case "capslock":
		return desktop.KeyEvent{Key: desktop.KeyCapsLock}, nil
	case "menu":
		return desktop.KeyEvent{Key: desktop.KeyMenu}, nil
	case "ctrl", "alt", "shift", "win":
		key, _ := desktopModifierKey(chord.Key)
		return desktop.KeyEvent{Key: key}, nil
	case "f1", "f2", "f3", "f4", "f5", "f6", "f7", "f8", "f9", "f10", "f11", "f12":
		var index int
		_, _ = fmt.Sscanf(chord.Key, "f%d", &index)
		return desktop.KeyEvent{Key: desktop.KeyF1 + desktop.Key(index-1)}, nil
	}
	return desktop.KeyEvent{}, fmt.Errorf("unsupported desktop key %q", chord.Key)
}

func sleepWithContext(ctx context.Context, d time.Duration) error {
	if d <= 0 {
		return ctx.Err()
	}
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-timer.C:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

// holdDesktop runs on the window thread. Keep pictures flowing between
// inspections and clicks, even if the user changes tabs during the request.
func (b *aiBackend) holdDesktop(view *desktopView) {
	if b.scoped {
		if b.activeDesktops[view] {
			return
		}
		if b.activeDesktops == nil {
			b.activeDesktops = make(map[*desktopView]bool)
		}
		b.activeDesktops[view] = true
	}
	view.aiUsers++
	if view.aiUsers == 1 && !view.active {
		view.session.SetActive(true)
	}
}

// The shared MCP backend has no request-level close. Each tool owns one
// hold until its work finishes, including any nested screenshot.
func (b *aiBackend) finishDesktopCall(view *desktopView) {
	if !b.scoped {
		b.state.aiPost(func(*State) { view.releaseAIUse() })
	}
}

// aiCapturePixelsIdleTTL 控制 AI 远程桌面截屏复用缓冲的空闲保留时长，超时自动释放回 OS。
var aiCapturePixelsIdleTTL = 30 * time.Second

func (b *aiBackend) scheduleCapturePixelsTrimLocked() {
	if b.captureTrim != nil {
		b.captureTrim.Stop()
	}
	b.captureTrim = time.AfterFunc(aiCapturePixelsIdleTTL, func() {
		b.releaseCapturePixels()
	})
}

func (b *aiBackend) releaseCapturePixels() {
	if b == nil {
		return
	}
	b.captureMu.Lock()
	if b.captureTrim != nil {
		b.captureTrim.Stop()
		b.captureTrim = nil
	}
	hadBuffer := cap(b.capturePixels) > 0
	b.capturePixels = nil
	b.captureMu.Unlock()
	if hadBuffer {
		memoryTrim.request()
	}
}

// Called on the window thread on completion, cancellation and shutdown.
func (b *aiBackend) releaseDesktops() {
	if b == nil {
		return
	}
	for view := range b.activeDesktops {
		view.releaseAIUse()
	}
	b.activeDesktops = nil
	b.releaseCapturePixels()
}

func (view *desktopView) releaseAIUse() {
	view.aiUsers--
	if view.aiUsers != 0 || view.active || view.ended {
		return
	}
	select {
	case <-view.session.Done():
		return
	default:
		view.session.SetActive(false)
	}
}
