// Copyright 2026 pshell contributors
// SPDX-License-Identifier: Apache-2.0

package workbench

import (
	"context"
	"image"
	"strings"
	"time"

	"pshell/internal/desktop"
	"pshell/internal/desktop/ocr"
	"pshell/internal/otp"
)

const (
	// RDP 连接建立后自动检测登录界面并填入一次性验证码的最大窗口时长。
	rdpAutoOTPWindow = 15 * time.Second
	// 轮询首帧及登录界面的间隔。
	rdpAutoOTPPollInterval = 450 * time.Millisecond
	// TOTP 剩余有效时间低于该阈值时，自动等待进入下一个周期再填入，避免刚提交即过期。
	rdpAutoOTPMinRemaining = 2 * time.Second
	// 自动填入阶段 1 点击账号磁贴后，等待输入框展开的缓冲时间。
	rdpAutoOTPTileSettle = 650 * time.Millisecond
	// 登录屏文字行上限：若画面文本过密，说明已进入常规桌面应用而非登录屏，避免误触。
	rdpAutoOTPMaxLoginLines = 24
)

type autoOTPActionKind uint8

const (
	autoOTPActionNone autoOTPActionKind = iota
	autoOTPActionClickTile
	autoOTPActionFill
)

type autoOTPPlan struct {
	kind  autoOTPActionKind
	point image.Point
}

// desktopOCRFunc 允许在单元测试中注入离线 OCR 实现，生产环境默认调用客户端本地 ocr.Recognize。
var desktopOCRFunc = ocr.Recognize

// planDesktopAutoOTP 根据当前 RDP 画面 OCR 结果判定所处登录阶段与目标坐标。
// 仅在命中明确 OTP 输入框或登录屏账号磁贴时返回动作，避免向已登录桌面误输。
func planDesktopAutoOTP(width, height int, lines []ocr.Text, hostUser string, tileClicked bool) autoOTPPlan {
	if width <= 0 || height <= 0 || len(lines) == 0 {
		return autoOTPPlan{}
	}
	// 阶段 2 优先：识别到一次性密码提示词或输入框占位文字（例如 multiOTP 的 "One-time password"）。
	if target, ok := findDesktopOTPInputPoint(width, height, lines); ok {
		return autoOTPPlan{kind: autoOTPActionFill, point: target}
	}
	// 阶段 1：尚未点击过账号磁贴且画面处于简洁登录屏，定位并点击对应账号磁贴展开输入框。
	if tileClicked || len(lines) > rdpAutoOTPMaxLoginLines {
		return autoOTPPlan{}
	}
	if target, ok := findDesktopLoginTilePoint(width, height, lines, hostUser); ok {
		return autoOTPPlan{kind: autoOTPActionClickTile, point: target}
	}
	return autoOTPPlan{}
}

// findDesktopOTPInputPoint 查找 OTP 输入框的聚焦点击点。
// 当界面同时出现上方标签和下方输入框占位文字（如两处 "One-time password"）时，
// 优先点击最下方一行，确保焦点准确落入输入框内部。
func findDesktopOTPInputPoint(width, height int, lines []ocr.Text) (image.Point, bool) {
	var matches []ocr.Text
	for _, line := range lines {
		if line.Confidence < desktopOCRMinConfidence {
			continue
		}
		if isOTPPromptText(line.Value) {
			matches = append(matches, line)
		}
	}
	if len(matches) == 0 {
		return image.Point{}, false
	}
	chosen := matches[0]
	for _, candidate := range matches[1:] {
		if candidate.Bounds.Min.Y > chosen.Bounds.Min.Y {
			chosen = candidate
		}
	}
	x := chosen.Bounds.Min.X + chosen.Bounds.Dx()/2
	y := chosen.Bounds.Min.Y + chosen.Bounds.Dy()/2
	// 若只有单个标签（如 "One-time password:" 且无占位文字），点击标签正下方约 24px 落入输入框。
	if len(matches) == 1 && (strings.HasSuffix(strings.TrimSpace(chosen.Value), ":") || strings.HasSuffix(strings.TrimSpace(chosen.Value), "：")) {
		y = min(height-1, chosen.Bounds.Max.Y+24)
	}
	return clampDesktopPoint(image.Pt(x, y), width, height), true
}

// isOTPPromptText 判断 OCR 文本是否为常见的一次性验证码/动态口令提示词。
func isOTPPromptText(raw string) bool {
	s := strings.ToLower(strings.TrimSpace(raw))
	if s == "" || len([]rune(s)) > 48 {
		return false
	}
	phrases := []string{
		"one-time password",
		"one time password",
		"one-time code",
		"one time code",
		"verification code",
		"authenticator code",
		"passcode",
		"一次性密码",
		"一次性密碼",
		"一次性验证码",
		"一次性驗證碼",
		"动态口令",
		"動態口令",
		"动态密码",
		"動態密碼",
	}
	for _, p := range phrases {
		if strings.Contains(s, p) {
			return true
		}
	}
	// 对简短的 "otp" / "totp" 按独立词匹配，避免误命中普通单词子串。
	trimmed := strings.Trim(s, ":：[]() ")
	return trimmed == "otp" || trimmed == "totp" || strings.HasPrefix(trimmed, "otp ") || strings.HasSuffix(trimmed, " otp")
}

// findDesktopLoginTilePoint 在 Windows 登录界面中查找待点击的账号磁贴中心点。
func findDesktopLoginTilePoint(width, height int, lines []ocr.Text, hostUser string) (image.Point, bool) {
	loginScreen := false
	for _, line := range lines {
		if line.Confidence < desktopOCRMinConfidence {
			continue
		}
		if isWindowsLoginBanner(line.Value) {
			loginScreen = true
			break
		}
	}
	if !loginScreen {
		return image.Point{}, false
	}
	userToken := normalizeLoginUserToken(hostUser)
	if userToken == "" {
		return image.Point{}, false
	}
	for _, line := range lines {
		if line.Confidence < desktopOCRMinConfidence {
			continue
		}
		if matchesLoginTileUser(line.Value, userToken) {
			// Windows 登录账号磁贴的图标位于用户名文字正上方，点击文字上沿偏上位置可稳妥命中磁贴。
			x := line.Bounds.Min.X + line.Bounds.Dx()/2
			y := max(0, line.Bounds.Min.Y-24)
			return clampDesktopPoint(image.Pt(x, y), width, height), true
		}
	}
	return image.Point{}, false
}

func isWindowsLoginBanner(raw string) bool {
	s := strings.ToLower(strings.TrimSpace(raw))
	if s == "" {
		return false
	}
	markers := []string{
		"windows server",
		"windows 10",
		"windows 11",
		"other user",
		"其他用户",
		"其他使用者",
		"sign-in options",
		"登录选项",
		"登入選項",
	}
	for _, m := range markers {
		if strings.Contains(s, m) {
			return true
		}
	}
	return false
}

func normalizeLoginUserToken(hostUser string) string {
	user, _ := rdpAccount(strings.TrimSpace(hostUser))
	if at := strings.IndexByte(user, '@'); at > 0 {
		user = user[:at]
	}
	return strings.ToLower(strings.TrimSpace(user))
}

func matchesLoginTileUser(raw, userToken string) bool {
	s := strings.ToLower(strings.TrimSpace(raw))
	if s == "" || userToken == "" {
		return false
	}
	if s == userToken {
		return true
	}
	if strings.HasPrefix(s, userToken+"@") || strings.HasSuffix(s, `\`+userToken) {
		return true
	}
	// 处理长用户名被省略号截断的情形（如 administrator@10CLOU...）。
	return len(userToken) >= 4 && strings.Contains(s, userToken)
}

func clampDesktopPoint(pt image.Point, width, height int) image.Point {
	if pt.X < 0 {
		pt.X = 0
	} else if pt.X >= width {
		pt.X = width - 1
	}
	if pt.Y < 0 {
		pt.Y = 0
	} else if pt.Y >= height {
		pt.Y = height - 1
	}
	return pt
}

// freshTOTPCode 获取当前周期的 6 位 TOTP 验证码；若剩余时间不足阈值，自动等待进入下一周期。
func freshTOTPCode(ctx context.Context, secret otp.Secret, nowFn func() time.Time, sleepFn func(context.Context, time.Duration) error) (string, error) {
	if nowFn == nil {
		nowFn = time.Now
	}
	if sleepFn == nil {
		sleepFn = sleepWithContext
	}
	now := nowFn()
	if secret.Kind == otp.TOTP {
		if left := secret.Remaining(now); left > 0 && left <= rdpAutoOTPMinRemaining {
			if err := sleepFn(ctx, left+250*time.Millisecond); err != nil {
				return "", err
			}
			now = nowFn()
		}
	}
	return secret.Code(now), nil
}

// loadHostOTPSecret 读取主机保存的 OTP 密钥对象（纯只读，不推进 HOTP 计数器）。
func (state *State) loadHostOTPSecret(host Host) (otp.Secret, bool) {
	if !otpProtocol(host.Protocol) {
		return otp.Secret{}, false
	}
	vaultFile := state.secrets.vault
	if vaultFile == nil || vaultFile.Len() == 0 || vaultFile.NeedsConversion() {
		return otp.Secret{}, false
	}
	value, found, err := vaultFile.Get(otpName(host))
	if err != nil || !found {
		return otp.Secret{}, false
	}
	secret, err := otp.Parse(value)
	if err != nil {
		return otp.Secret{}, false
	}
	return secret, true
}

// cancelAutoOTP 安全中止正在运行的 RDP 自动填入一次性验证码协程。
func (view *desktopView) cancelAutoOTP() {
	if view == nil {
		return
	}
	view.autoOTPMu.Lock()
	cancel := view.autoOTPCancel
	view.autoOTPCancel = nil
	view.autoOTPMu.Unlock()
	if cancel != nil {
		cancel()
	}
}

// startDesktopAutoOTP 在 RDP 会话连接成功后启动一次性后台自动填入流程。
// 仅对启用了自动填入且保存了 TOTP 密钥的 RDP 主机生效；用户手动输入、断开或超时会立即退出。
func (state *State) startDesktopAutoOTP(session *Session) {
	if session == nil || session.desk == nil || session.host.Protocol != protocolRDP || session.host.NoAutoOTP {
		return
	}
	secret, ok := state.loadHostOTPSecret(session.host)
	if !ok || secret.Kind != otp.TOTP {
		return
	}
	view := session.desk
	capturer, ok := view.session.(desktop.ScreenCapturer)
	if !ok {
		return
	}
	view.cancelAutoOTP()
	ctx, cancel := context.WithTimeout(context.Background(), rdpAutoOTPWindow)
	view.autoOTPMu.Lock()
	view.autoOTPCancel = cancel
	view.autoOTPMu.Unlock()

	hostUser := session.host.User
	nowFn := state.options.WallNow
	go func() {
		defer cancel()
		runDesktopAutoOTP(ctx, view, capturer, secret, hostUser, nowFn, sleepWithContext)
	}()
}

// runDesktopAutoOTP 轮询 RDP 首帧与登录界面，完成「点击账号磁贴 -> 填入 6 位 TOTP 并回车」。
func runDesktopAutoOTP(
	ctx context.Context,
	view *desktopView,
	capturer desktop.ScreenCapturer,
	secret otp.Secret,
	hostUser string,
	nowFn func() time.Time,
	sleepFn func(context.Context, time.Duration) error,
) {
	tileClicked := false
	for ctx.Err() == nil {
		w, h, bgra, err := capturer.CaptureScreen()
		if err != nil || w <= 0 || h <= 0 || len(bgra) != w*h*4 {
			if sleepFn(ctx, rdpAutoOTPPollInterval) != nil {
				return
			}
			continue
		}
		lines, err := desktopOCRFunc(ctx, w, h, bgra)
		if err != nil {
			// 当前平台不支持本地 OCR（如非 macOS）或已被取消时直接退出，不空转重试。
			return
		}
		plan := planDesktopAutoOTP(w, h, lines, hostUser, tileClicked)
		switch plan.kind {
		case autoOTPActionClickTile:
			tileClicked = true
			if err := sendDesktopLeftClick(ctx, view, plan.point, sleepFn); err != nil {
				return
			}
			if sleepFn(ctx, rdpAutoOTPTileSettle) != nil {
				return
			}
		case autoOTPActionFill:
			code, err := freshTOTPCode(ctx, secret, nowFn, sleepFn)
			if err != nil || code == "" {
				return
			}
			if err := sendDesktopLeftClick(ctx, view, plan.point, sleepFn); err != nil {
				return
			}
			if sleepFn(ctx, 80*time.Millisecond) != nil {
				return
			}
			if err := sendDesktopOTPCodeAndEnter(ctx, view, code, sleepFn); err != nil {
				return
			}
			return
		default:
			if sleepFn(ctx, rdpAutoOTPPollInterval) != nil {
				return
			}
		}
	}
}

func sendDesktopLeftClick(ctx context.Context, view *desktopView, pt image.Point, sleepFn func(context.Context, time.Duration) error) error {
	if ctx.Err() != nil {
		return ctx.Err()
	}
	_ = view.scheduleInput(false, func() { _ = view.session.SendPointer(pt.X, pt.Y, desktop.ButtonLeft) })
	if err := sleepFn(ctx, 30*time.Millisecond); err != nil {
		return err
	}
	_ = view.scheduleInput(false, func() { _ = view.session.SendPointer(pt.X, pt.Y, 0) })
	return nil
}

func sendDesktopOTPCodeAndEnter(ctx context.Context, view *desktopView, code string, sleepFn func(context.Context, time.Duration) error) error {
	if ctx.Err() != nil {
		return ctx.Err()
	}
	_ = view.scheduleInput(false, func() { _ = view.session.SendText(code) })
	if err := sleepFn(ctx, 60*time.Millisecond); err != nil {
		return err
	}
	_ = view.scheduleInput(false, func() {
		_ = view.session.SendKey(desktop.KeyEvent{Key: desktop.KeyEnter, Down: true})
		_ = view.session.SendKey(desktop.KeyEvent{Key: desktop.KeyEnter, Down: false})
	})
	return nil
}

// fillDesktopOTP 响应 RDP 顶栏「输入验证码」按钮，将当前 6 位验证码键入焦点框并回车。
func (state *State) fillDesktopOTP(session *Session) {
	if session == nil || session.desk == nil || session.desk.ended {
		return
	}
	view := session.desk
	// 手动触发时先取消后台自动填入，避免重复发送。
	view.cancelAutoOTP()
	code, _, _, failure := state.currentOTPCode(session.host, state.options.WallNow())
	if failure != "" {
		state.status = failure
		return
	}
	if code == "" {
		return
	}
	_ = view.scheduleInput(false, func() {
		_ = view.session.SendText(code)
		_ = view.session.SendKey(desktop.KeyEvent{Key: desktop.KeyEnter, Down: true})
		_ = view.session.SendKey(desktop.KeyEvent{Key: desktop.KeyEnter, Down: false})
	})
	state.status = state.messages.Desktop.OTPFilled
}
