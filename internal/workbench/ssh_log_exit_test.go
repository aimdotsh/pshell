// Copyright 2026 pshell contributors
// SPDX-License-Identifier: Apache-2.0

package workbench

import (
	"errors"
	"github.com/vivaui/viva/gfx"
	"testing"
	"time"
)

func TestSSHLogExitWaitOrLeave(t *testing.T) {
	for _, leave := range []bool{true, false} {
		writer := &sshOutputLog{done: make(chan struct{})}
		s := &State{stoppingSSHLogs: []*sshOutputLog{writer}}
		calls := 0
		s.FlushSSHLogs(func() { calls++ })
		x := s.sshExit
		x.timer.Stop()
		if calls != 0 || x.pending != 1 || x.slow {
			t.Fatal("did not enter pending state")
		}
		s.clickSSHLogExit(hitSSHExitLeave)
		if calls != 0 {
			t.Fatal("premature exit")
		}
		x.deadline = time.Time{}
		s.pollSSHLogExit(x)
		x.timer.Stop()
		if !x.slow {
			t.Fatal("missing timeout choice")
		}
		if leave {
			s.clickSSHLogExit(hitSSHExitLeave)
		} else {
			s.clickSSHLogExit(hitSSHExitWait)
			if x.slow || calls != 0 {
				t.Fatal("wait did not extend deadline")
			}
			close(writer.done)
			s.pollSSHLogExit(x)
		}
		s.clickSSHLogExit(hitSSHExitLeave)
		s.pollSSHLogExit(x)
		if calls != 1 || len(s.stoppingSSHLogs) != 0 {
			t.Fatal("exit did not finish exactly once")
		}
	}
}
func TestSSHLogExitReportsFailedWrite(t *testing.T) {
	writer := &sshOutputLog{done: make(chan struct{}), writeErr: errors.New("test write failed")}
	close(writer.done)
	s := &State{stoppingSSHLogs: []*sshOutputLog{writer}}
	closed := false
	s.FlushSSHLogs(func() { closed = true })
	if closed || s.sshExit.failed != 1 || !s.sshExit.slow {
		t.Fatal("write failure hidden")
	}
	s.clickSSHLogExit(hitSSHExitLeave)
	if !closed {
		t.Fatal("confirmation did not close")
	}
}

func TestSSHLogExitActionsVisibleWhenLocked(t *testing.T) {
	s := newTestState(t, testOptions(t))
	s.appProtection.locked.Store(true)
	defer s.appProtection.locked.Store(false)
	s.sshExit = &sshLogExit{slow: true, pending: 1, allow: func() {}}
	var canvas gfx.Canvas
	s.Paint(&canvas, hostChoicePaint)
	for _, id := range []gfx.ID{hitSSHExitWait, hitSSHExitLeave} {
		if _, ok := hitByID(&canvas, id); !ok {
			t.Fatal("missing exit action", id)
		}
	}
}
