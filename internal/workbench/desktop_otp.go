// Copyright 2026 pshell contributors
// SPDX-License-Identifier: Apache-2.0

package workbench

import "pshell/internal/desktop"

// fillDesktopOTP 响应 RDP 顶栏「输入验证码」按钮，将当前一次性验证码键入焦点框并回车。
func (state *State) fillDesktopOTP(session *Session) {
	if session == nil || session.desk == nil || session.desk.ended {
		return
	}
	code, _, _, failure := state.currentOTPCode(session.host, state.options.WallNow())
	if failure != "" {
		state.status = failure
		return
	}
	if code == "" {
		return
	}
	view := session.desk
	_ = view.scheduleInput(false, func() {
		_ = view.session.SendText(code)
		_ = view.session.SendKey(desktop.KeyEvent{Key: desktop.KeyEnter, Down: true})
		_ = view.session.SendKey(desktop.KeyEvent{Key: desktop.KeyEnter, Down: false})
	})
	state.status = state.messages.Desktop.OTPFilled
}
