// Copyright 2026 pshell contributors
// SPDX-License-Identifier: Apache-2.0

package workbench

import (
	"context"
	"image"
	"sync"
	"testing"
	"time"

	"pshell/internal/desktop"
	"pshell/internal/desktop/ocr"
	"pshell/internal/otp"
	"pshell/internal/vault"
)

func TestPlanDesktopAutoOTP(t *testing.T) {
	t.Run("stage1_clicks_login_tile_once", func(t *testing.T) {
		lines := []ocr.Text{
			{Value: "administrator@10CLOU...", Bounds: image.Rect(480, 420, 620, 440), Confidence: 0.96},
			{Value: "Windows Server 2012 R2", Bounds: image.Rect(460, 740, 660, 765), Confidence: 0.98},
		}
		plan := planDesktopAutoOTP(1280, 800, lines, `10CLOUDW\administrator`, false)
		if plan.kind != autoOTPActionClickTile {
			t.Fatalf("got kind %v, want autoOTPActionClickTile", plan.kind)
		}
		if plan.point.X != 550 || plan.point.Y != 396 {
			t.Fatalf("got tile click point %v, want (550,396)", plan.point)
		}
		// 已经点击过磁贴后，不得在同一页面反复重复点击。
		second := planDesktopAutoOTP(1280, 800, lines, `10CLOUDW\administrator`, true)
		if second.kind != autoOTPActionNone {
			t.Fatalf("expected no repeated tile click, got %v", second.kind)
		}
	})

	t.Run("stage2_prefers_lower_input_box", func(t *testing.T) {
		lines := []ocr.Text{
			{Value: "administrator@10CLOUDW", Bounds: image.Rect(520, 340, 760, 368), Confidence: 0.97},
			{Value: "One-time password", Bounds: image.Rect(520, 385, 650, 405), Confidence: 0.96},
			{Value: "One-time password", Bounds: image.Rect(525, 418, 665, 442), Confidence: 0.95},
		}
		plan := planDesktopAutoOTP(1280, 800, lines, "administrator", true)
		if plan.kind != autoOTPActionFill {
			t.Fatalf("got kind %v, want autoOTPActionFill", plan.kind)
		}
		if plan.point.Y != 430 {
			t.Fatalf("expected click inside lower input placeholder (y=430), got %v", plan.point)
		}
	})

	t.Run("normal_desktop_never_triggers", func(t *testing.T) {
		lines := []ocr.Text{
			{Value: "administrator", Bounds: image.Rect(100, 100, 200, 120), Confidence: 0.95},
			{Value: "File", Bounds: image.Rect(20, 20, 50, 40), Confidence: 0.95},
			{Value: "Edit", Bounds: image.Rect(60, 20, 90, 40), Confidence: 0.95},
		}
		plan := planDesktopAutoOTP(1280, 800, lines, "administrator", false)
		if plan.kind != autoOTPActionNone {
			t.Fatalf("ordinary desktop should not trigger auto-OTP, got %v", plan.kind)
		}
	})

	t.Run("chinese_otp_prompt_matches", func(t *testing.T) {
		lines := []ocr.Text{
			{Value: "请输入动态口令：", Bounds: image.Rect(400, 300, 540, 324), Confidence: 0.92},
		}
		plan := planDesktopAutoOTP(1280, 800, lines, "admin", false)
		if plan.kind != autoOTPActionFill {
			t.Fatalf("got kind %v, want autoOTPActionFill", plan.kind)
		}
		if plan.point.Y != 348 {
			t.Fatalf("expected click below colon label (y=348), got %v", plan.point)
		}
	})
}

func TestFreshTOTPCodeWaitsWhenExpiring(t *testing.T) {
	secret, err := otp.Parse("JBSWY3DPEHPK3PXP")
	if err != nil {
		t.Fatalf("otp.Parse: %v", err)
	}
	// 距离 30 秒周期结束仅剩 1 秒。
	cur := time.Unix(29, 0)
	slept := time.Duration(0)
	nowFn := func() time.Time { return cur }
	sleepFn := func(_ context.Context, d time.Duration) error {
		slept += d
		cur = cur.Add(d)
		return nil
	}
	code, err := freshTOTPCode(context.Background(), secret, nowFn, sleepFn)
	if err != nil {
		t.Fatalf("freshTOTPCode: %v", err)
	}
	if slept <= time.Second {
		t.Fatalf("expected wait across boundary, slept %v", slept)
	}
	want := secret.Code(time.Unix(30, 0))
	if code != want {
		t.Fatalf("got code %q, want next-period code %q", code, want)
	}
}

type fakeAutoOTPDesktop struct {
	capturableDesktop
	mu       sync.Mutex
	pointers []desktop.Buttons
	texts    []string
	keys     []desktop.KeyEvent
}

func (d *fakeAutoOTPDesktop) SendPointer(_ int, _ int, buttons desktop.Buttons) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.pointers = append(d.pointers, buttons)
	return nil
}

func (d *fakeAutoOTPDesktop) SendText(text string) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.texts = append(d.texts, text)
	return nil
}

func (d *fakeAutoOTPDesktop) SendKey(event desktop.KeyEvent) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.keys = append(d.keys, event)
	return nil
}

func TestRunDesktopAutoOTPTwoStageFlow(t *testing.T) {
	secret, err := otp.Parse("JBSWY3DPEHPK3PXP")
	if err != nil {
		t.Fatalf("otp.Parse: %v", err)
	}
	remote := &fakeAutoOTPDesktop{capturableDesktop: *newCapturableDesktop(1280, 800)}
	view := newDesktopView(remote, false)
	defer view.close()

	origOCR := desktopOCRFunc
	defer func() { desktopOCRFunc = origOCR }()

	calls := 0
	desktopOCRFunc = func(_ context.Context, _ int, _ int, _ []byte) ([]ocr.Text, error) {
		calls++
		if calls == 1 {
			return []ocr.Text{
				{Value: "administrator@10CLOU...", Bounds: image.Rect(480, 420, 620, 440), Confidence: 0.96},
				{Value: "Windows Server 2012 R2", Bounds: image.Rect(460, 740, 660, 765), Confidence: 0.98},
			}, nil
		}
		return []ocr.Text{
			{Value: "One-time password", Bounds: image.Rect(520, 385, 650, 405), Confidence: 0.96},
			{Value: "One-time password", Bounds: image.Rect(525, 418, 665, 442), Confidence: 0.95},
		}, nil
	}

	fixedNow := time.Unix(10, 0)
	runDesktopAutoOTP(
		context.Background(),
		view,
		remote,
		secret,
		"administrator",
		func() time.Time { return fixedNow },
		func(ctx context.Context, _ time.Duration) error { return ctx.Err() },
	)

	remote.mu.Lock()
	defer remote.mu.Unlock()
	if len(remote.pointers) != 4 {
		t.Fatalf("expected 2 left clicks (4 pointer events), got %d", len(remote.pointers))
	}
	wantCode := secret.Code(fixedNow)
	if len(remote.texts) != 1 || remote.texts[0] != wantCode {
		t.Fatalf("got typed texts %v, want [%q]", remote.texts, wantCode)
	}
	if len(remote.keys) != 2 || remote.keys[0].Key != desktop.KeyEnter || !remote.keys[0].Down || remote.keys[1].Down {
		t.Fatalf("expected Enter down+up, got %+v", remote.keys)
	}
}

func TestRDPAutoOTPCheckboxDefaultAndFillButton(t *testing.T) {
	state, _ := otpState(t)

	host := Host{
		ID:        99,
		CatalogID: "rdp-otp-host",
		Label:     "bjcg",
		Protocol:  protocolRDP,
		Address:   "10.0.0.10",
		Port:      3389,
		User:      "administrator",
	}
	secret, err := otp.Parse(testOTPSeed)
	if err != nil {
		t.Fatalf("otp.Parse: %v", err)
	}
	if err := state.secrets.vault.Apply([]vault.Change{{Name: otpName(host), Value: secret.String()}}); err != nil {
		t.Fatalf("vault.Apply: %v", err)
	}

	// 验证默认开启（NoAutoOTP == false），且往返持久化正确。
	if host.NoAutoOTP {
		t.Fatalf("expected NoAutoOTP to default to false")
	}
	saved := host.transport()
	if saved.NoAutoOTP {
		t.Fatalf("default saved transport should omit no_auto_otp")
	}
	host.NoAutoOTP = true
	savedOff := host.transport()
	if !savedOff.NoAutoOTP {
		t.Fatalf("expected saved transport to record NoAutoOTP=true")
	}
	var restored Host
	restored.applyTransport(savedOff)
	if !restored.NoAutoOTP {
		t.Fatalf("expected restored host to preserve NoAutoOTP=true")
	}

	// 验证编辑表单中 RDP 主机默认勾选「连接后自动填入一次性验证码」，点击后可关闭。
	state.hosts = append(state.hosts, Host{
		ID:        100,
		CatalogID: "rdp-otp-form",
		Label:     "rdp-form",
		Protocol:  protocolRDP,
		Address:   "10.0.0.11",
		Port:      3389,
		User:      "administrator",
	})
	state.selectedHostID = 100
	state.hostSelections = nil
	state.openEditHost()
	if state.editor.noAutoOTP {
		t.Fatalf("expected edit dialog auto-OTP checkbox checked by default")
	}
	state.Click(hitDialogAutoOTP)
	if !state.editor.noAutoOTP {
		t.Fatalf("expected clicking hitDialogAutoOTP to disable auto-OTP")
	}

	// 验证顶栏一键填入验证码按钮会立即发送当前 6 位码并按回车。
	fixedNow := time.Unix(59, 0)
	state.options.WallNow = func() time.Time { return fixedNow }
	remote := &fakeAutoOTPDesktop{capturableDesktop: *newCapturableDesktop(1024, 768)}
	session := &Session{ID: 7, HostID: host.ID, host: host, desk: newDesktopView(remote, false)}
	defer session.desk.close()

	state.fillDesktopOTP(session)
	remote.mu.Lock()
	defer remote.mu.Unlock()
	if len(remote.texts) != 1 || remote.texts[0] != testOTPCode {
		t.Fatalf("fillDesktopOTP sent %v, want [%q]", remote.texts, testOTPCode)
	}
	if len(remote.keys) != 2 || remote.keys[0].Key != desktop.KeyEnter {
		t.Fatalf("fillDesktopOTP keys = %+v, want Enter press+release", remote.keys)
	}
	if state.status != state.messages.Desktop.OTPFilled {
		t.Fatalf("status = %q, want %q", state.status, state.messages.Desktop.OTPFilled)
	}
}
