package rdp

import (
	"encoding/binary"
	"testing"
)

func TestVirtualChannelReassemblyAccountsForReservedCapacity(t *testing.T) {
	const channelID = 1004
	var delivered []string
	client := &Client{
		log:          discardLogger,
		channelMap:   map[uint16]string{channelID: "test"},
		vcReassembly: make(map[uint16][]byte),
	}
	client.registerChannelHandler("test", func(_ uint16, payload []byte) {
		delivered = append(delivered, string(payload))
	})
	send := func(total, flags uint32, payload string) {
		header := binary.LittleEndian.AppendUint32(nil, total)
		header = binary.LittleEndian.AppendUint32(header, flags)
		client.handleVirtualChannelData(channelID, append(header, payload...))
	}
	send(4, 1, "a")
	if client.vcReassemblyTotal != 4 {
		t.Fatalf("reserved %d bytes, want 4", client.vcReassemblyTotal)
	}
	send(4, 0, "b")
	send(4, 2, "cd")
	if len(delivered) != 1 || delivered[0] != "abcd" || client.vcReassemblyTotal != 0 {
		t.Fatalf("delivered %q with %d bytes still reserved", delivered, client.vcReassemblyTotal)
	}

	send(4, 1, "a")
	send(4, 2, "b") // incomplete final fragment
	if len(delivered) != 1 || client.vcReassemblyTotal != 0 || len(client.vcReassembly) != 0 {
		t.Fatalf("delivered %q with %d bytes still reserved after invalid fragment", delivered, client.vcReassemblyTotal)
	}
}
