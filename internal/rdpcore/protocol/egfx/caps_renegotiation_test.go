// Adapted for pshell in 2026 under the Apache License, Version 2.0.

package egfx

import (
	"encoding/binary"
	"log/slog"
	"testing"
)

// MS-RDPEGFX 3.2.5.2: 每次收到 CAPS_CONFIRM 重新协商图形管线时，totalFramesDecoded 必须重置为 0，
// 否则服务端可能以 0x112F (ERRINFO_GRAPHICS_SUBSYSTEM_RESET_FAILED) 终止连接。
func TestCapsConfirmResetsDecodedFrameCount(t *testing.T) {
	sent := make(chan []byte, 8)
	h := NewHandler(func(data []byte) error {
		sent <- append([]byte(nil), data...)
		return nil
	}, slog.New(slog.DiscardHandler))
	defer h.Close()

	confirm := func(version uint32) {
		var pdu [12]byte
		binary.LittleEndian.PutUint32(pdu[0:4], version)
		binary.LittleEndian.PutUint32(pdu[4:8], 4)
		h.handleCapsConfirm(pdu[:])
	}
	frame := func(id uint32) uint32 {
		var start [8]byte
		binary.LittleEndian.PutUint32(start[4:8], id)
		h.handleStartFrame(start[:])
		var end [4]byte
		binary.LittleEndian.PutUint32(end[0:4], id)
		h.handleEndFrame(end[:])
		for {
			pdu := <-sent
			if binary.LittleEndian.Uint16(pdu[0:2]) == CmdFrameAcknowledge {
				return binary.LittleEndian.Uint32(pdu[16:20])
			}
		}
	}

	confirm(CapVersion81)
	if got := frame(1); got != 1 {
		t.Fatalf("first connection frame 1 totalFramesDecoded = %d, want 1", got)
	}
	if got := frame(2); got != 2 {
		t.Fatalf("first connection frame 2 totalFramesDecoded = %d, want 2", got)
	}

	confirm(CapVersion81)
	if got := frame(1); got != 1 {
		t.Fatalf("renegotiated frame 1 totalFramesDecoded = %d, want 1", got)
	}
}
