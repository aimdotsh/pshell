// Modified for pshell in 2026 under the Apache License, Version 2.0.

package cliprdr

import (
	"bytes"
	"encoding/binary"
	"errors"
	"image"
	"image/color"
	"image/png"
	"log/slog"
	"sync/atomic"
	"testing"
	"time"
)

var testLog = slog.Default()

func TestDecodePDU(t *testing.T) {
	// Build a PDU: type=0x0002, flags=0x0001, dataLen=4, payload=[0x0D,0x00,0x00,0x00]
	data := make([]byte, 12)
	binary.LittleEndian.PutUint16(data[0:2], 0x0002)
	binary.LittleEndian.PutUint16(data[2:4], 0x0001)
	binary.LittleEndian.PutUint32(data[4:8], 4)
	binary.LittleEndian.PutUint32(data[8:12], 13)

	msgType, msgFlags, payload, err := decodePDU(data)
	if err != nil {
		t.Fatalf("decodePDU: %v", err)
	}
	if msgType != CBFormatList {
		t.Errorf("msgType = 0x%04X, want 0x%04X", msgType, CBFormatList)
	}
	if msgFlags != CBResponseOK {
		t.Errorf("msgFlags = 0x%04X, want 0x%04X", msgFlags, CBResponseOK)
	}
	if len(payload) != 4 {
		t.Fatalf("payload len = %d, want 4", len(payload))
	}
	if binary.LittleEndian.Uint32(payload) != 13 {
		t.Errorf("payload value = %d, want 13", binary.LittleEndian.Uint32(payload))
	}
}

func TestDecodePDU_TooShort(t *testing.T) {
	_, _, _, err := decodePDU([]byte{0, 1, 2})
	if err == nil {
		t.Error("expected error for short PDU")
	}
}

func TestDecodePDU_TruncatedPayload(t *testing.T) {
	// Header says 100 bytes but only 4 present
	data := make([]byte, 12)
	binary.LittleEndian.PutUint16(data[0:2], CBFormatDataResponse)
	binary.LittleEndian.PutUint16(data[2:4], CBResponseOK)
	binary.LittleEndian.PutUint32(data[4:8], 100) // claimed 100 bytes
	binary.LittleEndian.PutUint32(data[8:12], 42)

	_, _, payload, err := decodePDU(data)
	if err != nil {
		t.Fatalf("decodePDU: %v", err)
	}
	// Should clamp to actual available data
	if len(payload) != 4 {
		t.Errorf("payload len = %d, want 4 (clamped)", len(payload))
	}
}

func TestEncodeDecodeCapsPDU(t *testing.T) {
	pdu := encodeCapsPDU(CBCapsVersion2, CBUseLongFormatNames)

	// Decode outer header
	msgType, _, payload, err := decodePDU(pdu)
	if err != nil {
		t.Fatalf("decodePDU: %v", err)
	}
	if msgType != CBClipCaps {
		t.Errorf("msgType = 0x%04X, want 0x%04X", msgType, CBClipCaps)
	}

	version, flags, err := decodeCapsPDU(payload)
	if err != nil {
		t.Fatalf("decodeCapsPDU: %v", err)
	}
	if version != CBCapsVersion2 {
		t.Errorf("version = %d, want %d", version, CBCapsVersion2)
	}
	if flags != CBUseLongFormatNames {
		t.Errorf("flags = 0x%08X, want 0x%08X", flags, CBUseLongFormatNames)
	}
}

func TestDecodeCapsPDU_TooShort(t *testing.T) {
	_, _, err := decodeCapsPDU([]byte{1, 2, 3})
	if err == nil {
		t.Error("expected error for short caps payload")
	}
}

func TestEncodeDecodeFormatListLong(t *testing.T) {
	tests := []struct {
		name    string
		formats []FormatListEntry
	}{
		{
			"single standard format",
			[]FormatListEntry{{FormatID: CFUnicodeText}},
		},
		{
			"multiple formats",
			[]FormatListEntry{
				{FormatID: CFUnicodeText},
				{FormatID: 0xC000, FormatName: "HTML Format"},
			},
		},
		{
			"empty list",
			nil,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			pdu := encodeFormatListLong(tt.formats)
			msgType, _, payload, err := decodePDU(pdu)
			if err != nil {
				t.Fatalf("decodePDU: %v", err)
			}
			if msgType != CBFormatList {
				t.Errorf("msgType = 0x%04X, want 0x%04X", msgType, CBFormatList)
			}
			got := decodeFormatListLong(payload)
			if len(got) != len(tt.formats) {
				t.Fatalf("got %d entries, want %d", len(got), len(tt.formats))
			}
			for i, f := range got {
				if f.FormatID != tt.formats[i].FormatID {
					t.Errorf("[%d] FormatID = %d, want %d", i, f.FormatID, tt.formats[i].FormatID)
				}
				if f.FormatName != tt.formats[i].FormatName {
					t.Errorf("[%d] FormatName = %q, want %q", i, f.FormatName, tt.formats[i].FormatName)
				}
			}
		})
	}
}

func TestEncodeDecodeFormatListShort(t *testing.T) {
	tests := []struct {
		name    string
		formats []FormatListEntry
	}{
		{
			"single standard format",
			[]FormatListEntry{{FormatID: CFUnicodeText}},
		},
		{
			"format with name",
			[]FormatListEntry{{FormatID: 0xC000, FormatName: "HTML"}},
		},
		{
			"empty list",
			nil,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			pdu := encodeFormatListShort(tt.formats)
			msgType, _, payload, err := decodePDU(pdu)
			if err != nil {
				t.Fatalf("decodePDU: %v", err)
			}
			if msgType != CBFormatList {
				t.Errorf("msgType = 0x%04X, want 0x%04X", msgType, CBFormatList)
			}
			got := decodeFormatListShort(payload)
			if len(got) != len(tt.formats) {
				t.Fatalf("got %d entries, want %d", len(got), len(tt.formats))
			}
			for i, f := range got {
				if f.FormatID != tt.formats[i].FormatID {
					t.Errorf("[%d] FormatID = %d, want %d", i, f.FormatID, tt.formats[i].FormatID)
				}
				if f.FormatName != tt.formats[i].FormatName {
					t.Errorf("[%d] FormatName = %q, want %q", i, f.FormatName, tt.formats[i].FormatName)
				}
			}
			// Verify each entry is exactly 36 bytes
			if len(tt.formats) > 0 && len(payload) != shortFormatEntrySize*len(tt.formats) {
				t.Errorf("payload len = %d, want %d", len(payload), shortFormatEntrySize*len(tt.formats))
			}
		})
	}
}

func TestEncodeFormatDataRequest(t *testing.T) {
	pdu := encodeFormatDataRequest(CFUnicodeText)
	if len(pdu) != 12 {
		t.Fatalf("len = %d, want 12", len(pdu))
	}
	msgType, _, payload, err := decodePDU(pdu)
	if err != nil {
		t.Fatalf("decodePDU: %v", err)
	}
	if msgType != CBFormatDataRequest {
		t.Errorf("msgType = 0x%04X, want 0x%04X", msgType, CBFormatDataRequest)
	}
	if len(payload) != 4 {
		t.Fatalf("payload len = %d, want 4", len(payload))
	}
	fmtID := binary.LittleEndian.Uint32(payload)
	if fmtID != CFUnicodeText {
		t.Errorf("formatID = %d, want %d", fmtID, CFUnicodeText)
	}
}

func TestEncodeFormatDataResponse(t *testing.T) {
	// Success with data
	data := []byte{0x41, 0x00, 0x00, 0x00} // "A" in UTF-16LE + null
	pdu := encodeFormatDataResponse(true, data)
	msgType, msgFlags, payload, err := decodePDU(pdu)
	if err != nil {
		t.Fatalf("decodePDU: %v", err)
	}
	if msgType != CBFormatDataResponse {
		t.Errorf("msgType = 0x%04X, want 0x%04X", msgType, CBFormatDataResponse)
	}
	if msgFlags != CBResponseOK {
		t.Errorf("flags = 0x%04X, want CBResponseOK", msgFlags)
	}
	if !bytes.Equal(payload, data) {
		t.Errorf("payload mismatch")
	}

	// Failure with no data
	pdu = encodeFormatDataResponse(false, nil)
	_, msgFlags, payload, err = decodePDU(pdu)
	if err != nil {
		t.Fatalf("decodePDU: %v", err)
	}
	if msgFlags != CBResponseFail {
		t.Errorf("flags = 0x%04X, want CBResponseFail", msgFlags)
	}
	if len(payload) != 0 {
		t.Errorf("payload len = %d, want 0", len(payload))
	}
}

func TestHandlerHandshake_WithLongFormatNames(t *testing.T) {
	var sent [][]byte
	h := NewHandler(func(data []byte) error {
		cp := make([]byte, len(data))
		copy(cp, data)
		sent = append(sent, cp)
		return nil
	}, testLog)

	// Simulate server sending CB_CLIP_CAPS with long format names
	capsPDU := encodeCapsPDU(CBCapsVersion2, CBUseLongFormatNames)
	h.ProcessPDU(capsPDU)

	if h.serverCaps != CBUseLongFormatNames {
		t.Errorf("serverCaps = 0x%08X, want 0x%08X", h.serverCaps, CBUseLongFormatNames)
	}

	// Simulate server sending CB_MONITOR_READY
	monitorReadyPDU := encodePDU(CBMonitorReady, 0, nil)
	h.ProcessPDU(monitorReadyPDU)

	if !h.ready {
		t.Error("handler should be ready after monitor ready")
	}
	if !h.useLongFormatNames {
		t.Error("should negotiate long format names when server supports it")
	}

	// Should have sent 2 PDUs: caps + format list
	if len(sent) != 2 {
		t.Fatalf("sent %d PDUs, want 2", len(sent))
	}

	// First should be CB_CLIP_CAPS
	msgType, _, _, err := decodePDU(sent[0])
	if err != nil {
		t.Fatalf("decodePDU[0]: %v", err)
	}
	if msgType != CBClipCaps {
		t.Errorf("sent[0] type = 0x%04X, want CBClipCaps", msgType)
	}

	// Second should be CB_FORMAT_LIST (long format), empty until this computer
	// copies something: the formats are what its clipboard holds.
	msgType, _, payload, err := decodePDU(sent[1])
	if err != nil {
		t.Fatalf("decodePDU[1]: %v", err)
	}
	if msgType != CBFormatList {
		t.Errorf("sent[1] type = 0x%04X, want CBFormatList", msgType)
	}
	if len(payload) != 0 {
		t.Errorf("format list payload = %d bytes, want 0 before anything is copied", len(payload))
	}
}

func TestHandlerHandshake_WithoutLongFormatNames(t *testing.T) {
	var sent [][]byte
	h := NewHandler(func(data []byte) error {
		cp := make([]byte, len(data))
		copy(cp, data)
		sent = append(sent, cp)
		return nil
	}, testLog)

	// Simulate server sending CB_CLIP_CAPS WITHOUT long format names
	capsPDU := encodeCapsPDU(CBCapsVersion2, 0)
	h.ProcessPDU(capsPDU)

	// Simulate server sending CB_MONITOR_READY
	monitorReadyPDU := encodePDU(CBMonitorReady, 0, nil)
	h.ProcessPDU(monitorReadyPDU)

	if !h.ready {
		t.Error("handler should be ready after monitor ready")
	}
	if h.useLongFormatNames {
		t.Error("should NOT negotiate long format names when server doesn't support it")
	}

	// Should have sent 2 PDUs: caps + format list
	if len(sent) != 2 {
		t.Fatalf("sent %d PDUs, want 2", len(sent))
	}

	// First: CB_CLIP_CAPS
	msgType, _, _, err := decodePDU(sent[0])
	if err != nil {
		t.Fatalf("decodePDU[0]: %v", err)
	}
	if msgType != CBClipCaps {
		t.Errorf("sent[0] type = 0x%04X, want CBClipCaps", msgType)
	}

	// Second: CB_FORMAT_LIST (short format), empty until this computer copies
	// something.
	msgType, _, payload, err := decodePDU(sent[1])
	if err != nil {
		t.Fatalf("decodePDU[1]: %v", err)
	}
	if msgType != CBFormatList {
		t.Errorf("sent[1] type = 0x%04X, want CBFormatList", msgType)
	}
	if len(payload) != 0 {
		t.Errorf("format list payload = %d bytes, want 0 before anything is copied", len(payload))
	}
}

func TestHandlerHandshake_NoCaps(t *testing.T) {
	var sent [][]byte
	h := NewHandler(func(data []byte) error {
		cp := make([]byte, len(data))
		copy(cp, data)
		sent = append(sent, cp)
		return nil
	}, testLog)

	// Server sends only CB_MONITOR_READY (no CB_CLIP_CAPS at all)
	monitorReadyPDU := encodePDU(CBMonitorReady, 0, nil)
	h.ProcessPDU(monitorReadyPDU)

	if !h.ready {
		t.Error("handler should be ready after monitor ready")
	}
	if h.useLongFormatNames {
		t.Error("should NOT negotiate long format names when server sends no caps")
	}

	// Should have sent 2 PDUs: caps + format list (short format)
	if len(sent) != 2 {
		t.Fatalf("sent %d PDUs, want 2", len(sent))
	}

	msgType, _, _, err := decodePDU(sent[0])
	if err != nil {
		t.Fatalf("decodePDU[0]: %v", err)
	}
	if msgType != CBClipCaps {
		t.Errorf("sent[0] type = 0x%04X, want CBClipCaps", msgType)
	}

	msgType, _, payload, err := decodePDU(sent[1])
	if err != nil {
		t.Fatalf("decodePDU[1]: %v", err)
	}
	if msgType != CBFormatList {
		t.Errorf("sent[1] type = 0x%04X, want CBFormatList", msgType)
	}
	// Nothing is on this computer's clipboard yet.
	if len(payload) != 0 {
		t.Errorf("format list payload = %d bytes, want 0 before anything is copied", len(payload))
	}
}

func TestHandlerFormatListCallback(t *testing.T) {
	var sent [][]byte
	h := NewHandler(func(data []byte) error {
		cp := make([]byte, len(data))
		copy(cp, data)
		sent = append(sent, cp)
		return nil
	}, testLog)

	var gotHasText bool
	var callbackCalled bool
	h.OnRemoteCopy(func(hasText, hasImage, hasFiles bool, _ uint64) {
		callbackCalled = true
		gotHasText = hasText
	})

	// Server sends format list with CF_UNICODETEXT (short format, since no caps negotiated)
	serverFormatList := encodeFormatListShort([]FormatListEntry{{FormatID: CFUnicodeText}})
	h.ProcessPDU(serverFormatList)

	if !callbackCalled {
		t.Error("onRemoteCopy callback was not called")
	}
	if !gotHasText {
		t.Error("hasText should be true")
	}

	// Should have sent a CB_FORMAT_LIST_RESPONSE
	if len(sent) != 1 {
		t.Fatalf("sent %d PDUs, want 1", len(sent))
	}
	msgType, msgFlags, _, err := decodePDU(sent[0])
	if err != nil {
		t.Fatalf("decodePDU: %v", err)
	}
	if msgType != CBFormatListResponse {
		t.Errorf("type = 0x%04X, want CBFormatListResponse", msgType)
	}
	if msgFlags != CBResponseOK {
		t.Errorf("flags = 0x%04X, want CBResponseOK", msgFlags)
	}
}

func TestHandlerFormatListCallback_NoText(t *testing.T) {
	h := NewHandler(func(data []byte) error { return nil }, testLog)

	var gotHasText bool
	h.OnRemoteCopy(func(hasText, hasImage, hasFiles bool, _ uint64) {
		gotHasText = hasText
	})

	// Server sends format list without CF_UNICODETEXT (short format)
	serverFormatList := encodeFormatListShort([]FormatListEntry{{FormatID: 1}}) // CF_TEXT, not UNICODE
	h.ProcessPDU(serverFormatList)

	if gotHasText {
		t.Error("hasText should be false when CF_UNICODETEXT not in list")
	}
}

func TestHandlerDataRequestResponse(t *testing.T) {
	var sent [][]byte
	h := NewHandler(func(data []byte) error {
		cp := make([]byte, len(data))
		copy(cp, data)
		sent = append(sent, cp)
		return nil
	}, testLog)

	// Set local clipboard
	h.localText = "hello world"

	// Server requests CF_UNICODETEXT
	reqPDU := encodeFormatDataRequest(CFUnicodeText)
	h.ProcessPDU(reqPDU)

	if len(sent) != 1 {
		t.Fatalf("sent %d PDUs, want 1", len(sent))
	}

	msgType, msgFlags, payload, err := decodePDU(sent[0])
	if err != nil {
		t.Fatalf("decodePDU: %v", err)
	}
	if msgType != CBFormatDataResponse {
		t.Errorf("type = 0x%04X, want CBFormatDataResponse", msgType)
	}
	if msgFlags != CBResponseOK {
		t.Errorf("flags = 0x%04X, want CBResponseOK", msgFlags)
	}

	// Decode the text from the response
	text := textFromWire(payload)
	if text != "hello world" {
		t.Errorf("text = %q, want %q", text, "hello world")
	}
}

func TestHandlerDataRequestResponse_Empty(t *testing.T) {
	var sent [][]byte
	h := NewHandler(func(data []byte) error {
		cp := make([]byte, len(data))
		copy(cp, data)
		sent = append(sent, cp)
		return nil
	}, testLog)

	// No local text set — request should fail
	reqPDU := encodeFormatDataRequest(CFUnicodeText)
	h.ProcessPDU(reqPDU)

	if len(sent) != 1 {
		t.Fatalf("sent %d PDUs, want 1", len(sent))
	}
	_, msgFlags, _, _ := decodePDU(sent[0])
	if msgFlags != CBResponseFail {
		t.Errorf("flags = 0x%04X, want CBResponseFail", msgFlags)
	}
}

func TestHandlerTextDataCallback(t *testing.T) {
	h := NewHandler(func(data []byte) error { return nil }, testLog)

	var gotText string
	h.OnTextData(func(text string, _ uint64) {
		gotText = text
	})
	if err := h.RequestRemoteText(); err != nil {
		t.Fatal(err)
	}

	// Simulate server sending format data response with "Hello"
	wireData := textToWire("Hello")
	respPDU := encodeFormatDataResponse(true, wireData)
	h.ProcessPDU(respPDU)

	if gotText != "Hello" {
		t.Errorf("got %q, want %q", gotText, "Hello")
	}
}

func TestHandlerSetLocalClipboard(t *testing.T) {
	var sent [][]byte
	h := NewHandler(func(data []byte) error {
		cp := make([]byte, len(data))
		copy(cp, data)
		sent = append(sent, cp)
		return nil
	}, testLog)
	h.localImage = createTestPNG(t, 2, 2) // a picture copied before

	if err := h.SetLocalClipboard("test"); err != nil {
		t.Fatalf("SetLocalClipboard: %v", err)
	}

	if h.localText != "test" {
		t.Errorf("localText = %q, want %q", h.localText, "test")
	}
	if h.localImage != nil {
		t.Error("the picture copied before is still on the clipboard")
	}

	// Should have sent CB_FORMAT_LIST (short format, no caps negotiated) with the
	// text alone: the picture is no longer what was copied.
	if len(sent) != 1 {
		t.Fatalf("sent %d PDUs, want 1", len(sent))
	}
	msgType, _, payload, _ := decodePDU(sent[0])
	if msgType != CBFormatList {
		t.Errorf("type = 0x%04X, want CBFormatList", msgType)
	}
	formats := decodeFormatListShort(payload)
	if len(formats) != 1 || formats[0].FormatID != CFUnicodeText {
		t.Fatalf("format list = %+v, want CF_UNICODETEXT alone", formats)
	}

	// A request for the old picture is refused rather than answered with it.
	h.ProcessPDU(encodeFormatDataRequest(CFDIB))
	if len(sent) != 2 {
		t.Fatalf("sent %d PDUs, want the refused answer", len(sent))
	}
	if _, flags, _, _ := decodePDU(sent[1]); flags != CBResponseFail {
		t.Errorf("a request for the replaced picture got flags 0x%04X", flags)
	}
}

func TestHandlerSetLocalImage(t *testing.T) {
	var sent [][]byte
	h := NewHandler(func(data []byte) error {
		cp := make([]byte, len(data))
		copy(cp, data)
		sent = append(sent, cp)
		return nil
	}, testLog)
	h.localText = "text copied before"
	picture := createTestPNG(t, 2, 2)

	if err := h.SetLocalImage(picture); err != nil {
		t.Fatalf("SetLocalImage: %v", err)
	}

	if h.localText != "" {
		t.Errorf("localText = %q, want the replaced text gone", h.localText)
	}
	if !bytes.Equal(h.localImage, picture) {
		t.Error("localImage is not the picture that was set")
	}
	if len(sent) != 1 {
		t.Fatalf("sent %d PDUs, want 1", len(sent))
	}
	msgType, _, payload, _ := decodePDU(sent[0])
	if msgType != CBFormatList {
		t.Fatalf("type = 0x%04X, want CBFormatList", msgType)
	}
	formats := decodeFormatListShort(payload)
	if len(formats) != 1 || formats[0].FormatID != CFDIB {
		t.Fatalf("format list = %+v, want CF_DIB alone", formats)
	}

	// The text replaced by the picture is not served any more.
	h.ProcessPDU(encodeFormatDataRequest(CFUnicodeText))
	if len(sent) != 2 {
		t.Fatalf("sent %d PDUs, want the refused answer", len(sent))
	}
	if _, flags, _, _ := decodePDU(sent[1]); flags != CBResponseFail {
		t.Errorf("a request for the replaced text got flags 0x%04X", flags)
	}
}

func TestHandlerRequestRemoteText(t *testing.T) {
	var sent [][]byte
	h := NewHandler(func(data []byte) error {
		cp := make([]byte, len(data))
		copy(cp, data)
		sent = append(sent, cp)
		return nil
	}, testLog)

	if err := h.RequestRemoteText(); err != nil {
		t.Fatalf("RequestRemoteText: %v", err)
	}

	if !h.pendingReq {
		t.Error("pendingReq should be true")
	}

	if len(sent) != 1 {
		t.Fatalf("sent %d PDUs, want 1", len(sent))
	}
	msgType, _, payload, _ := decodePDU(sent[0])
	if msgType != CBFormatDataRequest {
		t.Errorf("type = 0x%04X, want CBFormatDataRequest", msgType)
	}
	fmtID := binary.LittleEndian.Uint32(payload)
	if fmtID != CFUnicodeText {
		t.Errorf("formatID = %d, want %d", fmtID, CFUnicodeText)
	}
}

func TestCapabilityConstants(t *testing.T) {
	// Verify constants match MS-RDPECLIP spec
	if CBCanLockClipData != 0x00000010 {
		t.Errorf("CBCanLockClipData = 0x%08X, want 0x00000010", CBCanLockClipData)
	}
	if CBHugeFileSupportEnabled != 0x00000020 {
		t.Errorf("CBHugeFileSupportEnabled = 0x%08X, want 0x00000020", CBHugeFileSupportEnabled)
	}
}

// --- SetEnabled toggle tests ---

func TestSetEnabled_DefaultEnabled(t *testing.T) {
	h := NewHandler(func(data []byte) error { return nil }, testLog)
	if !h.Enabled() {
		t.Error("new handler should be enabled by default")
	}
}

func TestSetEnabled_SuppressesCallbacks(t *testing.T) {
	h := NewHandler(func(data []byte) error { return nil }, testLog)

	var callbackCalled bool
	h.OnRemoteCopy(func(hasText, hasImage, hasFiles bool, _ uint64) {
		callbackCalled = true
	})

	h.SetEnabled(false)

	// Server sends format list — should be ACKed but callback suppressed
	serverFormatList := encodeFormatListShort([]FormatListEntry{{FormatID: CFUnicodeText}})
	h.ProcessPDU(serverFormatList)

	if callbackCalled {
		t.Error("callback should not fire when disabled")
	}
}

func TestSetEnabled_RejectsDataRequests(t *testing.T) {
	var sent [][]byte
	h := NewHandler(func(data []byte) error {
		cp := make([]byte, len(data))
		copy(cp, data)
		sent = append(sent, cp)
		return nil
	}, testLog)

	h.localText = "hello"
	h.SetEnabled(false)

	// Server requests CF_UNICODETEXT — should get CBResponseFail
	reqPDU := encodeFormatDataRequest(CFUnicodeText)
	h.ProcessPDU(reqPDU)

	if len(sent) != 1 {
		t.Fatalf("sent %d PDUs, want 1", len(sent))
	}
	_, msgFlags, _, _ := decodePDU(sent[0])
	if msgFlags != CBResponseFail {
		t.Errorf("flags = 0x%04X, want CBResponseFail when disabled", msgFlags)
	}
}

func TestSetEnabled_NoopOutboundWhenDisabled(t *testing.T) {
	var sent [][]byte
	h := NewHandler(func(data []byte) error {
		cp := make([]byte, len(data))
		copy(cp, data)
		sent = append(sent, cp)
		return nil
	}, testLog)

	h.SetEnabled(false)

	if err := h.SetLocalClipboard("test"); err != nil {
		t.Fatalf("SetLocalClipboard: %v", err)
	}
	if err := h.RequestRemoteText(); err != nil {
		t.Fatalf("RequestRemoteText: %v", err)
	}
	if err := h.SetLocalImage([]byte{1, 2, 3}); err != nil {
		t.Fatalf("SetLocalImage: %v", err)
	}
	if err := h.RequestRemoteImage(); err != nil {
		t.Fatalf("RequestRemoteImage: %v", err)
	}

	if len(sent) != 0 {
		t.Errorf("sent %d PDUs, want 0 when disabled", len(sent))
	}
}

func TestSetEnabled_ReEnableSendsFormatList(t *testing.T) {
	var sent [][]byte
	h := NewHandler(func(data []byte) error {
		cp := make([]byte, len(data))
		copy(cp, data)
		sent = append(sent, cp)
		return nil
	}, testLog)
	h.ready = true
	h.SetEnabled(false)
	sent = nil // clear

	h.SetEnabled(true)

	if len(sent) != 1 {
		t.Fatalf("sent %d PDUs, want 1 (re-announce)", len(sent))
	}
	msgType, _, _, _ := decodePDU(sent[0])
	if msgType != CBFormatList {
		t.Errorf("type = 0x%04X, want CBFormatList", msgType)
	}
}

// --- CF_DIB bitmap tests ---

func TestHandlerFormatListCallback_WithImage(t *testing.T) {
	h := NewHandler(func(data []byte) error { return nil }, testLog)

	var gotHasText, gotHasImage bool
	h.OnRemoteCopy(func(hasText, hasImage, hasFiles bool, _ uint64) {
		gotHasText = hasText
		gotHasImage = hasImage
	})

	serverFormatList := encodeFormatListShort([]FormatListEntry{
		{FormatID: CFUnicodeText},
		{FormatID: CFDIB},
	})
	h.ProcessPDU(serverFormatList)

	if !gotHasText {
		t.Error("hasText should be true")
	}
	if !gotHasImage {
		t.Error("hasImage should be true")
	}
}

func TestHandlerRequestRemoteImage(t *testing.T) {
	var sent [][]byte
	h := NewHandler(func(data []byte) error {
		cp := make([]byte, len(data))
		copy(cp, data)
		sent = append(sent, cp)
		return nil
	}, testLog)

	if err := h.RequestRemoteImage(); err != nil {
		t.Fatalf("RequestRemoteImage: %v", err)
	}

	if !h.pendingReq {
		t.Error("pendingReq should be true")
	}
	if h.pendingFormat != CFDIB {
		t.Errorf("pendingFormat = %d, want %d", h.pendingFormat, CFDIB)
	}

	if len(sent) != 1 {
		t.Fatalf("sent %d PDUs, want 1", len(sent))
	}
	msgType, _, payload, _ := decodePDU(sent[0])
	if msgType != CBFormatDataRequest {
		t.Errorf("type = 0x%04X, want CBFormatDataRequest", msgType)
	}
	fmtID := binary.LittleEndian.Uint32(payload)
	if fmtID != CFDIB {
		t.Errorf("formatID = %d, want %d", fmtID, CFDIB)
	}
}

func TestHandlerImageDataCallback(t *testing.T) {
	h := NewHandler(func(data []byte) error { return nil }, testLog)
	h.pendingReq = true
	h.pendingFormat = CFDIB

	// Create a minimal valid 1x1 24-bit DIB
	dib := make([]byte, bihSize+4) // 1px row padded to 4 bytes
	binary.LittleEndian.PutUint32(dib[0:4], bihSize)
	binary.LittleEndian.PutUint32(dib[4:8], 1)    // width
	binary.LittleEndian.PutUint32(dib[8:12], 1)   // height (bottom-up)
	binary.LittleEndian.PutUint16(dib[12:14], 1)  // planes
	binary.LittleEndian.PutUint16(dib[14:16], 24) // bpp
	dib[bihSize] = 0xFF                           // B
	dib[bihSize+1] = 0x00                         // G
	dib[bihSize+2] = 0x00                         // R

	var gotPNG []byte
	h.OnImageData(func(pngData []byte, _ uint64) {
		gotPNG = pngData
	})

	respPDU := encodeFormatDataResponse(true, dib)
	h.ProcessPDU(respPDU)

	if gotPNG == nil {
		t.Fatal("onImageData callback was not called")
	}
	// Verify it's valid PNG (starts with PNG magic)
	if len(gotPNG) < 8 || string(gotPNG[1:4]) != "PNG" {
		t.Error("received data is not valid PNG")
	}
}

func TestHandlerDataRequestResponse_DIB(t *testing.T) {
	var sent [][]byte
	h := NewHandler(func(data []byte) error {
		cp := make([]byte, len(data))
		copy(cp, data)
		sent = append(sent, cp)
		return nil
	}, testLog)

	// Create a small valid PNG for local image
	png := createTestPNG(t, 2, 2)
	h.localImage = png

	// Server requests CF_DIB
	reqPDU := encodeFormatDataRequest(CFDIB)
	h.ProcessPDU(reqPDU)

	if len(sent) != 1 {
		t.Fatalf("sent %d PDUs, want 1", len(sent))
	}

	msgType, msgFlags, payload, err := decodePDU(sent[0])
	if err != nil {
		t.Fatalf("decodePDU: %v", err)
	}
	if msgType != CBFormatDataResponse {
		t.Errorf("type = 0x%04X, want CBFormatDataResponse", msgType)
	}
	if msgFlags != CBResponseOK {
		t.Errorf("flags = 0x%04X, want CBResponseOK", msgFlags)
	}

	// Verify the DIB header
	if len(payload) < bihSize {
		t.Fatalf("payload too short: %d bytes", len(payload))
	}
	biSize := binary.LittleEndian.Uint32(payload[0:4])
	if biSize != bihSize {
		t.Errorf("biSize = %d, want %d", biSize, bihSize)
	}
	w := binary.LittleEndian.Uint32(payload[4:8])
	h2 := binary.LittleEndian.Uint32(payload[8:12])
	if w != 2 || h2 != 2 {
		t.Errorf("DIB dimensions = %dx%d, want 2x2", w, h2)
	}
}

// createTestPNG creates a minimal PNG image of the given dimensions.
func createTestPNG(t *testing.T, w, h int) []byte {
	t.Helper()
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.SetNRGBA(x, y, color.NRGBA{R: 255, G: 0, B: 0, A: 255})
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatalf("png.Encode: %v", err)
	}
	return buf.Bytes()
}

func TestHandlerSetLocalClipboardSync_WaitsForOKAndDetectsRejection(t *testing.T) {
	// 1. 服务端尚未发送 CB_MONITOR_READY（如网关策略禁用 cliprdr 通道）时立即返回 ErrNotReady，并预存文本
	h := NewHandler(func(data []byte) error { return nil }, testLog)
	if h.CanPasteLocal() {
		t.Fatal("CanPasteLocal should be false before monitor ready")
	}
	if err := h.SetLocalClipboardSync("pending", 50*time.Millisecond); !errors.Is(err, ErrNotReady) {
		t.Fatalf("SetLocalClipboardSync before ready = %v, want ErrNotReady", err)
	}
	if h.localText != "pending" {
		t.Fatalf("localText = %q, want pending", h.localText)
	}

	// 2. 服务端发送 CB_MONITOR_READY 后，同步推送等待 CB_FORMAT_LIST_RESPONSE(OK) 才返回成功
	var h2 *Handler
	h2 = NewHandler(func(data []byte) error {
		msgType, _, _, err := decodePDU(data)
		if err == nil && msgType == CBFormatList && h2 != nil {
			go func() {
				time.Sleep(10 * time.Millisecond)
				h2.ProcessPDU(encodePDU(CBFormatListResponse, CBResponseOK, nil))
			}()
		}
		return nil
	}, testLog)
	h2.ProcessPDU(encodePDU(CBMonitorReady, 0, nil))
	if err := h2.SetLocalClipboardSync("hello windows", 200*time.Millisecond); err != nil {
		t.Fatalf("SetLocalClipboardSync with OK response: %v", err)
	}
	if !h2.CanPasteLocal() {
		t.Fatal("CanPasteLocal should be true after CBResponseOK")
	}

	// 3. 服务端返回 CB_RESPONSE_FAIL（如服务端策略拒绝客户端剪贴板）时返回 ErrNotReady
	var h3 *Handler
	h3 = NewHandler(func(data []byte) error {
		msgType, _, _, err := decodePDU(data)
		if err == nil && msgType == CBFormatList && h3 != nil {
			go func() {
				h3.ProcessPDU(encodePDU(CBFormatListResponse, CBResponseFail, nil))
			}()
		}
		return nil
	}, testLog)
	h3.ready = true
	if err := h3.SetLocalClipboardSync("blocked", 200*time.Millisecond); !errors.Is(err, ErrNotReady) {
		t.Fatalf("SetLocalClipboardSync on rejected server = %v, want ErrNotReady", err)
	}
	if h3.CanPasteLocal() {
		t.Fatal("CanPasteLocal should be false after CBResponseFail")
	}
}

func TestSetLocalClipboardSyncRequiresAcknowledgement(t *testing.T) {
	handler := NewHandler(func([]byte) error { return nil }, testLog)
	handler.ProcessPDU(encodePDU(CBMonitorReady, 0, nil))
	if err := handler.SetLocalClipboardSync("local fixture", time.Millisecond); !errors.Is(err, ErrNotReady) {
		t.Fatalf("clipboard confirmation timed out, got %v, want %v", err, ErrNotReady)
	}
}

// readyHandler is a handler whose channel has finished its handshake, so it
// sends and answers format lists.
func readyHandler() *Handler {
	h := NewHandler(func([]byte) error { return nil }, testLog)
	h.ProcessPDU(encodeCapsPDU(CBCapsVersion2, 0))
	h.ProcessPDU(encodePDU(CBMonitorReady, 0, nil))
	return h
}

// announceTextFormats is the server putting text on its clipboard.
func announceTextFormats(h *Handler) {
	h.ProcessPDU(encodeFormatListShort([]FormatListEntry{{FormatID: CFUnicodeText}}))
}

// TestAPullForAReplacedGenerationIsRefused: a pull names the clipboard
// generation it was approved for, and the protocol layer refuses one the server
// has replaced, so an older approval cannot read a newer announcement's
// content.
func TestAPullForAReplacedGenerationIsRefused(t *testing.T) {
	h := readyHandler()
	announceTextFormats(h)
	generation := h.Generation()
	if err := h.RequestRemoteTextFor(generation); err != nil {
		t.Fatalf("the current generation was refused: %v", err)
	}
	// The server's clipboard changes: the older generation no longer reads.
	announceTextFormats(h)
	if err := h.RequestRemoteTextFor(generation); !errors.Is(err, ErrClipboardAnnouncementChanged) {
		t.Fatalf("the replaced generation was accepted: %v", err)
	}
	if err := h.RequestRemoteTextFor(h.Generation()); err != nil {
		t.Fatalf("the current generation was refused after the change: %v", err)
	}
}

// TestAFilePullForAReplacedGenerationIsRefused: the file list and the files
// themselves are bound to the announced generation the same way.
func TestAFilePullForAReplacedGenerationIsRefused(t *testing.T) {
	h := readyHandler()
	announceFileFormats(h)
	generation := h.Generation()
	if err := h.RequestRemoteFilesFor(false, generation); err != nil {
		t.Fatalf("the current generation was refused: %v", err)
	}
	announceFileFormats(h)
	if err := h.RequestRemoteFilesFor(false, generation); !errors.Is(err, ErrClipboardAnnouncementChanged) {
		t.Fatalf("the replaced generation was accepted: %v", err)
	}
	if err := h.RequestRemoteFilesFor(true, h.Generation()); err != nil {
		t.Fatalf("the current generation was refused after the change: %v", err)
	}
}

// TestAResponseToAReplacedAnnouncementIsDropped: a payload that names a
// generation the clipboard has left is dropped instead of delivered.
func TestAResponseToAReplacedAnnouncementIsDropped(t *testing.T) {
	var text string
	h := readyHandler()
	announceTextFormats(h)
	generation := h.Generation()
	if err := h.RequestRemoteTextFor(generation); err != nil {
		t.Fatal(err)
	}
	h.OnTextData(func(value string, _ uint64) { text = value })
	// The clipboard changes before the answer arrives; the newer announcement is
	// asked about on its own.
	announceTextFormats(h)
	if err := h.RequestRemoteTextFor(h.Generation()); err != nil {
		t.Fatal(err)
	}
	h.ProcessPDU(encodeFormatDataResponse(true, textToWire("old selection")))
	if text != "" {
		t.Fatalf("the stale payload was delivered: %q", text)
	}
	// The answer to the newer clipboard is delivered.
	h.ProcessPDU(encodeFormatDataResponse(true, textToWire("new selection")))
	if text != "new selection" {
		t.Fatalf("text = %q, want the newer selection", text)
	}
}

// TestAnAsyncAcknowledgementDoesNotCompleteASyncWait: a format list sent
// without a waiter occupies its own slot, so its acknowledgement cannot
// complete a synchronous send waiting for its own.
func TestAnAsyncAcknowledgementDoesNotCompleteASyncWait(t *testing.T) {
	h := readyHandler()
	// The handshake's own announcement occupies a slot; acknowledge it.
	h.ProcessPDU(encodePDU(CBFormatListResponse, CBResponseOK, nil))
	// One asynchronous announcement occupies the next slot.
	if err := h.SetLocalClipboard("async"); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() {
		done <- h.SetLocalClipboardSync("sync", 2*time.Second)
	}()
	waitForPendingAcks(t, h, 2)
	// The first response belongs to the asynchronous announcement: the sync
	// send stays waiting.
	h.ProcessPDU(encodePDU(CBFormatListResponse, CBResponseOK, nil))
	select {
	case err := <-done:
		t.Fatalf("the asynchronous acknowledgement completed the sync wait: %v", err)
	case <-time.After(200 * time.Millisecond):
	}
	// The second response is the sync send's own.
	h.ProcessPDU(encodePDU(CBFormatListResponse, CBResponseOK, nil))
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("the sync send failed: %v", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("the sync send was never answered")
	}
}

// TestTwoSyncSendsGetTheirOwnResponses: two synchronous sends are answered in
// order, each by its own response.
func TestTwoSyncSendsGetTheirOwnResponses(t *testing.T) {
	h := readyHandler()
	// The handshake's own announcement occupies a slot; acknowledge it.
	h.ProcessPDU(encodePDU(CBFormatListResponse, CBResponseOK, nil))
	first := make(chan error, 1)
	second := make(chan error, 1)
	go func() { first <- h.SetLocalClipboardSync("first", 2*time.Second) }()
	go func() { second <- h.SetLocalClipboardSync("second", 2*time.Second) }()
	waitForPendingAcks(t, h, 2)
	// Each wait is answered by its own response, in the order the sends were
	// made: one accepted, one refused, never crossed.
	h.ProcessPDU(encodePDU(CBFormatListResponse, CBResponseOK, nil))
	h.ProcessPDU(encodePDU(CBFormatListResponse, CBResponseFail, nil))
	accepted, refused := 0, 0
	for range 2 {
		select {
		case err := <-first:
			if err == nil {
				accepted++
			} else {
				refused++
			}
		case err := <-second:
			if err == nil {
				accepted++
			} else {
				refused++
			}
		case <-time.After(2 * time.Second):
			t.Fatal("a synchronous send was never answered")
		}
	}
	if accepted != 1 || refused != 1 {
		t.Fatalf("the two sends were answered as %d accepted and %d refused, want one of each", accepted, refused)
	}
}

// TestALateResponseAfterATimeoutIsDropped: a response that arrives after the
// wait gave up is dropped with its own slot, and the next wait is answered by
// its own response.
func TestALateResponseAfterATimeoutIsDropped(t *testing.T) {
	h := readyHandler()
	// The handshake's own announcement occupies a slot; acknowledge it.
	h.ProcessPDU(encodePDU(CBFormatListResponse, CBResponseOK, nil))
	// A send whose wait times out immediately.
	if err := h.SetLocalClipboardSync("late", time.Nanosecond); !errors.Is(err, ErrNotReady) {
		t.Fatalf("the timed-out send = %v, want ErrNotReady", err)
	}
	done := make(chan error, 1)
	go func() { done <- h.SetLocalClipboardSync("next", 2*time.Second) }()
	// The abandoned send's slot and the new send's own slot are both waiting.
	waitForPendingAcks(t, h, 2)
	// The late response of the abandoned send arrives first: dropped with its
	// own slot.
	h.ProcessPDU(encodePDU(CBFormatListResponse, CBResponseOK, nil))
	h.ProcessPDU(encodePDU(CBFormatListResponse, CBResponseFail, nil))
	select {
	case err := <-done:
		if !errors.Is(err, ErrNotReady) {
			t.Fatalf("the next send = %v, want ErrNotReady", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("the next send was never answered")
	}
}

// waitForPendingAcks waits until the handler holds count format lists whose
// responses have not arrived yet.
func waitForPendingAcks(t *testing.T, h *Handler, count int) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if h.pendingAcksForTest() >= count {
			return
		}
		time.Sleep(time.Millisecond)
	}
	t.Fatalf("the handler held %d pending format lists, want %d", h.pendingAcksForTest(), count)
}

// pendingAcksForTest counts the format lists whose responses have not arrived.
func (h *Handler) pendingAcksForTest() int {
	h.mu.Lock()
	defer h.mu.Unlock()
	return len(h.pendingAcks)
}

// TestSlotOrderFollowsTheWireOrder: two announcements cannot reach the wire in
// the reverse order of their slots, so a response always completes the send it
// belongs to. The first send blocks in the transport; the second one may not
// even register while it does.
func TestSlotOrderFollowsTheWireOrder(t *testing.T) {
	gate := make(chan struct{})
	var blocked atomic.Bool
	var wire [][]byte
	h := NewHandler(func(data []byte) error {
		wire = append(wire, bytes.Clone(data))
		if blocked.Load() {
			<-gate
		}
		return nil
	}, testLog)
	h.ProcessPDU(encodeCapsPDU(CBCapsVersion2, 0))
	h.ProcessPDU(encodePDU(CBMonitorReady, 0, nil))
	// The handshake's own announcement occupies a slot; acknowledge it.
	h.ProcessPDU(encodePDU(CBFormatListResponse, CBResponseOK, nil))

	blocked.Store(true)
	first := make(chan error, 1)
	go func() { first <- h.SetLocalClipboardSync("first", 2*time.Second) }()
	waitForPendingAcks(t, h, 1)
	second := make(chan error, 1)
	go func() { second <- h.SetLocalClipboardSync("second", 2*time.Second) }()
	// The first send is still on the wire, so the second one has not registered:
	// the slot order cannot differ from the wire order.
	time.Sleep(50 * time.Millisecond)
	if pending := h.pendingAcksForTest(); pending != 1 {
		t.Fatalf("the handler holds %d pending format lists while the first send is on the wire, want 1", pending)
	}
	close(gate)
	blocked.Store(false)
	waitForPendingAcks(t, h, 2)
	// The two responses arrive in the order the announcements did.
	h.ProcessPDU(encodePDU(CBFormatListResponse, CBResponseOK, nil))
	h.ProcessPDU(encodePDU(CBFormatListResponse, CBResponseOK, nil))
	for name, done := range map[string]chan error{"first": first, "second": second} {
		select {
		case err := <-done:
			if err != nil {
				t.Fatalf("the %s send failed: %v", name, err)
			}
		case <-time.After(2 * time.Second):
			t.Fatalf("the %s send was never answered", name)
		}
	}
}

// TestSlotsSurviveSharingToggles: the slots of the announcements already sent
// keep their places when sharing is switched off and on again, so a late
// response cannot complete another send's wait.
func TestSlotsSurviveSharingToggles(t *testing.T) {
	h := readyHandler()
	// The handshake's own announcement occupies a slot; acknowledge it.
	h.ProcessPDU(encodePDU(CBFormatListResponse, CBResponseOK, nil))
	if err := h.SetLocalClipboard("before"); err != nil {
		t.Fatal(err)
	}
	h.SetEnabled(false)
	h.SetEnabled(true)
	// The re-enabling announcement has a slot of its own.
	if pending := h.pendingAcksForTest(); pending != 2 {
		t.Fatalf("the handler holds %d pending format lists, want the earlier one and the re-enabled one", pending)
	}
	done := make(chan error, 1)
	go func() { done <- h.SetLocalClipboardSync("after", 2*time.Second) }()
	waitForPendingAcks(t, h, 3)
	// The responses arrive in the order the announcements did: the earlier one,
	// then the re-enabled one, then the synchronous send's own.
	h.ProcessPDU(encodePDU(CBFormatListResponse, CBResponseOK, nil))
	h.ProcessPDU(encodePDU(CBFormatListResponse, CBResponseOK, nil))
	select {
	case err := <-done:
		t.Fatalf("a response of another send completed the wait: %v", err)
	case <-time.After(200 * time.Millisecond):
	}
	h.ProcessPDU(encodePDU(CBFormatListResponse, CBResponseOK, nil))
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("the synchronous send failed: %v", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("the synchronous send was never answered")
	}
}

// TestALateResponseAfterExpiryKeepsItsOwnIdentity: a request the server took
// too long to answer keeps its slot, so its late response is dropped with it
// instead of being taken for a newer request's.
func TestALateResponseAfterExpiryKeepsItsOwnIdentity(t *testing.T) {
	var text string
	h := readyHandler()
	announceTextFormats(h)
	generation := h.Generation()
	if err := h.RequestRemoteTextFor(generation); err != nil {
		t.Fatal(err)
	}
	h.OnTextData(func(value string, _ uint64) { text = value })
	// The first request times out: its slot stays, marked expired.
	h.mu.Lock()
	for index := range h.pendingData {
		h.pendingData[index].sent = time.Now().Add(-2 * formatDataTimeout)
	}
	h.mu.Unlock()
	// A second request is registered behind it.
	if err := h.RequestRemoteTextFor(generation); err != nil {
		t.Fatal(err)
	}
	// The late answer of the expired request is dropped with it.
	h.ProcessPDU(encodeFormatDataResponse(true, textToWire("expired answer")))
	if text != "" {
		t.Fatalf("the expired request's answer was delivered: %q", text)
	}
	// The answer of the second request is delivered as its own.
	h.ProcessPDU(encodeFormatDataResponse(true, textToWire("fresh answer")))
	if text != "fresh answer" {
		t.Fatalf("text = %q, want the answer of the second request", text)
	}
}

// TestASyncSendConsumesARefusalDeliveredBeforeTheWait: a refusal that arrives
// while the send is still on the wire — delivered before the wait even starts —
// is consumed by its own slot, so the refused picture send fails instead of
// letting the paste key go out.
func TestASyncSendConsumesARefusalDeliveredBeforeTheWait(t *testing.T) {
	var h *Handler
	h = NewHandler(func(data []byte) error {
		// The server's refusal arrives while the announcement is on the wire.
		if h != nil {
			h.ProcessPDU(encodePDU(CBFormatListResponse, CBResponseFail, nil))
		}
		return nil
	}, testLog)
	h.ProcessPDU(encodeCapsPDU(CBCapsVersion2, 0))
	h.ProcessPDU(encodePDU(CBMonitorReady, 0, nil))
	if err := h.SetLocalImageSync(createTestPNG(t, 2, 2), 2*time.Second); !errors.Is(err, ErrNotReady) {
		t.Fatalf("the refused picture send = %v, want ErrNotReady", err)
	}
}

// TestASharingToggleFailsASyncSendStillWaiting: switching sharing off fails a
// synchronous send that is still waiting for its acknowledgement, and the wait
// consumes the delivered refusal rather than reading success.
func TestASharingToggleFailsASyncSendStillWaiting(t *testing.T) {
	h := readyHandler()
	// The handshake's own announcement occupies a slot; acknowledge it.
	h.ProcessPDU(encodePDU(CBFormatListResponse, CBResponseOK, nil))
	done := make(chan error, 1)
	go func() { done <- h.SetLocalImageSync(createTestPNG(t, 2, 2), 5*time.Second) }()
	waitForPendingAcks(t, h, 1)
	h.SetEnabled(false)
	select {
	case err := <-done:
		if !errors.Is(err, ErrNotReady) {
			t.Fatalf("the send after the toggle = %v, want ErrNotReady", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("the synchronous send was never answered by the toggle")
	}
}
