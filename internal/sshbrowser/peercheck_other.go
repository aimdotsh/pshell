//go:build !(linux || windows || darwin)

package sshbrowser

import (
	"errors"
	"net"
)

// browserPeerCheckSupported reports whether this build can attribute a client
// socket to its owning process. Without that attribution the browser's private
// listener could not tell the browser from another local process, so the
// feature stays off rather than opening an unguarded proxy.
func browserPeerCheckSupported() bool { return false }

func peerProcessID(net.Conn) (int, error) {
	return 0, errors.New("socket ownership cannot be read on this platform")
}

func parentProcessID(int) (int, error) {
	return 0, errors.New("socket ownership cannot be read on this platform")
}
