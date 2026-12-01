// Copyright 2026 pshell contributors
// SPDX-License-Identifier: Apache-2.0

package workbench

import (
	"fmt"
	"strings"

	"pshell/internal/ai/tools"
)

// aiResumeConversation summarizes the most recent saved round with an action.
// The model gets the historical evidence and a separate reminder to re-read
// the live connection before continuing. Old approvals and refs stay expired.
func (state *State) aiResumeConversation() {
	ai, m := &state.ai, state.messages.AIPanel
	var latest, confirmed *aiItem
	for i := len(ai.items) - 1; i >= 0; i-- {
		item := &ai.items[i]
		if item.kind == aiUser && latest != nil {
			break
		}
		if item.kind != aiTool || item.result == "" {
			continue
		}
		spec, ok := tools.Lookup(item.call.Name)
		if !ok || spec.Kind == tools.Read {
			continue
		}
		if latest == nil {
			latest = item
		}
		if item.status == aiToolDone && item.call.Name == tools.NameDesktopClick && desktopClickVerification(item.result) == "confirmed" {
			confirmed = item
			break
		}
	}
	if latest == nil {
		return
	}
	lines := []string{fmt.Sprintf(m.ResumeLastActionFmt, state.aiResumeActionTitle(latest), state.aiResumeActionStatus(latest))}
	if confirmed != nil && confirmed != latest {
		lines = append(lines, fmt.Sprintf(m.ResumeVerifiedFmt, state.aiResumeActionTitle(confirmed)))
	}
	lines = append(lines, m.ResumeCheckConnection)
	ai.items = append(ai.items, aiItem{kind: aiLocalInfo, text: strings.Join(lines, "\n")})
	ai.resumeHint = "\n\nThis conversation was reopened from local history. If the new user request continues the previous task, use the saved tool results to find where it stopped. Report a step as verified only when its tool result proves the expected outcome. For live work, use the currently selected connection and re-read its state first. Old sessions, image coordinates, refs, and approvals are historical. Check the outcome of an unverified action before repeating it."
}

func (state *State) aiResumeActionTitle(item *aiItem) string {
	m := state.messages.AIPanel
	if item.call.Name == tools.NameDesktopClick && item.status == aiToolDone && desktopClickVerification(item.result) == "confirmed" {
		if args, err := tools.DecodeDesktopClick([]byte(item.call.Arguments)); err == nil && args.ExpectText != "" {
			return fmt.Sprintf(m.ResumeObservedTextFmt, aiExcerpt(args.ExpectText))
		}
	}
	if aiDesktopTool(item.call.Name) {
		return aiDesktopActionTitle(m, item.call)
	}
	return aiToolTitle(m, item.call.Name)
}

func (state *State) aiResumeActionStatus(item *aiItem) string {
	m := state.messages.AIPanel
	switch item.status {
	case aiToolFailed:
		return m.StatusFailed
	case aiToolDenied:
		return m.StatusDenied
	}
	if item.call.Name == tools.NameDesktopClick || item.call.Name == tools.NameDesktopMouse {
		switch desktopClickVerification(item.result) {
		case "confirmed":
			return m.DesktopClickVerified
		case "screen_changed":
			return m.DesktopClickScreenChanged
		case "not_requested", "already_visible", "unconfirmed":
			return m.DesktopClickUnconfirmed
		case "dispatch_uncertain":
			return m.DesktopClickDispatchUncertain
		}
	}
	return m.ResumeResultRecorded
}
