// Copyright 2026 pshell contributors
// SPDX-License-Identifier: Apache-2.0

package workbench

import (
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/vivaui/viva/gfx"

	"pshell/internal/desktop"
	"pshell/internal/otp"
	"pshell/internal/vault"
)

type fakeOTPDesktop struct {
	capturableDesktop
	mu      sync.Mutex
	texts   []string
	keys    []desktop.KeyEvent
	textErr error
	failKey int
	onText  func()
}

func (d *fakeOTPDesktop) SendText(text string) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.texts = append(d.texts, text)
	if d.onText != nil {
		d.onText()
	}
	return d.textErr
}

func (d *fakeOTPDesktop) SendKey(event desktop.KeyEvent) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.keys = append(d.keys, event)
	if len(d.keys) == d.failKey {
		return errors.New("key failed")
	}
	return nil
}

func desktopOTPFixture(t *testing.T) (*State, *Session, *fakeOTPDesktop) {
	t.Helper()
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

	state.options.WallNow = func() time.Time { return time.Unix(50, 0) }
	remote := &fakeOTPDesktop{capturableDesktop: *newCapturableDesktop(1024, 768)}
	state.sessions = append(state.sessions, Session{ID: 41, HostID: host.ID, host: host, desk: newDesktopView(remote, false), term: newTerminal(80, 24)})
	session := &state.sessions[len(state.sessions)-1]
	state.activeSessionID, state.activeSection = session.ID, sectionTerminal
	return state, session, remote
}

func TestDesktopFillOTPButton(t *testing.T) {
	state, session, remote := desktopOTPFixture(t)

	state.fillDesktopOTP(session)
	remote.mu.Lock()
	defer remote.mu.Unlock()
	if len(remote.texts) != 1 || remote.texts[0] != testOTPCode {
		t.Fatalf("fillDesktopOTP sent %v, want [%q]", remote.texts, testOTPCode)
	}
	if len(remote.keys) != 2 || remote.keys[0].Key != desktop.KeyEnter || !remote.keys[0].Down || remote.keys[1].Down {
		t.Fatalf("fillDesktopOTP keys = %+v, want Enter press+release", remote.keys)
	}
	if state.status != state.messages.Desktop.OTPFilled {
		t.Fatalf("status = %q, want %q", state.status, state.messages.Desktop.OTPFilled)
	}
}

type otpTestQueue struct {
	err  error
	jobs []func()
}

func (q *otpTestQueue) ScheduleInput(_ bool, send func()) error {
	if q.err != nil {
		return q.err
	}
	q.jobs = append(q.jobs, send)
	return nil
}

func TestDesktopFillOTPFailures(t *testing.T) {
	for _, name := range []string{"queue", "text", "down", "up"} {
		t.Run(name, func(t *testing.T) {
			s, session, remote := desktopOTPFixture(t)
			m := s.messages.Desktop
			want, keys, texts := m.OTPEnterFailed, 0, 1
			switch name {
			case "queue":
				session.desk.inputScheduler = &otpTestQueue{err: errors.New("busy")}
				want, texts = m.OTPQueueFailed, 0
			case "text":
				remote.textErr = errors.New("input failed: " + testOTPCode)
				want = m.OTPTextFailed
			case "down":
				remote.failKey, keys = 1, 1
			case "up":
				remote.failKey, keys = 2, 2
			}
			s.fillDesktopOTP(session)
			if session.desk.otpFill != nil || s.status != want || len(remote.keys) != keys || len(remote.texts) != texts {
				t.Fatalf("status %q, keys %d, text writes %d", s.status, len(remote.keys), len(remote.texts))
			}
		})
	}
}

func TestDesktopFillOTPAsyncAndDoubleClick(t *testing.T) {
	s, session, remote := desktopOTPFixture(t)
	q := &otpTestQueue{}
	session.desk.inputScheduler = q
	var elapsed time.Duration
	s.options.Now = func() time.Duration { return elapsed }
	s.fillDesktopOTP(session)
	s.fillDesktopOTP(session)
	if s.desktopStripLeft(session.desk, session) != s.messages.Desktop.OTPSending || s.status == s.messages.Desktop.OTPFilled || len(q.jobs) != 1 {
		t.Fatal("declared success early or queued twice")
	}
	done := make(chan struct{})
	go func() { defer close(done); q.jobs[0]() }()
	<-done
	s.drainAI()
	if s.status != s.messages.Desktop.OTPFilled || len(remote.texts) != 1 || len(remote.keys) != 2 {
		t.Fatal("missing completion")
	}
	s.fillDesktopOTP(session)
	if len(q.jobs) != 1 {
		t.Fatal("quick second click queued another code")
	}
	elapsed += desktopOTPDebounce
	s.fillDesktopOTP(session)
	if len(q.jobs) != 2 {
		t.Fatal("explicit retry blocked")
	}
	remote.textErr = errors.New("send failed")
	q.jobs[1]()
	s.drainAI()
	if s.status != s.messages.Desktop.OTPTextFailed || len(remote.keys) != 2 {
		t.Fatal("async text failure still pressed Enter")
	}
}

func TestDesktopFillOTPWaitsForNextPeriod(t *testing.T) {
	s, session, remote := desktopOTPFixture(t)
	now := time.Unix(59, 990000000)
	s.options.WallNow = func() time.Time { return now }
	posted := make(chan func(), 4)
	s.SetPost(func(fn func()) { posted <- fn })
	s.fillDesktopOTP(session)
	s.fillDesktopOTP(session)
	if len(remote.texts) != 0 || session.desk.otpFill == nil || s.desktopStripLeft(session.desk, session) != s.messages.Desktop.OTPWaiting {
		t.Fatal("near-expiry code sent")
	}
	now = time.Unix(60, 0)
	select {
	case fn := <-posted:
		fn()
	case <-time.After(3 * time.Second):
		t.Fatal("missing rollover callback")
	}
	secret, _ := otp.Parse(testOTPSeed)
	if len(remote.texts) != 1 || remote.texts[0] != secret.Code(now) || len(remote.keys) != 2 || session.desk.otpFill != nil {
		t.Fatal("new code and Enter must be sent exactly once")
	}
}

func TestDesktopFillOTPWaitCancelled(t *testing.T) {
	for _, name := range []string{"switch", "release", "late", "secret removed", "minimize", "disconnect"} {
		t.Run(name, func(t *testing.T) {
			s, session, remote := desktopOTPFixture(t)
			now := time.Unix(58, 0)
			s.options.WallNow = func() time.Time { return now }
			s.fillDesktopOTP(session)
			view := session.desk
			fill := view.otpFill
			if fill == nil || fill.timer == nil {
				t.Fatal("missing timer")
			}
			fill.timer.Stop()
			next := time.Unix(60, 0)
			now = next
			switch name {
			case "switch":
				s.setActiveSession(0)
				s.setActiveSession(session.ID)
			case "release":
				view.releaseInput()
			case "late":
				now = next.Add(5 * time.Second)
			case "minimize":
				s.winChrome.minimized = true
			case "disconnect":
				s.endDesktop(session)
			case "secret removed":
				if err := s.secrets.vault.Apply([]vault.Change{{Name: otpName(session.host), Delete: true}}); err != nil {
					t.Fatal(err)
				}
			}
			s.resumeDesktopOTP(session.ID, view, fill, next)
			if len(remote.texts) != 0 || len(remote.keys) != 0 || view.otpFill != nil {
				t.Fatal("stale waiting request survived")
			}
		})
	}
}

func TestDesktopFillOTPStaleQueue(t *testing.T) {
	for _, cancel := range []bool{true, false} {
		s, session, remote := desktopOTPFixture(t)
		now := time.Unix(50, 0)
		s.options.WallNow = func() time.Time { return now }
		q := &otpTestQueue{}
		session.desk.inputScheduler = q
		s.fillDesktopOTP(session)
		if cancel {
			session.desk.releaseInput()
		} else {
			now = time.Unix(60, 0)
		}
		q.jobs[0]()
		s.drainAI()
		if len(remote.texts) != 0 || len(remote.keys) != 0 || session.desk.otpFill != nil || s.status == s.messages.Desktop.OTPFilled {
			t.Fatal("stale queued request was sent")
		}
	}
}

func TestDesktopFillOTPExpiredDuringSend(t *testing.T) {
	s, session, remote := desktopOTPFixture(t)
	now := time.Unix(55, 0)
	s.options.WallNow = func() time.Time { return now }
	remote.onText = func() { now = time.Unix(60, 0) }
	s.fillDesktopOTP(session)
	if len(remote.texts) != 1 || len(remote.keys) != 0 || s.status != s.messages.Desktop.OTPEnterFailed {
		t.Fatal("sent Enter after the code expired while typing")
	}
}

func TestDesktopFillOTPNoWaitForHOTP(t *testing.T) {
	s, session, remote := desktopOTPFixture(t)
	if err := s.secrets.vault.Apply([]vault.Change{{Name: otpName(session.host), Value: "otpauth://hotp/test?secret=" + testOTPSeed + "&counter=1"}}); err != nil {
		t.Fatal(err)
	}
	s.options.WallNow = func() time.Time { return time.Unix(59, 0) }
	s.fillDesktopOTP(session)
	if len(remote.texts) != 1 || remote.texts[0] != testOTPCode || len(remote.keys) != 2 || session.desk.otpFill != nil {
		t.Fatal("counter-based code should be sent immediately")
	}
}

func TestDesktopFillOTPCompactToolbar(t *testing.T) {
	state, session := fileDesktopState(t, newCapturableDesktop(1024, 768), false, Options{})
	session.host.CatalogID = "rdp-otp-host"
	if err := state.secrets.vault.Set(otpName(session.host), testOTPSeed); err != nil {
		t.Fatal(err)
	}
	waitOTPIndex(t, state)
	paint := func(width float32) (gfx.Hit, bool) {
		var canvas gfx.Canvas
		canvas.BeginFrame()
		state.Paint(&canvas, gfx.Size{Width: width, Height: 700})
		canvas.EndFrame()
		return hitByID(&canvas, hitDesktopFillOTP)
	}
	for _, width := range []float32{320, 420, 600, 759, 760, 1024} {
		hit, ok := paint(width)
		if !ok || hit.Disabled || hit.Bounds.Width <= 0 || hit.Bounds.X < 0 || hit.Bounds.X+hit.Bounds.Width > width || hit.Label != state.messages.Desktop.FillOTP {
			t.Errorf("width %g: OTP available=%t bounds=%+v label=%q", width, ok, hit.Bounds, hit.Label)
		}
	}
	session.desk.otpFill = &desktopOTPFill{}
	if hit, ok := paint(600); ok && !hit.Disabled {
		t.Error("enabled OTP during a send")
	}
	session.desk.otpFill = nil
	session.desk.ended = true
	if hit, ok := paint(600); ok && !hit.Disabled {
		t.Error("enabled OTP after disconnect")
	}
	session.desk.ended = false
	session.host.Protocol = protocolVNC
	if _, ok := paint(600); ok {
		t.Error("offered OTP in VNC")
	}
	session.host.Protocol = protocolRDP
	if err := state.secrets.vault.Delete(otpName(session.host)); err != nil {
		t.Fatal(err)
	}
	waitOTPIndex(t, state)
	if _, ok := paint(600); ok {
		t.Error("offered OTP after deleting seed")
	}
}
