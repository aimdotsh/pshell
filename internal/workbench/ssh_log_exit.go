// Copyright 2026 pshell contributors
// SPDX-License-Identifier: Apache-2.0

package workbench

import (
	"fmt"
	"log"
	"time"

	"github.com/vivaui/viva/components"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
)

const sshLogGrace = 3 * time.Second

var (
	sshExitHits     = tree.Feature("ssh-log-exit")
	hitSSHExitWait  = tree.ID(sshExitHits, "wait")
	hitSSHExitLeave = tree.ID(sshExitHits, "leave")
)

type sshLogExit struct {
	allow           func()
	deadline        time.Time
	timer           *time.Timer
	pending, failed int
	slow            bool
}

func (s *State) ClosingSSHLogs() bool { return s.sshExit != nil }

// FlushSSHLogs runs after the user has confirmed closing documents and
// windows. Leave the event loop responsive while writers flush and close.
func (s *State) FlushSSHLogs(allow func()) {
	if s.sshExit != nil {
		return
	}
	for i := range s.sessions {
		s.drainSSHOutputLog(&s.sessions[i])
	}
	x := &sshLogExit{allow: allow, deadline: time.Now().Add(sshLogGrace)}
	s.sshExit = x
	s.pollSSHLogExit(x)
}

func (s *State) pollSSHLogExit(x *sshLogExit) {
	if s.sshExit != x || x.allow == nil {
		return
	}
	x.pending, x.failed = 0, 0
	for _, writer := range s.stoppingSSHLogs {
		select {
		case <-writer.done:
			if writer.writeErr != nil {
				x.failed++
			}
		default:
			x.pending++
		}
	}
	if x.pending == 0 && x.failed == 0 {
		s.finishSSHLogExit()
		return
	}
	if !x.slow && (x.pending == 0 || !time.Now().Before(x.deadline)) {
		x.slow = true
		if s.options.Raise != nil {
			s.options.Raise()
		}
	}
	invalidate := s.options.Invalidate
	if invalidate != nil {
		invalidate()
	}
	if x.pending > 0 {
		x.timer = time.AfterFunc(100*time.Millisecond, func() {
			s.aiPostWithInvalidator(func(w *State) { w.pollSSHLogExit(x) }, invalidate)
		})
	}
}

func (s *State) finishSSHLogExit() {
	x := s.sshExit
	if x == nil || x.allow == nil {
		return
	}
	if x.timer != nil {
		x.timer.Stop()
	}
	allow := x.allow
	x.allow = nil
	s.stoppingSSHLogs = nil
	allow()
}

func (s *State) clickSSHLogExit(id gfx.ID) {
	x := s.sshExit
	if x == nil || !x.slow || x.allow == nil {
		return
	}
	if id == hitSSHExitLeave {
		s.finishSSHLogExit()
	} else if id == hitSSHExitWait && x.pending > 0 {
		x.deadline = time.Now().Add(sshLogGrace)
		x.slow = false
	}
}

func (s *State) declareSSHLogExit(c ui.C) {
	x := s.sshExit
	title := s.noteText("Finishing SSH logs", "正在保存 SSH 日志")
	detail := fmt.Sprintf(s.noteText("%d log files still writing.", "还有 %d 个日志文件正在写入。"), x.pending)
	if x.failed > 0 {
		detail += fmt.Sprintf(s.noteText(" %d log files could not be saved completely.", "有 %d 个日志文件未能完整保存。"), x.failed)
	}
	if x.slow && x.pending > 0 {
		detail += s.noteText(" Closing now may lose the last part of these logs.", "现在关闭可能丢失尚未写入的日志内容。")
	}
	height := dialogContentHeight(c.Canvas(), *c.Theme(), dialogViewport(c), 520, detail, 0)
	dialog := ui.Dialog(c, ui.DialogSpec{Title: title, Description: detail, Width: 520, Height: height, Layer: dialogLayer, Scope: dialogScope})
	if x.slow {
		dialog.Footer(func() {
			leave := components.ButtonAction{ID: hitSSHExitLeave, Label: s.noteText("Close now", "立即关闭"), Variant: components.ButtonDestructive}
			if x.pending == 0 {
				s.dialogActionFooter(c, leave)
				return
			}
			s.dialogActionFooter(c, leave, components.ButtonAction{ID: hitSSHExitWait, Label: s.noteText("Keep waiting", "继续等待"), Variant: components.ButtonDefault})
		})
	}
}

// A native forced close can skip the interactive close request. Bound the
// entire fallback, not each file, and record incomplete shutdown explicitly.
func (s *State) closeSSHLogWriters() {
	if x := s.sshExit; x != nil && x.timer != nil {
		x.timer.Stop()
	}
	writers := s.stoppingSSHLogs
	s.stoppingSSHLogs = nil
	if len(writers) == 0 {
		return
	}
	budget := time.NewTimer(sshLogGrace)
	defer budget.Stop()
	for _, w := range writers {
		select {
		case <-w.done:
			if w.writeErr != nil {
				log.Print("pshell: SSH log write failed during forced close")
			}
		case <-budget.C:
			log.Print("pshell: forced close timed out waiting for SSH logs; output may be incomplete")
			return
		}
	}
}
