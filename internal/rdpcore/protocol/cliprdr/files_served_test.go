// Created for pshell in 2026 under the Apache License, Version 2.0.

package cliprdr

import (
	"bytes"
	"encoding/binary"
	"log/slog"
	"os"
	"path/filepath"
	"testing"
)

// 验证未发送 CB_LOCK_CLIPDATA 的服务端（如 xrdp）以及在粘贴读取中途本机复制了新文本时，仍能完整读出已请求过描述符的本地文件。
func TestFilePasteServesUnlockedServerEvenAfterLocalTextCopy(t *testing.T) {
	dir := t.TempDir()
	fp := filepath.Join(dir, "hello.txt")
	want := []byte("pshell-unlocked-paste")
	if err := os.WriteFile(fp, want, 0o600); err != nil {
		t.Fatal(err)
	}

	var sent [][]byte
	h := NewHandler(func(pdu []byte) error {
		sent = append(sent, append([]byte(nil), pdu...))
		return nil
	}, slog.New(slog.DiscardHandler))
	h.SetEnabled(true)
	// 模拟不支持 CBCanLockClipData 的服务端握手
	h.ProcessPDU(encodeCapsPDU(CBCapsVersion2, CBUseLongFormatNames|CBStreamFileclipEnabled))
	h.ProcessPDU(encodePDU(CBMonitorReady, 0, nil))
	h.ProcessPDU(encodePDU(CBFormatListResponse, CBResponseOK, nil))

	if _, err := h.SetLocalFiles([]string{fp}); err != nil {
		t.Fatal(err)
	}
	h.ProcessPDU(encodePDU(CBFormatListResponse, CBResponseOK, nil))

	// 服务端请求 FileGroupDescriptorW（不发送 CBLockClipData）
	h.ProcessPDU(encodeFormatDataRequest(formatIDFileGroupDescriptorW))

	// 传输中途用户在本地复制了一段文本，清空了 h.files
	if err := h.SetLocalClipboard("other text"); err != nil {
		t.Fatal(err)
	}

	// 服务端继续请求文件 0 的大小与内容（无锁，甚至带非零未锁 clipDataId）
	sent = sent[:0]
	var req [28]byte
	binary.LittleEndian.PutUint32(req[0:4], 7) // streamId
	binary.LittleEndian.PutUint32(req[4:8], 0) // index
	binary.LittleEndian.PutUint32(req[8:12], FileContentsRange)
	binary.LittleEndian.PutUint32(req[20:24], uint32(len(want)))
	binary.LittleEndian.PutUint32(req[24:28], 99) // 未协商 CBCanLockClipData 的伪 clipDataId
	h.ProcessPDU(encodePDU(CBFileContentsRequest, 0, req[:]))

	if len(sent) != 1 {
		t.Fatalf("responses = %d, want 1", len(sent))
	}
	msgType, msgFlags, payload, err := decodePDU(sent[0])
	if err != nil {
		t.Fatal(err)
	}
	if msgType != CBFileContentsResponse || msgFlags != CBResponseOK {
		t.Fatalf("pdu = type 0x%X flags 0x%X, want CBFileContentsResponse OK", msgType, msgFlags)
	}
	if !bytes.Equal(payload[4:], want) {
		t.Fatalf("file bytes = %q, want %q", payload[4:], want)
	}
}

func TestFileSnapshotsEndWithClipboardGrant(t *testing.T) {
	for _, closing := range []bool{false, true} {
		h := NewHandler(func([]byte) error { return nil }, slog.New(slog.DiscardHandler))
		h.SetEnabled(true)
		h.files = &fileSnapshot{}
		h.lock(1)
		h.handleFormatDataRequest(encodeFormatDataRequest(formatIDFileGroupDescriptorW)[8:])
		if h.served == nil || len(h.locked) != 1 {
			t.Fatal("missing test snapshots")
		}
		if closing {
			h.Close()
		} else {
			h.SetEnabled(false)
			h.SetEnabled(true)
		}
		if h.files != nil || h.served != nil || len(h.locked) != 0 {
			t.Errorf("file snapshots survived revocation (close=%t)", closing)
		}
	}
}
