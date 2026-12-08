//go:build linux

package sshbrowser

import (
	"errors"
	"fmt"
	"net"
	"os"
	"strconv"
	"strings"
)

// browserPeerCheckSupported reports whether this build can attribute a client
// socket to its owning process.
func browserPeerCheckSupported() bool { return true }

// peerProcessID names the process that owns the socket at the connection's
// other end. The kernel keeps that socket in /proc/net/tcp with its inode, and
// the process that owns it holds the inode in its open file descriptors; both
// are readable for the user's own processes, which is what the browser and
// every process that could borrow its proxy are.
func peerProcessID(conn net.Conn) (int, error) {
	local, ok := conn.LocalAddr().(*net.TCPAddr)
	if !ok {
		return 0, errors.New("the client connection is not TCP")
	}
	remote, ok := conn.RemoteAddr().(*net.TCPAddr)
	if !ok {
		return 0, errors.New("the client connection is not TCP")
	}
	inode, err := establishedInode(local, remote)
	if err != nil {
		return 0, err
	}
	return processForSocketInode(inode)
}

// establishedInode finds the kernel inode of the client's socket: the row whose
// local end is the address our accepted connection calls its peer, and whose
// remote end is this listener.
func establishedInode(local, remote *net.TCPAddr) (string, error) {
	for _, table := range []string{"/proc/net/tcp", "/proc/net/tcp6"} {
		data, err := os.ReadFile(table)
		if err != nil {
			continue
		}
		lines := strings.Split(string(data), "\n")
		for _, line := range lines[1:] {
			fields := strings.Fields(line)
			if len(fields) < 10 || fields[3] != establishedState {
				continue
			}
			localIP, localPort, err := parseProcAddress(fields[1])
			if err != nil {
				continue
			}
			remoteIP, remotePort, err := parseProcAddress(fields[2])
			if err != nil {
				continue
			}
			if localPort == remote.Port && remotePort == local.Port &&
				localIP.Equal(remote.IP) && remoteIP.Equal(local.IP) {
				return fields[9], nil
			}
		}
	}
	return "", errors.New("the client socket is no longer in the kernel tables")
}

const establishedState = "01"

// parseProcAddress reads one "hex-address:port" entry of /proc/net/tcp. The
// kernel writes each 4-byte word of the address in little-endian order.
func parseProcAddress(field string) (net.IP, int, error) {
	host, port, ok := strings.Cut(field, ":")
	if !ok {
		return nil, 0, fmt.Errorf("malformed kernel address %q", field)
	}
	raw, err := hexWords(host)
	if err != nil {
		return nil, 0, err
	}
	value, err := strconv.ParseUint(port, 16, 16)
	if err != nil {
		return nil, 0, fmt.Errorf("malformed kernel port %q", port)
	}
	return net.IP(raw), int(value), nil
}

func hexWords(hex string) ([]byte, error) {
	out := make([]byte, len(hex)/2)
	for index := range out {
		value, err := strconv.ParseUint(hex[index*2:index*2+2], 16, 8)
		if err != nil {
			return nil, fmt.Errorf("malformed kernel address %q", hex)
		}
		out[index] = byte(value)
	}
	for index := 0; index+4 <= len(out); index += 4 {
		out[index], out[index+3] = out[index+3], out[index]
		out[index+1], out[index+2] = out[index+2], out[index+1]
	}
	return out, nil
}

// processForSocketInode walks the open file descriptors of this user's
// processes for the one that holds the socket.
func processForSocketInode(inode string) (int, error) {
	entries, err := os.ReadDir("/proc")
	if err != nil {
		return 0, err
	}
	target := "socket:[" + inode + "]"
	for _, entry := range entries {
		pid, err := strconv.Atoi(entry.Name())
		if err != nil {
			continue
		}
		descriptors, err := os.ReadDir("/proc/" + entry.Name() + "/fd")
		if err != nil {
			continue // another user's process, or one that has just gone
		}
		for _, descriptor := range descriptors {
			link, err := os.Readlink("/proc/" + entry.Name() + "/fd/" + descriptor.Name())
			if err == nil && link == target {
				return pid, nil
			}
		}
	}
	return 0, errors.New("no process of this user owns the client socket")
}

// parentProcessID reads the fourth field of /proc/pid/stat, which follows the
// process name that may itself contain spaces.
func parentProcessID(pid int) (int, error) {
	data, err := os.ReadFile("/proc/" + strconv.Itoa(pid) + "/stat")
	if err != nil {
		return 0, err
	}
	stat := string(data)
	if end := strings.LastIndex(stat, ")"); end >= 0 {
		fields := strings.Fields(stat[end+1:])
		if len(fields) >= 2 {
			return strconv.Atoi(fields[1])
		}
	}
	return 0, errors.New("malformed process status")
}
