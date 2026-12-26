// Modified for pshell in 2026 under the Apache License, Version 2.0.

package sshbrowser

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"slices"
	"strings"
	"testing"
	"time"

	"pshell/internal/portforward"
)

func TestFindBrowserHonorsTheChosenFamily(t *testing.T) {
	acceptAll := func(path string) (string, error) { return path, nil }
	for _, test := range []struct {
		family Family
		marker string
	}{
		{family: FamilyAuto, marker: "chrome"},
		{family: FamilyChrome, marker: "chrome"},
		{family: FamilyEdge, marker: "edge"},
		{family: FamilyChromium, marker: "chromium"},
	} {
		path, err := findBrowserWith(test.family, acceptAll)
		if err != nil {
			t.Fatalf("family %q: %v", test.family, err)
		}
		if !strings.Contains(strings.ToLower(path), test.marker) {
			t.Fatalf("family %q resolved %q, want a %s browser", test.family, path, test.marker)
		}
	}
}

func TestFindBrowserDoesNotFallBackToAnotherFamily(t *testing.T) {
	onlyChrome := func(path string) (string, error) {
		lower := strings.ToLower(path)
		if strings.Contains(lower, "chrome") && !strings.Contains(lower, "chromium") {
			return path, nil
		}
		return "", exec.ErrNotFound
	}
	if _, err := findBrowserWith(FamilyEdge, onlyChrome); !errors.Is(err, ErrBrowserNotFound) {
		t.Fatalf("chosen Edge with only Chrome installed = %v, want ErrBrowserNotFound", err)
	}
}

func TestParseFamilyFallsBackToAutomatic(t *testing.T) {
	for value, want := range map[string]Family{
		"":         FamilyAuto,
		"chrome":   FamilyChrome,
		" edge ":   FamilyEdge,
		"chromium": FamilyChromium,
		"firefox":  FamilyAuto,
	} {
		if got := ParseFamily(value); got != want {
			t.Fatalf("ParseFamily(%q) = %q, want %q", value, got, want)
		}
	}
}

func TestChromiumRoutesOAuthRedirectThroughSOCKS(t *testing.T) {
	if os.Getenv("PSHELL_TEST_SSH_BROWSER") != "1" {
		t.Skip("set PSHELL_TEST_SSH_BROWSER=1 to test with an installed Chromium browser")
	}
	path, err := findBrowser(FamilyAuto)
	if err != nil {
		t.Fatal(err)
	}
	var callbackAddress string
	server := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/authorize" {
			http.Redirect(w, r, "http://"+callbackAddress+"/callback?code=fixture", http.StatusFound)
			return
		}
		if r.URL.Path != "/callback" || r.URL.Query().Get("code") != "fixture" {
			http.NotFound(w, r)
			return
		}
		fmt.Fprint(w, "<html><body>remote-oauth-callback</body></html>")
	}))
	defer server.Close()
	_, port, err := net.SplitHostPort(server.Listener.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	callbackAddress = net.JoinHostPort("localhost", port)
	server.Start()
	destinations := make(chan string, 64)
	guard := &clientGuard{}
	forward, err := portforward.Start(portforward.Config{
		ListenAddress: "127.0.0.1:0",
		Mode:          portforward.ModeSOCKS5,
		Policy:        portforward.BrowserPolicy(),
		VerifyPeer:    guard.verify,
		Dial: func(ctx context.Context, network, address string) (net.Conn, error) {
			switch address {
			case "authorize.invalid:80", callbackAddress:
				destinations <- address
				return (&net.Dialer{}).DialContext(ctx, network, server.Listener.Addr().String())
			default:
				return nil, fmt.Errorf("unexpected destination %s", address)
			}
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	proxy := forward.Status().ListenAddress
	defer forward.Close()
	// A local process that is not the browser is closed before the handshake.
	rejected := func(when string) {
		t.Helper()
		client, err := net.DialTimeout("tcp", proxy, time.Second)
		if err != nil {
			if when == "after close" {
				return // the listener is gone: nothing to reject
			}
			t.Fatalf("%s: the listener was already gone: %v", when, err)
		}
		defer client.Close()
		_ = client.SetReadDeadline(time.Now().Add(2 * time.Second))
		var reply [16]byte
		if _, err := client.Read(reply[:]); err == nil {
			t.Fatalf("%s: a client outside the browser process was answered", when)
		}
	}
	rejected("before the browser")
	args := browserArgs(t.TempDir(), proxy)
	args = append(args[:len(args)-1], "--headless", "--disable-gpu", "--dump-dom", "http://authorize.invalid/authorize")
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, path, args...)
	var output bytes.Buffer
	cmd.Stdout, cmd.Stderr = &output, &output
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	guard.set(cmd.Process.Pid)
	waitErr := cmd.Wait()
	if waitErr != nil || !strings.Contains(output.String(), "<body>remote-oauth-callback</body>") {
		t.Fatalf("browser=%q err=%v output=%s", path, waitErr, output.String())
	}
	rejected("after the browser")
	forward.Close()
	close(destinations)
	var seen []string
	for destination := range destinations {
		seen = append(seen, destination)
	}
	if !slices.Contains(seen, "authorize.invalid:80") || !slices.Contains(seen, callbackAddress) {
		t.Fatalf("proxy destinations = %v", seen)
	}
	rejected("after close")
	t.Logf("browser %s sent %v through the proxy", path, seen)
}

func TestBrowserPeerCheckRestrictsClientProcesses(t *testing.T) {
	if !browserPeerCheckSupported() {
		t.Skip("socket ownership cannot be read on this platform")
	}
	server, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer server.Close()
	connected := make(chan net.Conn, 1)
	go func() {
		connection, err := server.Accept()
		if err != nil {
			return
		}
		connected <- connection
	}()
	client, err := net.Dial("tcp", server.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()
	connection, err := waitConn(t, connected)
	if err != nil {
		t.Fatal(err)
	}
	defer connection.Close()
	// This test process owns both ends of the loopback connection, so it is the
	// browser the guard knows; no other root can claim it.
	if err := verifyBrowserPeer(connection, os.Getpid()); err != nil {
		t.Fatalf("the browser process itself was refused: %v", err)
	}
	if err := verifyBrowserPeer(connection, 0x7ffffff); err == nil {
		t.Fatal("a process outside the browser was accepted")
	}
}

func waitConn(t testing.TB, connected <-chan net.Conn) (net.Conn, error) {
	t.Helper()
	deadline := time.Now().Add(time.Second)
	for time.Now().Before(deadline) {
		select {
		case connection := <-connected:
			return connection, nil
		default:
			time.Sleep(time.Millisecond)
		}
	}
	return nil, errors.New("the loopback connection was not accepted")
}

func TestBrowserArgumentsCarryNoCredential(t *testing.T) {
	args := browserArgs(t.TempDir(), "127.0.0.1:1080")
	joined := strings.Join(args, " ")
	if strings.Contains(joined, "@") {
		t.Fatalf("the browser arguments carry a credential: %v", args)
	}
	if !strings.Contains(joined, "--proxy-server=socks5://127.0.0.1:1080") {
		t.Fatalf("the browser arguments do not name the loopback proxy: %v", args)
	}
}

func TestTheBrowserProxyCarriesNoCredential(t *testing.T) {
	policy := browserPolicy()
	if policy.Username != "" || policy.Password != "" {
		t.Fatal("the browser's proxy carries a credential Chromium cannot send")
	}
	if err := portforward.ValidatePolicy(portforward.ModeSOCKS5, policy); err != nil {
		t.Fatalf("the browser's proxy policy is refused: %v", err)
	}
}
