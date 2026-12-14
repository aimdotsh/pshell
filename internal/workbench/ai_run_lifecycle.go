// Modified for pshell in 2026 under the Apache License, Version 2.0.

package workbench

import (
	"context"
	"errors"
	"slices"
	"strings"
	"time"

	"pshell/internal/ai/gate"
	"pshell/internal/ai/llm"
)

// aiRun is one model leg in flight. An Ask escalation and its retry share
// request-level statistics across two legs.
type aiRun struct {
	stats      aiRunStats
	usageBase  llm.Usage
	target     gate.SessionInfo
	extras     []gate.SessionInfo
	references []gate.SessionInfo // the connections this request may act on, default excluded
	targetKey  string
	cancel     context.CancelFunc
	// backend is the run's own tool backend. The watchdog closes it when the
	// transport never returns, so a stop that gives up on the request also
	// releases the SFTP connections it opened instead of keeping them until the
	// process exits.
	backend    *aiBackend
	providerID string
	// attachments are what the question in flight was sent with, to be saved
	// with it.
	attachments        []aiAttachmentRef
	attachmentQuestion string // original user text, before any attachment was appended
	// open is the item that streamed text is appended to, or -1.
	open int
	// text accumulates the open item's streamed text. A builder (rather than
	// +=) keeps a long answer linear: item.text is a zero-copy view of the
	// builder's buffer and stays valid across later appends.
	text *strings.Builder
	// stopTimer bounds the wait after a stop: if the transport never answers the
	// cancel, the run is finished locally so the assistant cannot sit on
	// "Stopping..." forever. Nil until the user stops.
	stopTimer *time.Timer
	// steers hands interjections to the agent; steerable says the run's
	// provider takes them (a native agent loop in Agent mode).
	steers           aiSteers
	steerable        bool
	savingHistory    bool
	deferredApproval *bool
	// scope is the conversation's approval scope as the run's gate reads it;
	// picking another scope while the run goes moves it for the next action.
	scope *gate.Scope
}

// aiStopGrace is how long a stop waits for the transport to return before the
// run is finished locally. A well-behaved stream aborts well within it.
const aiStopGrace = 5 * time.Second

// aiCancelRun cancels a run and bounds the wait with the stop watchdog, so
// every way a run can be cancelled — the Stop button or the target going away —
// finishes locally if the transport never answers.
func (state *State) aiCancelRun(run *aiRun) {
	if run == nil || state.ai.run != run || run.savingHistory {
		return
	}
	run.stats.phase = aiRunStopping
	run.cancel()
	run.backend.releaseDesktops()
	if run.stopTimer != nil {
		return // already stopping: one watchdog per run
	}
	grace := state.ai.stopGrace
	if grace <= 0 {
		grace = aiStopGrace
	}
	run.stopTimer = time.AfterFunc(grace, func() {
		state.aiPost(func(s *State) { s.aiStopExpired(run) })
	})
}

func (state *State) aiStop() {
	state.aiCancelRun(state.ai.run)
}

// aiStopExpired ends a run whose cancellation never came back. Without it a
// transport that ignores the context (or a provider that never returns) leaves
// the assistant stuck on "Stopping..." forever. Finishing reuses the normal
// end-of-run bookkeeping; the late result, if it ever arrives, is ignored
// because ai.run is no longer this run.
func (state *State) aiStopExpired(run *aiRun) {
	if state.ai.run != run || run.savingHistory {
		return
	}
	// The request's goroutine may never return, so its deferred closeAll never
	// runs either. Release what the abandoned request opened here; closeAll is
	// idempotent, so a goroutine that does return later closes nothing twice.
	if run.backend != nil {
		run.backend.closeAll()
	}
	state.aiFinished(run, nil, context.Canceled)
}

// aiFinished ends a request: the messages it made join the history and, if the
// user keeps history, the database.
func (state *State) aiFinished(run *aiRun, messages []llm.Message, err error) {
	if state.ai.run != run || run.savingHistory {
		return
	}
	run.backend.releaseDesktops()
	if run.stopTimer != nil {
		run.stopTimer.Stop()
	}
	run.stats.duration = max(state.now()-run.stats.startedAt, 0)
	// Only the original question and attachment names belong to history.
	// Keep the full input privately while Ask waits for its one possible retry.
	if len(run.attachments) > 0 {
		for i, m := range messages {
			if m.Role != llm.RoleUser {
				continue
			}
			if err == nil && slices.ContainsFunc(state.ai.approvals, func(a *aiApproval) bool { return a.escalation }) {
				state.ai.pendingAttachment = &m
			}
			messages[i].Text = run.attachmentQuestion
			messages[i].Images = nil
			break
		}
	}
	// Desktop approval applies to the recipient of this run. Retain only the
	// text of tool results before they join history or the save starts.
	for index := range messages {
		if messages[index].Role == llm.RoleTool {
			messages[index].Images = nil
		}
	}
	complete := func(s *State) { s.aiCompleteRun(run, messages, err) }
	if state.aiPersist(messages, run.target, run.extras, run.targetKey, run.attachments, complete) {
		run.savingHistory = true
		run.steerable = false
		run.stats.phase = aiRunSaving
		return
	}
	complete(state)
}

func (state *State) aiCompleteRun(run *aiRun, messages []llm.Message, err error) {
	ai := &state.ai
	if ai.run != run {
		return
	}
	// Messages still waiting never reached the model; they are settled after
	// this run's own messages are in the history.
	pending := state.aiTakePending()
	run.stats.usageIncomplete = run.stats.usageIncomplete || err != nil
	pendingApproval := false
	switch {
	case errors.Is(err, context.Canceled):
		run.stats.phase = aiRunStopped
	case err != nil:
		run.stats.phase = aiRunFailed
	default:
		run.stats.phase = aiRunCompleted
		for _, approval := range ai.approvals {
			if approval.escalation {
				run.stats.phase = aiRunNeedsApproval
				pendingApproval = true
				break
			}
		}
	}
	stats := run.stats
	if pendingApproval {
		ai.pendingRun = &stats
		ai.lastRun = ai.pendingRun
	} else {
		state.aiRecordFinishedRun(&stats)
		if err == nil {
			ai.resumeHint = ""
		}
	}
	ai.run = nil
	run.cancel()
	if err != nil {
		for index := range ai.items {
			item := &ai.items[index]
			if item.kind == aiTool && (item.status == aiToolRunning || item.status == aiToolWaiting) {
				item.status = aiToolFailed
				if item.result == "" && errors.Is(err, context.Canceled) {
					item.result = state.messages.AIPanel.RunStopped
				}
			}
		}
	}
	kept := ai.approvals[:0]
	for _, approval := range ai.approvals {
		if approval.escalation {
			kept = append(kept, approval)
			continue
		}
		approval.reply <- aiAnswer{}
	}
	clear(ai.approvals[len(kept):])
	ai.approvals = kept
	if err != nil && !errors.Is(err, context.Canceled) {
		if n := len(ai.items); n == 0 || ai.items[n-1].kind != aiNotice {
			ai.items = append(ai.items, aiItem{kind: aiNotice, text: state.aiCLIError(err.Error())})
		}
	}
	ai.history = append(ai.history, messages...)
	state.aiFinishPending(pending, err == nil && !pendingApproval)
	if pendingApproval && run.deferredApproval != nil {
		state.aiAnswerApproval(*run.deferredApproval)
	}
}
