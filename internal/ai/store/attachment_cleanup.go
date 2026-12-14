// Copyright 2026 pshell contributors
// SPDX-License-Identifier: Apache-2.0

package store

import (
	"crypto/sha256"
	"database/sql"
	"encoding/binary"
	"encoding/json"
	"errors"
	"strconv"
	"strings"
)

// AttachmentPreview binds consent to the exact candidate rows without
// retaining any message contents after the preview.
type AttachmentPreview struct {
	Messages int
	Bytes    int64
	digest   [sha256.Size]byte
}

var ErrAttachmentPreviewChanged = errors.New("attachment history changed; preview again")

// CleanAttachments previews with nil. Applying a preview rechecks it in the
// same transaction as the edits. Only the legacy inline suffix is removed.
func (s *Store) CleanAttachments(approved *AttachmentPreview) (AttachmentPreview, error) {
	var preview AttachmentPreview
	err := s.tx(func(tx *sql.Tx) error {
		rows, err := tx.Query("SELECT id,text,tool_json FROM messages WHERE role='user' AND tool_json IS NOT NULL AND instr(text,?)>0 ORDER BY id", legacyFile)
		if err != nil {
			return wrapDB(err)
		}
		defer rows.Close()
		hash := sha256.New()
		type edit struct {
			id   int64
			keep int
		}
		var edits []edit
		for rows.Next() {
			var id int64
			var text string
			var meta []byte
			if err := rows.Scan(&id, &text, &meta); err != nil {
				return wrapDB(err)
			}
			keep, ok := legacyPrefix(text, meta)
			if !ok {
				continue
			}
			preview.Messages++
			preview.Bytes += int64(len(text) - keep)
			for _, v := range []int64{id, int64(keep), int64(len(text)), int64(len(meta))} {
				hash.Write(binary.LittleEndian.AppendUint64(nil, uint64(v)))
			}
			hash.Write([]byte(text))
			hash.Write(meta)
			if approved != nil {
				edits = append(edits, edit{id, keep})
			}
		}
		if err := rows.Err(); err != nil {
			return wrapDB(err)
		}
		copy(preview.digest[:], hash.Sum(nil))
		if approved == nil {
			return nil
		}
		if *approved != preview {
			return ErrAttachmentPreviewChanged
		}
		for _, e := range edits {
			// Slice bytes, not SQLite characters. The marker starts at a UTF-8 boundary.
			if _, err := tx.Exec("UPDATE messages SET text=CAST(substr(CAST(text AS BLOB),1,?) AS TEXT) WHERE id=?", e.keep, e.id); err != nil {
				return wrapDB(err)
			}
		}
		return nil
	})
	return preview, err
}

const legacyFile = "\n\n[Attached file "

// Be conservative with marker-like text typed by the user. Require the
// first text heading to agree with saved attachment metadata.
func legacyPrefix(text string, meta []byte) (int, bool) {
	var m struct {
		Omitted bool `json:"attachment_context_omitted"`
		Files   []struct {
			Name  string `json:"name"`
			Image bool   `json:"image"`
		} `json:"attachments"`
	}
	if json.Unmarshal(meta, &m) != nil || m.Omitted {
		return 0, false
	}
	prefix, rest, ok := strings.Cut(text, legacyFile)
	if !ok {
		return 0, false
	}
	for _, file := range m.Files {
		if file.Image || file.Name == "" {
			continue
		}
		header := file.Name + " ("
		if !strings.HasPrefix(rest, header) {
			continue
		}
		count, _, found := strings.Cut(rest[len(header):], " lines):]\n")
		if !found {
			return 0, false
		}
		if _, err := strconv.ParseUint(count, 10, 32); err != nil {
			return 0, false
		}
		if strings.Contains(rest, legacyFile+header) {
			return 0, false
		}
		return len(prefix), true
	}
	return 0, false
}
