// Created for pshell in 2026 under the Apache License, Version 2.0.

package rdp

import (
	"encoding/binary"
	"testing"

	"pshell/internal/rdpcore/protocol/sec"
	"pshell/internal/rdpcore/protocol/x224"
)

// 验证 CredSSP (Hybrid / HybridEx) 握手后编码 ClientInfo 时跳过 INFO_AUTOLOGON，而普通 TLS / Standard RDP Security 仍携带 INFO_AUTOLOGON。
func TestClientInfoSkipsAutologonAfterCredSSP(t *testing.T) {
	withAutologon := sec.EncodeClientInfo(&sec.ClientInfo{
		Username:      "Administrator",
		Password:      "secret",
		SkipAutologon: false,
	})
	flagsStd := binary.LittleEndian.Uint32(withAutologon[4:8])
	if flagsStd&sec.InfoAutologon == 0 || flagsStd&sec.InfoLogonNotify == 0 {
		t.Fatalf("standard ClientInfo flags = 0x%08X, want InfoAutologon and InfoLogonNotify set", flagsStd)
	}

	afterCredSSP := sec.EncodeClientInfo(&sec.ClientInfo{
		Username:      "Administrator",
		Password:      "secret",
		SkipAutologon: (x224.ProtocolHybrid & (x224.ProtocolHybrid | x224.ProtocolHybridEx)) != 0,
	})
	flagsHybrid := binary.LittleEndian.Uint32(afterCredSSP[4:8])
	if flagsHybrid&sec.InfoAutologon != 0 {
		t.Fatalf("CredSSP ClientInfo flags = 0x%08X, want InfoAutologon cleared", flagsHybrid)
	}
	if flagsHybrid&sec.InfoLogonNotify == 0 {
		t.Fatalf("CredSSP ClientInfo flags = 0x%08X, want InfoLogonNotify kept", flagsHybrid)
	}
}
