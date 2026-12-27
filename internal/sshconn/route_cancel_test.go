// Adapted from Motty 60653e05df under the Apache License, Version 2.0.
package sshconn

import (
	"net"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// darkRelay forwards TCP between a client and a server until it goes dark:
// from then on it reads and drops every byte in both directions and keeps the connections open.
type darkRelay struct {
	listener net.Listener
	dark     atomic.Bool
	mu       sync.Mutex
	sockets  []net.Conn
}

func startDarkRelay(t *testing.T, server string) *darkRelay {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	relay := &darkRelay{listener: listener}
	go func() {
		for {
			client, err := listener.Accept()
			if err != nil {
				return
			}
			upstream, err := net.Dial("tcp", server)
			if err != nil {
				client.Close()
				continue
			}
			relay.mu.Lock()
			relay.sockets = append(relay.sockets, client, upstream)
			relay.mu.Unlock()
			go relay.pipe(upstream, client)
			go relay.pipe(client, upstream)
		}
	}()
	t.Cleanup(func() {
		listener.Close()
		relay.mu.Lock()
		defer relay.mu.Unlock()
		for _, socket := range relay.sockets {
			socket.Close()
		}
	})
	return relay
}

func (relay *darkRelay) pipe(to, from net.Conn) {
	buffer := make([]byte, 32<<10)
	for {
		n, err := from.Read(buffer)
		if n > 0 && !relay.dark.Load() {
			if _, werr := to.Write(buffer[:n]); werr != nil {
				return
			}
		}
		if err != nil {
			return
		}
	}
}

func (relay *darkRelay) host() (string, uint16) {
	return "127.0.0.1", uint16(relay.listener.Addr().(*net.TCPAddr).Port)
}

func TestCancelEstablishedConnectionThroughStalledJump(t *testing.T) {
	target := startServer(t, func(s *testServer) { s.password = "target" })
	host, port := target.host()
	jump := startServer(t, func(s *testServer) {
		s.password = "jump"
		s.direct = net.JoinHostPort(host, itoa(port))
	})
	host, port = jump.host()
	relay := startDarkRelay(t, net.JoinHostPort(host, itoa(port)))
	host, port = relay.host()
	h := dial(t, target, func(config *Config) {
		config.ProxyJumps = []Endpoint{{Host: host, Port: port, User: "bastion"}}
	})
	defer h.conn.closeRoute() // release the harness even if cancellation stalls
	for _, password := range []string{"jump", "target"} {
		h.phase(PhaseHostKeyPrompt)
		h.conn.TrustHostKey(false)
		h.phase(PhasePasswordPrompt)
		h.conn.SubmitPassword(password)
	}
	h.phase(PhaseConnected)
	relay.dark.Store(true)
	h.conn.Cancel()
	select {
	case <-h.conn.Done():
	case <-time.After(5 * time.Second):
		t.Fatal("Cancel waited for the jump to acknowledge channel close")
	}
}
