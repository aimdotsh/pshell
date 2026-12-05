package workbench

import "testing"

func TestSmartHostPasteConnection(t *testing.T) {
	for _, tc := range []struct {
		input         string
		current, want hostConnectionType
	}{
		{"host:22", connectionRDP, connectionSSH},
		{"host:23", connectionSSH, connectionTelnet},
		{"host:3389", connectionSSH, connectionRDP},
		{"host:5899", connectionSSH, connectionSSH},
		{"host:5900", connectionSSH, connectionVNC},
		{"host:5901", connectionSSH, connectionVNC},
		{"host:5999", connectionSSH, connectionVNC},
		{"host:6000", connectionSSH, connectionSSH},
		{"host:59999", connectionSSH, connectionSSH},
		{"host:60000", connectionSSH, connectionMosh},
		{"host:61000", connectionSSH, connectionMosh},
		{"host:61001", connectionSSH, connectionSSH},
		{"host:22", connectionMosh, connectionMosh},
		{"host:2222", connectionRDP, connectionRDP},
		{"host", connectionRDP, connectionRDP},
		{"host:nan", connectionRDP, connectionRDP},
		{"ssh://root@host:5901", connectionVNC, connectionSSH},
	} {
		t.Run(tc.input+"/"+defaultPortText(tc.current.protocol()), func(t *testing.T) {
			endpoint, ok := parseHostPaste(tc.input)
			if !ok {
				t.Fatal("failed to parse test endpoint")
			}
			if got := hostPasteConnection(endpoint, tc.current); got != tc.want {
				t.Fatalf("connection = %v, want %v", got, tc.want)
			}
		})
	}
}
