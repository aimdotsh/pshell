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

// The name field fills the form only when the paste names an endpoint: a
// protocol, an account, a legal port, or an IP address. A plain name — and a
// name carrying a port that is not one — stays a name.
func TestHostPasteNamesEndpoint(t *testing.T) {
	for _, tc := range []struct {
		input string
		want  bool
	}{
		{"ssh://user@host:2222", true},
		{"user@192.168.1.10", true},
		{"rdp://host:3389", true},
		{"host:2222", true},
		{"192.168.1.10", true},
		{"[::1]", true},
		{"::1", true},
		{"生产服务器", false},
		{"myserver", false},
		{"prod-web-01", false},
		{"example.com", false},
		{"My connection", false},
		{"生产:主库", false},
		{"prod:web", false},
		{"host:bad", false},
		{"host:0", false},
		{"host:65536", false},
		{"server:", false},
	} {
		t.Run(tc.input, func(t *testing.T) {
			endpoint, ok := parseHostPaste(tc.input)
			if !ok {
				if tc.want {
					t.Fatalf("parseHostPaste(%q) did not parse an endpoint", tc.input)
				}
				return
			}
			if got := hostPasteNamesEndpoint(endpoint); got != tc.want {
				t.Fatalf("hostPasteNamesEndpoint(%q) = %t, want %t", tc.input, got, tc.want)
			}
		})
	}
}

func TestParseHostPasteSSHOptions(t *testing.T) {
	want := hostPaste{scheme: "ssh", user: "f007", address: "landan.heiyu.space", port: 1007, hasPort: true}
	for _, input := range []string{
		"ssh -p 1007 f007@landan.heiyu.space",
		"ssh f007@landan.heiyu.space -p 1007",
		"ssh -p1007 f007@landan.heiyu.space",
		"ssh -l f007 -p 1007 landan.heiyu.space",
		"ssh -p 1007 f007@landan.heiyu.space:1007",
	} {
		if got, ok := parseHostPaste(input); !ok || got != want {
			t.Errorf("parseHostPaste(%q) = %+v, %t, want %+v", input, got, ok, want)
		}
	}
	for _, input := range []string{
		"ssh -i key host", "ssh -o BatchMode=yes host", "ssh -J jump host",
		"ssh host uptime", "ssh -p 1007 host ls", "ssh -p 1007 host:22",
		"ssh -p bad host", "ssh -p 0 host", "ssh -p65536 host", "ssh host -p",
		"ssh -p 22", "ssh -l -p 22 host", "ssh -l alice bob@host",
		"ssh -p 22 -p 23 host", "ssh://host -p 22",
	} {
		if got, ok := parseHostPaste(input); ok {
			t.Errorf("parseHostPaste(%q) unexpectedly returned %+v", input, got)
		}
	}
}
