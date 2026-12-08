//go:build windows

package sshbrowser

import (
	"encoding/binary"
	"errors"
	"fmt"
	"net"
	"unsafe"

	"golang.org/x/sys/windows"
)

// browserPeerCheckSupported reports whether this build can attribute a client
// socket to its owning process.
func browserPeerCheckSupported() bool { return true }

var (
	iphlpapi                = windows.NewLazySystemDLL("iphlpapi.dll")
	procGetExtendedTCPTable = iphlpapi.NewProc("GetExtendedTcpTable")
)

// tcpTableOwnerPIDAll is TCP_TABLE_OWNER_PID_ALL: every TCP endpoint with the
// process that owns it.
const tcpTableOwnerPIDAll = 4

// mibTCPRowOwnerPID is one 24-byte row of that table.
const mibTCPRowOwnerPID = 24

// peerProcessID names the process that owns the socket at the connection's
// other end, from the kernel's table of TCP endpoints and their owners.
func peerProcessID(conn net.Conn) (int, error) {
	local, ok := conn.LocalAddr().(*net.TCPAddr)
	if !ok {
		return 0, errors.New("the client connection is not TCP")
	}
	remote, ok := conn.RemoteAddr().(*net.TCPAddr)
	if !ok {
		return 0, errors.New("the client connection is not TCP")
	}
	table, err := tcpOwnerTable()
	if err != nil {
		return 0, err
	}
	entries := int(binary.LittleEndian.Uint32(table[0:4]))
	for index := 0; index < entries; index++ {
		row := table[4+index*mibTCPRowOwnerPID:][:mibTCPRowOwnerPID]
		rowLocalIP := row[4:8]
		rowLocalPort := binary.BigEndian.Uint16(row[8:10])
		rowRemoteIP := row[12:16]
		rowRemotePort := binary.BigEndian.Uint16(row[16:18])
		// The client socket's local end is the address our accepted connection
		// calls its peer, and its remote end is this listener.
		if rowLocalPort == uint16(remote.Port) && rowRemotePort == uint16(local.Port) &&
			string(rowLocalIP) == string(remote.IP.To4()) && string(rowRemoteIP) == string(local.IP.To4()) {
			return int(binary.LittleEndian.Uint32(row[20:24])), nil
		}
	}
	return 0, errors.New("the client socket is no longer in the kernel tables")
}

func tcpOwnerTable() ([]byte, error) {
	var size uint32
	ret, _, _ := procGetExtendedTCPTable.Call(0, uintptr(unsafe.Pointer(&size)), 0,
		uintptr(windows.AF_INET), tcpTableOwnerPIDAll, 0)
	if ret == 0 || size == 0 {
		return nil, fmt.Errorf("the kernel TCP table could not be sized (status %d)", ret)
	}
	table := make([]byte, size)
	ret, _, _ = procGetExtendedTCPTable.Call(0, uintptr(unsafe.Pointer(&table[0])), uintptr(size),
		uintptr(windows.AF_INET), tcpTableOwnerPIDAll, 0)
	if ret != 0 {
		return nil, fmt.Errorf("the kernel TCP table could not be read (status %d)", ret)
	}
	return table, nil
}

// parentProcessID looks the pid up in the snapshot of every process, which
// carries its parent's id.
func parentProcessID(pid int) (int, error) {
	snapshot, err := windows.CreateToolhelp32Snapshot(windows.TH32CS_SNAPPROCESS, 0)
	if err != nil {
		return 0, err
	}
	defer windows.CloseHandle(snapshot)
	entry := windows.ProcessEntry32{Size: uint32(unsafe.Sizeof(windows.ProcessEntry32{}))}
	if err := windows.Process32First(snapshot, &entry); err != nil {
		return 0, err
	}
	for {
		if int(entry.ProcessID) == pid {
			return int(entry.ParentProcessID), nil
		}
		if err := windows.Process32Next(snapshot, &entry); err != nil {
			return 0, errors.New("the client process has already gone")
		}
	}
}
