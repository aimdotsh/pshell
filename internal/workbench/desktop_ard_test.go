package workbench

import "testing"

func TestARDTargetSSHTunnel(t *testing.T) {
	tunnel := &fakeConn{}
	for _, tc := range []struct {
		name    string
		request desktopRequest
		want    bool
	}{
		{"direct", desktopRequest{}, false},
		{"configured without active tunnel", desktopRequest{ViaSSH: true}, false},
		{"unspecified tunnel", desktopRequest{Tunnel: tunnel}, false},
		{"target loopback", desktopRequest{Tunnel: tunnel, ViaSSH: true}, true},
		{"jump", desktopRequest{Tunnel: tunnel, ViaSSH: true, TunnelTarget: true}, false},
		{"relay", desktopRequest{Tunnel: tunnel, ViaSSH: true, TunnelRelay: "relay"}, false},
	} {
		if got := tc.request.targetSSHTunnel(); got != tc.want {
			t.Errorf("%s: got %v, want %v", tc.name, got, tc.want)
		}
	}
}
