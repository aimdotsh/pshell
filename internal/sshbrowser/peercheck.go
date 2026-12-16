package sshbrowser

import (
	"fmt"
	"net"
)

// verifyBrowserPeer reports whether the connection's other end belongs to the
// browser process or to one of its children. Chromium speaks SOCKS5 without a
// credential, so this — not a protocol handshake — is what keeps another local
// process from using the browser's private listener: the socket is attributed
// to its owning process, and anything outside the browser's process tree is
// closed before the proxy reads a byte.
func verifyBrowserPeer(conn net.Conn, rootPID int) error {
	owner, err := peerProcessID(conn)
	if err != nil {
		return fmt.Errorf("browser proxy client check: %w", err)
	}
	if owner == rootPID {
		return nil
	}
	pid, depth := owner, 0
	for pid > 0 {
		if depth >= maxProcessDepth {
			break
		}
		depth++
		parent, err := parentProcessID(pid)
		if err != nil || parent <= 0 {
			break
		}
		if parent == rootPID {
			return nil
		}
		pid = parent
	}
	return fmt.Errorf("browser proxy client check: connection is not from the browser process")
}

// maxProcessDepth bounds the walk up the parent chain. A browser is a child of
// this process; a few levels cover every child process a browser spawns.
const maxProcessDepth = 16
