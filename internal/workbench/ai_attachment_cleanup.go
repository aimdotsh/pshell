// Copyright 2026 pshell contributors
// SPDX-License-Identifier: Apache-2.0

package workbench

import (
	"fmt"
	"pshell/internal/ai/store"
)

type attachmentCleanup struct {
	busy    bool
	preview store.AttachmentPreview
	status  string
}

func (s *State) cleanupAttachments(apply bool) {
	cfg := &s.ai.cfg
	if cfg.cleanup.busy || s.ai.run != nil || s.appAccessBlocked() {
		return
	}
	db, err := s.aiStore()
	if err != nil {
		cfg.notice = s.aiScrub(err.Error(), "")
		return
	}
	var approved *store.AttachmentPreview
	if apply {
		p := cfg.cleanup.preview
		if p.Messages == 0 {
			return
		}
		approved = &p
	}
	cfg.cleanup = attachmentCleanup{busy: true, status: s.noteText("Checking local history…", "正在检查本地历史…")}
	invalidate := s.options.Invalidate
	s.ai.historyWrites.Add(1)
	go func() {
		defer s.ai.historyWrites.Done()
		result, err := db.CleanAttachments(approved)
		s.aiPostWithInvalidator(func(w *State) {
			c := &w.ai.cfg.cleanup
			*c = attachmentCleanup{}
			switch {
			case err != nil:
				c.status = w.noteText("Could not clean history. Preview again.", "清理未完成，请重新预览。")
			case apply:
				c.status = w.noteText("Removed old attachment content.", "已清理旧版附件正文。")
			case result.Messages == 0:
				c.status = w.noteText("No matching old attachments.", "未找到可清理的旧版附件。")
			default:
				c.preview = result
				c.status = fmt.Sprintf(w.noteText("%d messages · %s", "%d 条消息 · %s"), result.Messages, formatBytes(result.Bytes))
			}
		}, invalidate)
	}()
}
