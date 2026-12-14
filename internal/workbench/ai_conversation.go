// Modified for pshell in 2026 under the Apache License, Version 2.0.

package workbench

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"sync"

	"pshell/internal/ai/gate"
	"pshell/internal/ai/llm"
	"pshell/internal/ai/store"
)

// aiHistoryState owns window-local persistence policy, message contents and
// outstanding database work. Only the window updates conversation identity.
type aiHistoryState struct {
	privateHistory bool // sticky until the user opens a different conversation
	history        []llm.Message
	conv           int64
	// session names the conversation to providers that route on it; it is
	// made on the first question and dropped with the conversation.
	session       string
	historyWrites sync.WaitGroup
	historyRead   context.CancelFunc
	historyReadID uint64
}

func (ai *aiState) savesHistory() bool {
	return !ai.privateHistory && ai.settings.keepHistory && ai.store != nil
}

func (state *State) aiPersist(messages []llm.Message, target gate.SessionInfo, extras []gate.SessionInfo, key string, attachments []aiAttachmentRef, complete func(*State)) bool {
	ai := &state.ai
	if !ai.savesHistory() || len(messages) == 0 {
		return false
	}
	var title, label string
	if ai.conv == 0 {
		title = strings.TrimSpace(stripContext(messages[0].Text))
		if title == "" && len(attachments) > 0 {
			title = attachments[0].Name
		}
		if r := []rune(title); len(r) > 40 {
			title = string(r[:40])
		}
		label = aiHistoryLabel(target, extras)
	}
	batch := make([]store.StoredMessage, 0, len(messages))
	asked := false
	for _, message := range messages {
		stored := toStored(message)
		if message.Role == llm.RoleUser || message.Role == llm.RoleTool || len(message.ToolCalls) > 0 {
			var metadata storedTools
			_ = json.Unmarshal(stored.ToolJSON, &metadata)
			if message.Role == llm.RoleTool {
				if item := state.aiItemForCall(message.ToolCallID); item != nil {
					status := item.status
					metadata.ToolStatus = &status
				}
			} else {
				metadata.TargetLabel = state.aiConversationTargetLabel(target, extras...)
				metadata.TargetKey = key
			}
			if len(message.ToolCalls) > 0 {
				for _, call := range message.ToolCalls {
					if item := state.aiItemForCall(call.ID); item != nil && item.targetLabel != "" {
						if metadata.CallTargets == nil {
							metadata.CallTargets = make(map[string]string, len(message.ToolCalls))
						}
						metadata.CallTargets[call.ID] = item.targetLabel
					}
				}
			}
			if message.Role == llm.RoleUser && !asked {
				// Only the question the run answers carries its files and
				// references; interjections that followed it do not.
				asked = true
				metadata.Attachments = attachments
				metadata.AttachmentContextOmitted = len(attachments) > 0
				metadata.NoteReferences = append([]aiNoteReference(nil), ai.requestNoteReferences...)
				metadata.Skill = &ai.requestSkill.name
			}
			stored.ToolJSON, _ = json.Marshal(metadata)
		}
		batch = append(batch, stored)
	}
	db, conversation, invalidate := ai.store, ai.conv, state.options.Invalidate
	ai.historyWrites.Add(1)
	go func() {
		id, err := db.SaveTurn(conversation, strings.TrimSpace(title), label, batch)
		ai.historyWrites.Done()
		state.aiPostWithInvalidator(func(s *State) {
			if err != nil {
				s.ai.notice = fmt.Sprintf(s.messages.AIPanel.HistorySaveFailedFmt, err)
			} else {
				s.ai.conv = id
			}
			complete(s)
		}, invalidate)
	}()
	return true
}

func (state *State) aiItemForCall(callID string) *aiItem {
	for index := len(state.ai.items) - 1; index >= 0; index-- {
		item := &state.ai.items[index]
		if item.kind == aiTool && item.call.ID == callID {
			return item
		}
	}
	return nil
}

// storedTools is how tool calls and results travel through a StoredMessage.
type storedTools struct {
	Skill          *string           `json:"skill,omitempty"`
	SkillSelection *string           `json:"skill_selection,omitempty"`
	ToolStatus     *aiToolStatus     `json:"tool_status,omitempty"`
	NoteReferences []aiNoteReference `json:"note_references,omitempty"`
	TargetKey      string            `json:"target_key,omitempty"`
	TargetLabel    string            `json:"target_label,omitempty"`
	// CallTargets names the connection each call operated on when it was not
	// the question's default, so a reopened conversation still shows where a
	// cross-connection action ran.
	CallTargets map[string]string `json:"call_targets,omitempty"`
	// Attachments are the names of what a question was sent with. The files are
	// not kept: a saved conversation shows them but the model no longer sees them.
	Attachments              []aiAttachmentRef `json:"attachments,omitempty"`
	AttachmentContextOmitted bool              `json:"attachment_context_omitted,omitempty"`
	Calls                    []llm.ToolCall    `json:"calls,omitempty"`
	CallID                   string            `json:"call_id,omitempty"`
}

func toStored(message llm.Message) store.StoredMessage {
	stored := store.StoredMessage{Role: string(message.Role), Text: message.Text}
	if len(message.ToolCalls) > 0 || message.ToolCallID != "" {
		stored.ToolJSON, _ = json.Marshal(storedTools{Calls: message.ToolCalls, CallID: message.ToolCallID})
	}
	return stored
}

// aiNewConversation starts over; the old one stays in the database.
func (state *State) aiNewConversation() {
	ai := &state.ai
	if ai.run != nil {
		return
	}
	state.cancelAIHistoryRead()
	ai.target, ai.extras, ai.targetSet = gate.SessionInfo{}, nil, false
	ai.panel.targetOpen = false
	ai.panel.autoMenu = false
	ai.privateHistory = false
	ai.items, ai.history, ai.conv, ai.session, ai.notice = nil, nil, 0, "", ""
	ai.noteMentions, ai.requestNoteReferences = nil, nil
	ai.skillName, ai.requestSkill = "", aiSkill{}
	ai.resumeHint = ""
	state.aiClearAttachments()
	ai.approvals = nil
	ai.autoUpTo = nil // a new conversation starts from the setting
	ai.modelPinned = false
	state.aiSyncModel()
	ai.retry = false
	ai.answerOnly = false
	ai.lastUsage, ai.totalUsage = llm.Usage{}, llm.Usage{}
	ai.lastRun = nil
	ai.pendingRun = nil
	ai.pendingAttachment = nil
	state.aiPanelResetMessages()
	ai.panel.clearAITextSelection()
}

// aiOpenConversation shows a saved conversation and continues from it.
func (state *State) aiOpenConversation(id int64) {
	ai := &state.ai
	if ai.run != nil || ai.store == nil {
		return
	}
	stored, err := ai.store.Messages(id)
	if err != nil {
		ai.notice = err.Error()
		return
	}
	state.aiShowConversation(id, appendAIHistoryRows(make([]aiSavedMessage, 0, len(stored)), stored))
}

func (state *State) aiShowConversation(id int64, stored []aiSavedMessage) {
	ai := &state.ai
	ai.privateHistory = false
	ai.items, ai.history, ai.conv, ai.session = nil, nil, id, ""
	ai.noteMentions, ai.requestNoteReferences = nil, nil
	ai.skillName, ai.requestSkill = "", aiSkill{}
	ai.resumeHint = ""
	state.aiClearAttachments()
	// Persisted terminal IDs are not identities across application restarts.
	// History restores neither a live default nor reference authorization. A new
	// request must select its default or explicitly name its reference sessions.
	ai.target, ai.extras, ai.targetSet = gate.SessionInfo{}, nil, true
	ai.panel.targetOpen = false
	ai.panel.autoMenu = false
	ai.autoUpTo = nil // another conversation's scope does not follow this one
	ai.modelPinned = false
	state.aiSyncModel()
	ai.notice = ""
	ai.retry, ai.answerOnly = false, false
	state.dropEscalationApprovals()
	ai.lastUsage, ai.totalUsage = llm.Usage{}, llm.Usage{}
	ai.lastRun = nil
	ai.pendingRun = nil
	ai.pendingAttachment = nil
	state.aiPanelResetMessages()
	ai.panel.clearAITextSelection()
	for _, row := range stored {
		message, metadata := row.message, row.metadata
		ai.history = append(ai.history, message)
		switch message.Role {
		case llm.RoleUser:
			if metadata.Skill != nil {
				ai.skillName = *metadata.Skill
			}
			state.aiAppendQuestion(stripContext(message.Text), metadata.TargetKey, metadata.TargetLabel)
			ai.items[len(ai.items)-1].attachments = metadata.Attachments
			for _, ref := range metadata.NoteReferences {
				state.aiRememberNoteReference(ref)
			}
		case llm.RoleAssistant:
			if message.Text != "" {
				ai.items = append(ai.items, aiItem{kind: aiAssistant, text: message.Text})
			}
			for _, call := range message.ToolCalls {
				ai.items = append(ai.items, aiItem{kind: aiTool, call: call, status: aiToolDone, targetLabel: metadata.CallTargets[call.ID]})
			}
		case llm.RoleTool:
			if item := state.aiItemForCall(message.ToolCallID); item != nil {
				item.result = message.Text
				if metadata.ToolStatus != nil && *metadata.ToolStatus >= aiToolDone && *metadata.ToolStatus <= aiToolDenied {
					item.status = *metadata.ToolStatus
				} else if strings.HasPrefix(message.Text, "Error: ") {
					item.status = aiToolFailed
				}
			}
		}
		if metadata.SkillSelection != nil {
			ai.skillName = *metadata.SkillSelection
		}
	}
	state.aiResumeConversation()
}

// stripContext removes what was appended to a question: the files attached to it
// and the terminal excerpt Ask mode added. They are the first thing after it, so
// whichever heading comes first ends the question.
func stripContext(text string) string {
	end := len(text)
	for _, marker := range [...]string{"\n\n[Terminal of ", attachedMarker, notesReferenceMarker} {
		if index := strings.Index(text, marker); index >= 0 {
			end = min(end, index)
		}
	}
	return text[:end]
}
