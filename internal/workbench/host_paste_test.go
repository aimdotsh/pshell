package workbench

import "testing"

func TestParseHostPaste(t *testing.T) {
	for _, tc := range []struct {
		input string
		want  hostPaste
	}{
		{"ssh root@192.168.31.5", hostPaste{scheme: "ssh", user: "root", address: "192.168.31.5"}},
		{"root@host:2222", hostPaste{user: "root", address: "host", port: 2222, hasPort: true}},
		{"ssh://root@host:2222", hostPaste{scheme: "ssh", user: "root", address: "host", port: 2222, hasPort: true}},
		{"host:2222", hostPaste{address: "host", port: 2222, hasPort: true}},
		{" example.org ", hostPaste{address: "example.org"}},
		{"49.233.87.45", hostPaste{address: "49.233.87.45"}},
		{"[::1]:2222", hostPaste{address: "::1", port: 2222, hasPort: true}},
		{"ssh://root@[::1]:2222", hostPaste{scheme: "ssh", user: "root", address: "::1", port: 2222, hasPort: true}},
		{"2001:db8::22", hostPaste{address: "2001:db8::22"}},
		{"host:0", hostPaste{address: "host", hasPort: true}},
		{"host:65536", hostPaste{address: "host", hasPort: true}},
		{"host:bad", hostPaste{address: "host", hasPort: true}},
		{"host:1", hostPaste{address: "host", port: 1, hasPort: true}},
		{"host:65535", hostPaste{address: "host", port: 65535, hasPort: true}},
	} {
		t.Run(tc.input, func(t *testing.T) {
			if got, ok := parseHostPaste(tc.input); !ok || got != tc.want {
				t.Fatalf("parseHostPaste = %+v, %t, want %+v", got, ok, tc.want)
			}
		})
	}
	for _, scheme := range []string{"ssh", "telnet", "vnc", "rdp", "mosh"} {
		for _, separator := range []string{" ", "://"} {
			input := scheme + separator + "admin@host:2222"
			t.Run(input, func(t *testing.T) {
				want := hostPaste{scheme: scheme, user: "admin", address: "host", port: 2222, hasPort: true}
				if got, ok := parseHostPaste(input); !ok || got != want {
					t.Fatalf("parseHostPaste = %+v, %t, want %+v", got, ok, want)
				}
			})
		}
	}
	for _, invalid := range []string{"", "ssh://root@:22", "unknown://host", "not an endpoint", "ssh://host/path", "[invalid]:22", "host:1:2", "ssh://user:password@host"} {
		t.Run(invalid, func(t *testing.T) {
			if _, ok := parseHostPaste(invalid); ok {
				t.Fatal("unexpectedly parsed invalid endpoint")
			}
		})
	}
}
