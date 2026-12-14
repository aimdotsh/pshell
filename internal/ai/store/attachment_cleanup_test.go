// Copyright 2026 pshell contributors
// SPDX-License-Identifier: Apache-2.0
package store

import (
	"errors"
	"testing"
)

func TestAttachmentCleanupChecksConsentAndPreservesNewMessages(t *testing.T) {
	db, _ := openTemp(t)
	const body = "\n\n[Attached file demo.txt (1 lines):]\nexample"
	const meta = `{"attachments":[{"name":"demo.txt"}]}`
	add := func(prefix string) {
		t.Helper()
		if _, err := db.SaveTurn(0, "check", "", []StoredMessage{{Role: "user", Text: prefix + body, ToolJSON: []byte(meta)}}); err != nil {
			t.Fatal(err)
		}
	}
	add("问题")
	p, err := db.CleanAttachments(nil)
	if err != nil || p.Messages != 1 || p.Bytes != int64(len(body)) {
		t.Fatalf("preview %v, %v", p, err)
	}
	add("")
	if _, err = db.CleanAttachments(&p); !errors.Is(err, ErrAttachmentPreviewChanged) {
		t.Fatal("accepted stale approval", err)
	}
	p, err = db.CleanAttachments(nil)
	if err != nil || p.Messages != 2 {
		t.Fatalf("unexpected preview %#v, %v", p, err)
	}
	if _, err = db.CleanAttachments(&p); err != nil {
		t.Fatal(err)
	}
	list, _ := db.Conversations("", 10)
	if len(list) != 2 {
		t.Fatal("history lost")
	}
	for i, c := range list {
		rows, err := db.Messages(c.ID)
		if err != nil || len(rows) != 1 || rows[0].Text != []string{"", "问题"}[i] || string(rows[0].ToolJSON) != meta {
			t.Fatalf("row %d: %#v, %v", i, rows, err)
		}
	}
	for _, m := range []string{`{}`, `{"attachments":[{"name":"other.txt"}]}`, `{"attachments":[{"name":"demo.txt"}],"attachment_context_omitted":true}`} {
		if _, ok := legacyPrefix(body, []byte(m)); ok {
			t.Fatalf("would delete unrelated text %q", m)
		}
	}
}
