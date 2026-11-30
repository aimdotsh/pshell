// Modified for pshell in 2026 under the Apache License, Version 2.0.

package rdp

import (
	"errors"
	"log/slog"
	"net"
	"testing"
	"time"

	"pshell/internal/rdpcore/protocol/sec"
	"pshell/internal/rdpcore/protocol/tpkt"
)

// newHeartbeatClient is a client whose connection is a pipe: nothing arrives
// from it unless a test says so, and every PDU it writes is handed to packets.
func newHeartbeatClient(t *testing.T, timeout time.Duration) (*Client, net.Conn, <-chan []byte) {
	t.Helper()
	server, conn := net.Pipe()
	t.Cleanup(func() {
		conn.Close()
		server.Close()
	})
	log := slog.New(slog.DiscardHandler)
	client := &Client{
		opts:          &Options{HeartbeatTimeout: timeout},
		log:           log,
		done:          make(chan struct{}),
		tpktConn:      tpkt.NewConn(conn, log),
		userChannelID: 1002,
		ioChannelID:   1003,
		framebuf:      NewFramebuffer(64, 64),
	}
	client.setState(StateConnected)
	packets := make(chan []byte, 16)
	go func() {
		defer close(packets)
		buf := make([]byte, 4096)
		for {
			n, err := server.Read(buf)
			if err != nil {
				return
			}
			packets <- append([]byte(nil), buf[:n]...)
		}
	}()
	return client, server, packets
}

// A hidden desktop tells the server not to send picture updates, so the server
// may go silent indefinitely; that silence must not end the connection. Once
// the picture is visible again the heartbeat starts a fresh silence budget.
func TestHeartbeatWaitsWhileOutputIsSuppressed(t *testing.T) {
	client, _, _ := newHeartbeatClient(t, 500*time.Millisecond)
	client.serverHeartbeatTimeout.Store(int64(500 * time.Millisecond))
	ended := make(chan error, 1)
	client.OnDisconnect(func(err error) { ended <- err })

	if err := client.SetOutputSuppressed(true); err != nil {
		t.Fatalf("suppress output: %v", err)
	}
	// The server has not been heard from since long before it was suppressed.
	client.lastReceived.Store(time.Now().Add(-time.Hour).UnixNano())
	go client.heartbeatLoop(client.done)

	select {
	case err := <-ended:
		t.Fatalf("silence while output was suppressed ended the connection: %v", err)
	case <-time.After(2 * time.Second): // several heartbeat intervals
	}

	if err := client.SetOutputSuppressed(false); err != nil {
		t.Fatalf("resume output: %v", err)
	}
	select {
	case err := <-ended:
		t.Fatalf("resuming output ended the connection before the server could repaint: %v", err)
	case <-time.After(200 * time.Millisecond):
	}

	select {
	case err := <-ended:
		if !errors.Is(err, ErrHeartbeatTimeout) {
			t.Fatalf("silence after output resumed ended the connection with %v, want a heartbeat timeout", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("silence after output resumed did not end the connection")
	}
}

func TestIdleServerWithoutHeartbeatStaysConnectedUntilTransportCloses(t *testing.T) {
	client, server, packets := newHeartbeatClient(t, 20*time.Millisecond)
	ended := make(chan error, 1)
	client.OnDisconnect(func(err error) { ended <- err })
	client.lastReceived.Store(time.Now().Add(-time.Hour).UnixNano())
	go client.receiveLoop()
	go client.heartbeatLoop(client.done)

	select {
	case err := <-ended:
		t.Fatalf("idle server without heartbeats was disconnected: %v", err)
	case got := <-packets:
		t.Fatalf("heartbeat monitoring sent an unsolicited %d-byte packet", len(got))
	case <-time.After(100 * time.Millisecond):
	}
	if err := server.Close(); err != nil {
		t.Fatal(err)
	}
	select {
	case err := <-ended:
		if err == nil || errors.Is(err, ErrHeartbeatTimeout) {
			t.Fatalf("transport closure was reported as %v", err)
		}
	case <-time.After(time.Second):
		t.Fatal("a broken transport was not detected without protocol heartbeats")
	}
}

func TestServerHeartbeatArmsTimeoutFromItsCadence(t *testing.T) {
	client, _, _ := newHeartbeatClient(t, 100*time.Millisecond)
	header := sec.EncodeBasicSecurityHeader(sec.BasicSecurityHeader{Flags: sec.Heartbeat})
	if err := client.handleMessageChannel(append(header, 0, 0, 2, 2)); err != nil {
		t.Fatal(err)
	}
	if client.serverHeartbeatTimeout.Load() != 0 {
		t.Fatal("a heartbeat with no interval armed the timeout")
	}
	if err := client.handleMessageChannel(append(header, 0, 5, 2, 3)); err != nil {
		t.Fatalf("server heartbeat on the message channel: %v", err)
	}
	if got := time.Duration(client.serverHeartbeatTimeout.Load()); got != 25*time.Second {
		t.Fatalf("negotiated timeout = %s, want 25s", got)
	}
	ended := make(chan error, 1)
	client.OnDisconnect(func(err error) { ended <- err })
	client.lastReceived.Store(time.Now().Add(-24 * time.Second).UnixNano())
	go client.heartbeatLoop(client.done)
	select {
	case err := <-ended:
		t.Fatalf("connection closed before the server's cadence allowed: %v", err)
	case <-time.After(150 * time.Millisecond):
	}
	client.lastReceived.Store(time.Now().Add(-26 * time.Second).UnixNano())
	select {
	case err := <-ended:
		if !errors.Is(err, ErrHeartbeatTimeout) {
			t.Fatalf("expired heartbeat ended the connection with %v", err)
		}
	case <-time.After(time.Second):
		t.Fatal("no disconnect after the server heartbeat expired")
	}
}
