// Modified for pshell in 2026 under the Apache License, Version 2.0.

package rdp

import (
	"errors"
	"sync"

	"pshell/internal/desktop"
	rdpcore "pshell/internal/rdpcore"
)

const maxQueuedInput = 256

var errInputBacklog = errors.New("rdp: input stalled while writing to the remote connection")

type inputJob struct {
	move bool
	send func()
}

type inputQueue struct {
	mu              sync.Mutex
	jobs            []inputJob
	running, failed bool
}

var _ desktop.InputScheduler = (*Session)(nil)

// ScheduleInput runs window input on an ordered worker so a slow transport
// cannot block paint or the event loop. Direct calls from the background keep
// the synchronous Session API and can use a queued barrier before sending.
func (session *Session) ScheduleInput(move bool, send func()) error {
	queue := &session.input
	queue.mu.Lock()
	defer queue.mu.Unlock()
	select {
	case <-session.done:
		return rdpcore.ErrNotConnected
	default:
	}
	if queue.failed {
		return errInputBacklog
	}
	job := inputJob{move: move, send: send}
	if last := len(queue.jobs) - 1; move && last >= 0 && queue.jobs[last].move {
		queue.jobs[last] = job
		return nil
	}
	if len(queue.jobs) == maxQueuedInput {
		if move {
			return nil
		}
		// An interrupted key or button sequence can leave remote input held.
		// End the stalled connection instead of continuing a partial sequence.
		queue.failed = true
		queue.jobs = nil
		go session.finish(errInputBacklog)
		return errInputBacklog
	}
	queue.jobs = append(queue.jobs, job)
	if !queue.running {
		queue.running = true
		go session.drainInput()
	}
	return nil
}

func (session *Session) drainInput() {
	queue := &session.input
	for {
		queue.mu.Lock()
		select {
		case <-session.done:
			queue.jobs = nil
		default:
		}
		if len(queue.jobs) == 0 {
			queue.running = false
			queue.mu.Unlock()
			return
		}
		job := queue.jobs[0]
		copy(queue.jobs, queue.jobs[1:])
		queue.jobs[len(queue.jobs)-1] = inputJob{}
		queue.jobs = queue.jobs[:len(queue.jobs)-1]
		queue.mu.Unlock()
		job.send()
	}
}
