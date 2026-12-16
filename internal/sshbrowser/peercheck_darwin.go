//go:build darwin

package sshbrowser

import (
	"errors"
	"fmt"
	"net"
	"os/exec"
	"strconv"
	"strings"
)

// browserPeerCheckSupported reports whether this build can attribute a client
// socket to its owning process. macOS keeps socket ownership out of its
// sysctl tables, so the check borrows lsof, which reads the kernel per-process
// file tables.
func browserPeerCheckSupported() bool {
	if _, err := exec.LookPath("lsof"); err != nil {
		return false
	}
	if _, err := exec.LookPath("ps"); err != nil {
		return false
	}
	return true
}

// peerProcessID names the process that owns the socket at the connection's
// other end: the lsof entry whose local end is the address our accepted
// connection calls its peer.
func peerProcessID(conn net.Conn) (int, error) {
	remote, ok := conn.RemoteAddr().(*net.TCPAddr)
	if !ok {
		return 0, errors.New("the client connection is not TCP")
	}
	output, err := exec.Command("lsof", "-a", "-nP", "-w",
		"-iTCP:"+strconv.Itoa(remote.Port), "-sTCP:ESTABLISHED", "-Fpn").Output()
	if err != nil {
		return 0, fmt.Errorf("socket ownership could not be read: %w", err)
	}
	want := "TCP " + net.JoinHostPort(remote.IP.String(), strconv.Itoa(remote.Port)) + "->"
	pid := 0
	for _, line := range strings.Split(string(output), "\n") {
		if line == "" {
			continue
		}
		switch line[0] {
		case 'p':
			pid, _ = strconv.Atoi(line[1:])
		case 'n':
			if pid > 0 && strings.HasPrefix(line[1:], want) {
				return pid, nil
			}
		}
	}
	return 0, errors.New("no process owns the client socket")
}

func parentProcessID(pid int) (int, error) {
	output, err := exec.Command("ps", "-o", "ppid=", "-p", strconv.Itoa(pid)).Output()
	if err != nil {
		return 0, err
	}
	return strconv.Atoi(strings.TrimSpace(string(output)))
}
