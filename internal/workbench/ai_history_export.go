// Adapted from Motty internal/workbench/ai_history_export.go, Copyright 2026 Motty contributors.
// Modified for pshell in 2027 under the Apache License, Version 2.0.

package workbench

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"pshell/internal/ai/llm"
	"pshell/internal/ai/store"

	"github.com/vivaui/viva/app"
)

type aiExportMessage struct {
	Role string `json:"role"`
	Text string `json:"text"`
}

// Both encoders get only the visible text, never the stored metadata.
func aiExportMessages(rows []store.StoredMessage) []aiExportMessage {
	var out []aiExportMessage
	for _, row := range rows {
		body := row.Text
		switch llm.Role(row.Role) {
		case llm.RoleUser:
			body = stripContext(body)
		case llm.RoleAssistant:
		default:
			continue
		}
		if strings.TrimSpace(body) != "" {
			out = append(out, aiExportMessage{row.Role, body})
		}
	}
	return out
}

func encodeAIHistory(messages []aiExportMessage, ext string) ([]byte, error) {
	if ext == "json" {
		return json.MarshalIndent(messages, "", "  ")
	}
	var b strings.Builder
	for _, m := range messages {
		// A literal block prevents active Markdown and preserves nested code fences.
		longest, run := 2, 0
		for _, r := range m.Text {
			if r == '\x60' {
				run++
				longest = max(longest, run)
			} else {
				run = 0
			}
		}
		fence := strings.Repeat("\x60", longest+1)
		fmt.Fprintf(&b, "## %s\n\n%stext\n%s\n%s\n\n", m.Role, fence, m.Text, fence)
	}
	return []byte(b.String()), nil
}

func (s *State) openAIHistoryExport(id int64) {
	if id <= 0 || s.ai.store == nil || s.modal != modalNone {
		return
	}
	m := s.messages.AIPanel
	s.openForm(formDialog{
		title: m.HistoryExport, description: m.HistoryExportWarning, submit: "Markdown", backLabel: "JSON",
		back: func(s *State, _ *formDialog) { s.pickAIExport(id, "json", "JSON") },
		run:  func(s *State, _ *formDialog) string { s.pickAIExport(id, "md", "Markdown"); return "" },
	})
}

func (s *State) pickAIExport(id int64, ext, format string) {
	m := s.messages.AIPanel
	path, err := s.options.SaveFile(app.SaveFileOptions{
		Title: m.HistoryExport, SuggestedName: "pshell-chat-" + s.wallNow().Format("20060102-150405") + "." + ext,
		DefaultExtension: ext, Filters: []app.FileFilter{{Name: format, Pattern: "*." + ext}},
	})
	if errors.Is(err, app.ErrCanceled) || err == nil && path == "" {
		return
	}
	if err != nil {
		s.showActionFailure(m.HistoryExport, err, s.messages.ActionFeedback.FilePickerFailed)
		return
	}
	existing, err := os.Lstat(path)
	if errors.Is(err, os.ErrNotExist) {
		s.saveAIExport(id, path, ext, nil)
		return
	}
	if err != nil || !existing.Mode().IsRegular() {
		if err == nil {
			err = os.ErrInvalid
		}
		s.showFileSaveFailure(m.HistoryExport, err)
		return
	}
	s.openForm(formDialog{danger: true, title: m.HistoryOverwrite, description: path, submit: s.messages.SFTPDownloadReplace,
		run: func(s *State, _ *formDialog) string { s.saveAIExport(id, path, ext, existing); return "" }})
}

func (s *State) saveAIExport(id int64, path, ext string, existing os.FileInfo) {
	db, invalidate := s.ai.store, s.options.Invalidate
	if db == nil {
		return
	}
	// Never consult the active chat, which can contain unsaved private turns.
	work := func() {
		rows, err := db.Messages(id)
		messages := aiExportMessages(rows)
		if err == nil && len(messages) > 0 {
			var data []byte
			data, err = encodeAIHistory(messages, ext)
			if err == nil {
				err = writeAIExport(path, data, existing)
			}
		}
		done := func(s *State) {
			m := s.messages.AIPanel
			switch {
			case err != nil:
				s.showFileSaveFailure(m.HistoryExport, err)
			case len(messages) == 0:
				s.showActionInfo(m.HistoryExport, m.HistoryExportEmpty)
			default:
				s.showActionInfo(m.HistorySaved, filepath.Base(path))
			}
		}
		if s.post == nil {
			done(s)
		} else {
			s.aiPostWithInvalidator(done, invalidate)
		}
	}
	if s.post == nil {
		work()
	} else {
		go work()
	}
}

func writeAIExport(path string, data []byte, existing os.FileInfo) error {
	if existing != nil {
		current, err := os.Lstat(path)
		if err != nil {
			return err
		}
		if !os.SameFile(current, existing) {
			return os.ErrExist
		}
		return writePrivateAtomic(path, data)
	}
	// A file created after the picker closed has not been approved for replacement.
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return err
	}
	if err = restrictToOwner(path); err == nil {
		_, err = f.Write(data)
	}
	if closeErr := f.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		os.Remove(path)
	}
	return err
}
