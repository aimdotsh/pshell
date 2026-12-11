// Modified for pshell in 2026 under the Apache License, Version 2.0.

package rdp

import (
	"fmt"
	"log/slog"
	"net"
	"testing"
	"time"

	"pshell/internal/rdpcore/protocol/pdu"
	"pshell/internal/rdpcore/protocol/tpkt"
)

// newIdleKeepAliveClient is a connected client whose transport is one side of a
// pipe. Everything the keepalive writes arrives on the returned reader, so a
// test asserts the actual PDU bytes rather than trusting an internal counter.
func newIdleKeepAliveClient(t *testing.T, interval time.Duration) (*Client, *tpkt.Conn) {
	t.Helper()
	server, conn := net.Pipe()
	log := slog.New(slog.DiscardHandler)
	client := &Client{
		opts:          &Options{IdleKeepAlive: interval},
		log:           log,
		done:          make(chan struct{}),
		tpktConn:      tpkt.NewConn(conn, log),
		userChannelID: 1002,
		ioChannelID:   1003,
		framebuf:      NewFramebuffer(64, 64),
	}
	client.setState(StateConnected)
	t.Cleanup(func() {
		conn.Close()
		server.Close()
	})
	return client, tpkt.NewConn(server, log)
}

// shareDataPDUType2 reads the pduType2 of a slow-path Share Data PDU written by
// sendDataPDU. tpkt.Read has already stripped the TPKT header, so the slice
// starts at the X.224 data TPDU.
func shareDataPDUType2(packet []byte) (uint8, error) {
	if len(packet) < 3+6+1 {
		return 0, fmt.Errorf("packet is %d bytes, want at least an X.224 and MCS header", len(packet))
	}
	mcsLengthByte := packet[3+6]
	mcsLengthSize := 1
	if mcsLengthByte&0x80 != 0 {
		mcsLengthSize = 2
	}
	shareStart := 3 + 6 + mcsLengthSize
	if len(packet) < shareStart+6+12 {
		return 0, fmt.Errorf("packet is %d bytes, want a share control and data header", len(packet))
	}
	header, _, err := pdu.DecodeShareDataHeader(slog.New(slog.DiscardHandler), packet[shareStart+6:])
	if err != nil {
		return 0, err
	}
	return header.PDUType2, nil
}

// The keepalive is off by default: a client with no interval must not start a
// timer or put a single extra byte on the wire.
func TestIdleKeepAliveOffSendsNothing(t *testing.T) {
	client, reader := newIdleKeepAliveClient(t, 0)
	go client.idleKeepAliveLoop(client.done)

	received := make(chan uint8, 4)
	go func() {
		for {
			packet, err := reader.Read()
			if err != nil {
				return
			}
			pduType2, err := shareDataPDUType2(packet)
			if err != nil {
				received <- 0
				return
			}
			received <- pduType2
		}
	}()

	select {
	case got := <-received:
		t.Fatalf("an off keepalive sent pduType2 %d", got)
	case <-time.After(120 * time.Millisecond):
	}
}

// When an interval is set, each tick writes a Refresh Rect PDU. It must never
// write an Input PDU: the remote session must see traffic and no input.
func TestIdleKeepAliveSendsRefreshRectAndNeverInput(t *testing.T) {
	client, reader := newIdleKeepAliveClient(t, 15*time.Millisecond)
	go client.idleKeepAliveLoop(client.done)

	type result struct {
		pduType2 uint8
		err      error
	}
	received := make(chan result, 16)
	go func() {
		for {
			packet, err := reader.Read()
			if err != nil {
				return
			}
			pduType2, err := shareDataPDUType2(packet)
			received <- result{pduType2: pduType2, err: err}
		}
	}()

	seen := 0
	deadline := time.After(400 * time.Millisecond)
	for seen < 3 {
		select {
		case got := <-received:
			if got.err != nil {
				t.Fatalf("keepalive wrote an unreadable PDU: %v", got.err)
			}
			if got.pduType2 == pdu.PDUType2Input {
				t.Fatal("keepalive wrote an input PDU")
			}
			if got.pduType2 != pdu.PDUType2RefreshRect {
				t.Fatalf("keepalive wrote pduType2 %d, want a Refresh Rect (%d)", got.pduType2, pdu.PDUType2RefreshRect)
			}
			seen++
		case <-deadline:
			t.Fatalf("the keepalive sent %d PDUs, want at least 3", seen)
		}
	}
}
