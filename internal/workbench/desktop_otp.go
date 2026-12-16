// Copyright 2026 pshell contributors
// SPDX-License-Identifier: Apache-2.0

package workbench

import (
	"sync/atomic"
	"time"

	"pshell/internal/desktop"
)

const (
	desktopOTPDebounce = 700 * time.Millisecond
	desktopOTPMaxDelay = 2 * time.Second
)

// Only the input worker reads cancelled off the window thread. No secret or
// digits are kept in the view while waiting for a new period.
type desktopOTPFill struct {
	timer     *time.Timer
	cancelled atomic.Bool
}

func (view *desktopView) cancelOTPFill() {
	if fill := view.otpFill; fill != nil {
		fill.cancelled.Store(true)
		if fill.timer != nil {
			fill.timer.Stop()
		}
		view.otpFill = nil
	}
}

// fillDesktopOTP is invoked only by an explicit toolbar click.
func (state *State) fillDesktopOTP(session *Session) {
	if session == nil || session.host.Protocol != protocolRDP || session.desk == nil {
		return
	}
	view := session.desk
	if view.ended || !view.active || view.otpFill != nil || state.options.Now() < view.otpRetryAt {
		return
	}
	view.otpFill = &desktopOTPFill{}
	state.prepareDesktopOTP(session, true)
}

func (state *State) prepareDesktopOTP(session *Session, allowWait bool) {
	view := session.desk
	fill := view.otpFill
	secret, failure := state.savedOTPSecret(session.host)
	if failure != "" {
		state.finishDesktopOTP(view, fill, failure)
		return
	}
	now := state.options.WallNow()
	left := secret.Remaining(now)
	// Bound the wait even for unusually short TOTP periods. HOTP never waits.
	guard := min(desktopOTPMaxDelay, time.Duration(secret.Period)*time.Second/4)
	if left > 0 && left <= guard {
		if !allowWait {
			state.finishDesktopOTP(view, fill, state.messages.Desktop.OTPExpired)
			return
		}
		id, next := session.ID, now.Add(left)
		fill.timer = time.AfterFunc(left, func() {
			state.aiPost(func(s *State) { s.resumeDesktopOTP(id, view, fill, next) })
		})
		return
	}
	var expires time.Time
	if left > 0 {
		expires = now.Add(left)
	}
	state.queueDesktopOTP(view, fill, secret.Code(now), expires)
}

func (state *State) resumeDesktopOTP(id uint32, view *desktopView, fill *desktopOTPFill, next time.Time) {
	if view.otpFill != fill {
		return
	}
	fill.timer = nil
	session, ok := state.sessionByIDPointer(id)
	if !ok || session.desk != view || state.activeSessionID != id || view.ended || !view.active ||
		state.activeSection != sectionTerminal || state.modal != modalNone || state.winChrome.minimized ||
		(state.windowVisible != nil && !state.windowVisible()) {
		view.cancelOTPFill()
		return
	}
	if delay := state.options.WallNow().Sub(next); delay < 0 || delay > desktopOTPMaxDelay {
		state.finishDesktopOTP(view, fill, state.messages.Desktop.OTPExpired)
		return
	}
	state.prepareDesktopOTP(session, false)
}

func (state *State) queueDesktopOTP(view *desktopView, fill *desktopOTPFill, code string, expires time.Time) {
	m := state.messages.Desktop
	wallNow := state.options.WallNow
	queued := time.Now()
	expired := func() bool {
		return time.Since(queued) > desktopOTPMaxDelay || (!expires.IsZero() && !wallNow().Before(expires))
	}
	send := func() string {
		if fill.cancelled.Load() {
			return ""
		}
		if expired() {
			return m.OTPExpired
		}
		if err := view.session.SendText(code); err != nil {
			return m.OTPTextFailed
		}
		// A slow transport may finish typing after focus or validity changed.
		// Once Enter goes down, always try to release it.
		if fill.cancelled.Load() || expired() {
			return m.OTPEnterFailed
		}
		if err := view.session.SendKey(desktop.KeyEvent{Key: desktop.KeyEnter, Down: true}); err != nil {
			return m.OTPEnterFailed
		}
		if err := view.session.SendKey(desktop.KeyEvent{Key: desktop.KeyEnter, Down: false}); err != nil {
			return m.OTPEnterFailed
		}
		return ""
	}
	if view.inputScheduler == nil {
		state.finishDesktopOTP(view, fill, send())
		return
	}
	err := view.scheduleInput(false, func() {
		failure := send()
		state.aiPost(func(s *State) { s.finishDesktopOTP(view, fill, failure) })
	})
	if err != nil {
		state.finishDesktopOTP(view, fill, m.OTPQueueFailed)
	}
}

func (state *State) finishDesktopOTP(view *desktopView, fill *desktopOTPFill, failure string) {
	if view.otpFill != fill {
		return
	}
	view.otpFill = nil
	view.otpRetryAt = state.options.Now() + desktopOTPDebounce
	if failure != "" {
		// Backend errors may contain sensitive input. Report only the step.
		state.showActionError(state.messages.Desktop.FillOTP, failure)
		return
	}
	state.status = state.messages.Desktop.OTPFilled
}
