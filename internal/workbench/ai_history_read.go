// Modified for pshell in 2026 under the Apache License, Version 2.0.

package workbench

import (
	"context"
	"encoding/json"
	"strings"

	"pshell/internal/ai/llm"
	"pshell/internal/ai/store"
)

const aiHistoryPageSize = 128

type aiSavedMessage struct {
	message  llm.Message
	metadata storedTools
}

func appendAIHistoryRows(rows []aiSavedMessage, stored []store.StoredMessage) []aiSavedMessage {
	for _, row := range stored {
		var metadata storedTools
		if json.Unmarshal(row.ToolJSON, &metadata) != nil {
			metadata = storedTools{}
		}
		message := llm.Message{Role: llm.Role(row.Role), Text: row.Text, ToolCalls: metadata.Calls, ToolCallID: metadata.CallID}
		// Older versions stored file bodies inline. Do not replay them or
		// rewrite the original database when loading a conversation.
		if message.Role == llm.RoleUser && len(metadata.Attachments) > 0 && !metadata.AttachmentContextOmitted {
			question, _, found := strings.Cut(message.Text, attachedMarker)
			if found {
				message.Text = strings.Clone(question)
			}
		}
		rows = append(rows, aiSavedMessage{message: message, metadata: metadata})
	}
	return rows
}

func (state *State) cancelAIHistoryRead() {
	ai := &state.ai
	if ai.historyRead != nil {
		ai.historyRead()
		ai.historyRead = nil
	}
	ai.historyReadID++
}

// aiReadHistory loads an older conversation outside the native window thread.
// A reader superseded by another selection, a new run or a closed window
// must never change the active conversation.
func (state *State) aiReadHistory(id int64) {
	ai := &state.ai
	if ai.store == nil || ai.run != nil {
		return
	}
	query := ai.panel.search.query
	if state.post == nil {
		state.aiPanelReset()
		state.aiOpenConversation(id)
		state.beginAIFind(query)
		return
	}
	state.cancelAIHistoryRead()
	ctx, cancel := context.WithCancel(context.Background())
	ai.historyRead = cancel
	readID, db, invalidate := ai.historyReadID, ai.store, state.options.Invalidate
	go func() {
		defer cancel()
		var rows []aiSavedMessage
		var after int64
		var err error
		for {
			var page []store.StoredMessage
			page, err = db.MessagePage(ctx, id, after, aiHistoryPageSize)
			if err != nil {
				break
			}
			rows = appendAIHistoryRows(rows, page)
			if len(page) < aiHistoryPageSize {
				break
			}
			after = page[len(page)-1].ID
		}
		if ctx.Err() != nil {
			return
		}
		state.aiPostWithInvalidator(func(s *State) {
			if s.ai.historyReadID != readID || s.ai.run != nil {
				return
			}
			s.ai.historyRead = nil
			if err != nil {
				s.ai.notice = err.Error()
				return
			}
			s.aiPanelReset()
			s.aiShowConversation(id, rows)
			s.beginAIFind(query)
		}, invalidate)
	}()
}
