package portforward

import (
	"bufio"
	"context"
	"encoding/base64"
	"io"
	"net"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestTargetAllowlist(t *testing.T) {
	var policy proxyPolicy
	if !policy.allowsTarget("any.internal:123") {
		t.Fatal("empty allowlist denied target")
	}
	err := policy.configureProxy(Config{TargetAllowlist: []string{"Example.COM.:443", "*.lab.example", "10.0.0.0/8:22", "[fd00::/8]:80", "192.0.2.3", "2001:db8::1", "[::1]:22"}})
	if err != nil {
		t.Fatal(err)
	}
	for dest, want := range map[string]bool{
		"EXAMPLE.com.:443": true, "example.com:80": false, "a.example.com:443": false,
		"a.b.LAB.example.:22": true, "lab.example:22": false, "badlab.example:22": false, "a..lab.example:22": false, "bad\x00.lab.example:22": false,
		"10.1.2.3:22": true, "10.0.0.1:23": false, "11.0.0.1:22": false,
		"[fd12::1]:80": true, "[fd12::1]:443": false, "[fc00::1]:80": false,
		"192.0.2.3:80": true, "192.0.2.4:80": false, "[2001:db8::1]:443": true, "[::1]:22": true, "[::1]:23": false, "localhost:22": false,
	} {
		if got := policy.allowsTarget(dest); got != want {
			t.Errorf("allowsTarget(%q) = %v", dest, got)
		}
	}
}

func TestInvalidProxyOptions(t *testing.T) {
	reject := func(c Config) {
		t.Helper()
		c.ListenAddress = "127.0.0.1:0"
		c.Dial = (&net.Dialer{}).DialContext
		c.Listen = net.Listen
		if f, err := Start(c); err == nil {
			f.Close()
			t.Errorf("accepted invalid options for mode %d", c.Mode)
		}
	}
	for _, mode := range []Mode{ModeLocal, ModeRemote} {
		reject(Config{Mode: mode, Destination: "host:22", ProxyUsername: "u", ProxyPassword: "p"})
		reject(Config{Mode: mode, Destination: "host:22", TargetAllowlist: []string{"host"}})
	}
	for _, mode := range []Mode{ModeHTTPConnect, ModeSOCKS5} {
		reject(Config{Mode: mode, ProxyUsername: "u"})
		reject(Config{Mode: mode, ProxyPassword: "p"})
		for _, entry := range []string{"", "*", "*bad.example", "a..b", "a:0", "a:65536", "a:x", "10.0.0.0/33", "fd00::/8:22", "[::1]:", "999.0.0.1", "foo/bar", "bad host"} {
			t.Run(entry, func(t *testing.T) { reject(Config{Mode: mode, TargetAllowlist: []string{"ok", entry}}) })
		}
	}
	reject(Config{Mode: ModeSOCKS5, ProxyUsername: "u", ProxyPassword: strings.Repeat("x", 256)})
	reject(Config{Mode: ModeHTTPConnect, ProxyUsername: "u:x", ProxyPassword: "p"})
}

func policyClient(t *testing.T, mode Mode, wantDial bool) net.Conn {
	t.Helper()
	target := echoServer(t)
	var calls atomic.Int32
	f, err := Start(Config{
		Mode: mode, ListenAddress: "127.0.0.1:0",
		ProxyUsername: "user", ProxyPassword: "secret", TargetAllowlist: []string{"host:22"},
		Dial: func(ctx context.Context, network, address string) (net.Conn, error) {
			calls.Add(1)
			if address != "host:22" {
				t.Errorf("dialed %q", address)
			}
			return (&net.Dialer{}).DialContext(ctx, network, target.Addr().String())
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		f.Close()
		if n := calls.Load(); (wantDial && n != 1) || (!wantDial && n != 0) {
			t.Errorf("dial count = %d", calls.Load())
		}
	})
	c, err := net.Dial("tcp", f.Status().ListenAddress)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { c.Close() })
	if err := c.SetDeadline(time.Now().Add(3 * time.Second)); err != nil {
		t.Fatal(err)
	}
	if !wantDial {
		t.Cleanup(func() {
			if n, err := c.Read(make([]byte, 1)); n != 0 || err != io.EOF {
				t.Errorf("expected disconnect, read %d, %v", n, err)
			}
			waitFor(t, func(s Status) bool { return s.Active == 0 && s.LastError != nil }, f)
			msg := f.Status().LastError.Error()
			if strings.Contains(msg, "secret") || strings.Contains(msg, "wrong") {
				t.Error("credential in status")
			}
		})
	}
	return c
}

func TestSOCKS5ProxyPolicy(t *testing.T) {
	for _, tc := range []struct {
		name, password string
		port           uint16
	}{
		{"accepted", "secret", 22},
		{"bad password", "wrong", 22},
		{"denied target", "secret", 23},
		{"no password method", "", 22},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c := policyClient(t, ModeSOCKS5, tc.name == "accepted")
			if tc.password == "" {
				writeOneByteAtATime(t, c, []byte{5, 1, 0})
				readSOCKS5Response(t, c, []byte{5, 255})
				return
			}
			writeOneByteAtATime(t, c, []byte{5, 2, 0, 2})
			readSOCKS5Response(t, c, []byte{5, 2})
			writeOneByteAtATime(t, c, append([]byte{1, 4, 'u', 's', 'e', 'r', byte(len(tc.password))}, tc.password...))
			if tc.password != "secret" {
				readSOCKS5Response(t, c, []byte{1, 1})
				return
			}
			readSOCKS5Response(t, c, []byte{1, 0})
			writeOneByteAtATime(t, c, socks5ConnectRequest(socks5AddressDomain, []byte("host"), tc.port))
			if tc.port == 22 {
				readSOCKS5Response(t, c, socks5Reply(0))
			} else {
				readSOCKS5Response(t, c, socks5Reply(2))
			}
		})
	}
}

func TestHTTPConnectProxyPolicy(t *testing.T) {
	basic := func(pair string) string {
		return "proxy-authorization: bAsIc " + base64.StdEncoding.EncodeToString([]byte(pair)) + "\r\n"
	}
	valid := basic("user:secret")
	for _, tc := range []struct {
		name, target, headers string
		code                  int
	}{
		{"accepted", "host:22", valid, 200},
		{"missing", "host:22", "", 407},
		{"bad password", "host:22", basic("user:wrong"), 407},
		{"bad user", "host:22", basic("other:secret"), 407},
		{"duplicate", "host:22", valid + valid, 407},
		{"invalid", "host:22", "Proxy-Authorization: Basic !!!\r\n", 407},
		{"denied target", "other:22", valid, 403},
		{"auth first", "other:22", "", 407},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c := policyClient(t, ModeHTTPConnect, tc.code == 200)
			if _, err := io.WriteString(c, "CONNECT "+tc.target+" HTTP/1.1\r\n"+tc.headers+"\r\n"); err != nil {
				t.Fatal(err)
			}
			resp, err := http.ReadResponse(bufio.NewReader(c), &http.Request{Method: "CONNECT"})
			if err != nil {
				t.Fatal(err)
			}
			defer resp.Body.Close()
			if resp.StatusCode != tc.code {
				t.Fatalf("got %d, want %d", resp.StatusCode, tc.code)
			}
			if tc.code == 407 && !strings.HasPrefix(resp.Header.Get("Proxy-Authenticate"), "Basic ") {
				t.Error("missing Basic challenge")
			}
		})
	}
}
