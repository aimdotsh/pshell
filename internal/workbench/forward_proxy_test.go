package workbench

import (
	"bufio"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net"
	"strings"
	"testing"
	"time"

	"github.com/vivaui/viva/gfx"
	"pshell/internal/sshconn"
)

func TestForwardProxyCredentials(t *testing.T) {
	world, options := newWorld(t)
	s := newTestState(t, options)
	fake := connect(t, s, world)
	fake.set(func(status *sshconn.Status) { status.Phase = sshconn.PhaseConnected })
	s.Wake()
	addHTTPConnectForwardRule(t, s, "proxy", freePort(t))
	f := &s.forwards[0]
	s.openEditForwardID(f.ID)
	s.Click(hitForwardDialogAuth)
	e := &s.forwardEditor
	user, password := e.username, e.password
	if user == "" || len(password) < 16 {
		t.Fatal("missing generated credentials")
	}
	clickButton := func(label string) {
		t.Helper()
		canvas, _ := paintedTexts(s)
		hit, ok := hitByLabelRoleLast(canvas, label, gfx.RoleButton)
		if !ok {
			t.Fatalf("missing button %q", label)
		}
		canvas.BeginEventPass(hit.ID, gfx.ClickInfo{})
		s.Paint(canvas, gfx.Size{Width: 1400, Height: 900})
		canvas.EndEventPass()
		canvas.RunAfterPaint()
	}
	var copied string
	s.options.SetClipboardText = func(value string) error { copied = value; return nil }
	clickButton(s.messages.ForwardCopyUser)
	if copied != user {
		t.Fatal("wrong username copied")
	}
	clickButton(s.messages.ForwardCopyPassword)
	if copied != password {
		t.Fatal("wrong password copied")
	}
	clickButton(s.messages.ShowSecret)
	if !e.reveal {
		t.Fatal("password did not reveal")
	}
	const targets = "example.org:443, 10.0.0.0/8"
	replaceForwardField(s, hitForwardDialogAllowlist, targets)
	s.submitForwardDialog()
	if s.modal != modalNone {
		t.Fatal(s.forwardDialogError)
	}
	data, err := json.Marshal(s.snapshot())
	if err != nil || strings.Contains(string(data), user) || strings.Contains(string(data), password) {
		t.Fatal("unsafe snapshot")
	}
	restarted := newTestState(t, options)
	restored := restarted.forwards[0]
	config, msg := restarted.forwardProxyConfig(restored)
	if msg != "" || !restored.RequireAuth || restored.TargetAllowlist != targets || config.ProxyUsername != user || config.ProxyPassword != password || strings.Join(config.TargetAllowlist, ", ") != targets {
		t.Fatal("proxy settings did not round trip")
	}
	start := func() {
		s.toggleForwardByID(f.ID)
		if f.runner == nil {
			t.Fatal(f.lastError)
		}
	}
	defer f.stop()
	request := func(u, p, want string) {
		t.Helper()
		c, err := net.DialTimeout("tcp", f.runner.Status().ListenAddress, time.Second)
		if err != nil {
			t.Fatal(err)
		}
		defer c.Close()
		c.SetDeadline(time.Now().Add(2 * time.Second))
		fmt.Fprintf(c, "CONNECT blocked.example:443 HTTP/1.1\r\nHost: blocked.example:443\r\nProxy-Authorization: Basic %s\r\n\r\n", base64.StdEncoding.EncodeToString([]byte(u+":"+p)))
		readForwardHTTPConnectResponse(t, bufio.NewReader(c), want)
	}
	start()
	request(user, password, "HTTP/1.1 403 Forbidden")
	s.openEditForwardID(f.ID)
	clickButton(s.messages.ForwardRotate)
	nextUser, nextPassword := e.username, e.password
	if f.runner != nil || nextUser == user || nextPassword == password || len(nextPassword) < 16 {
		t.Fatal("rotation failed")
	}
	s.closeForwardDialog()
	start()
	request(user, password, "HTTP/1.1 407 Proxy Authentication Required")
	request(nextUser, nextPassword, "HTTP/1.1 403 Forbidden")
	id := f.ProxySecretID
	s.openEditForwardID(f.ID)
	s.Click(hitForwardDialogAuth)
	s.submitForwardDialog()
	if _, found, err := s.secrets.vault.Get(proxySecretName(id)); err != nil || found || f.RequireAuth || f.ProxySecretID != "" || f.TargetAllowlist != targets {
		t.Fatal("disabling auth must clear credentials and keep targets")
	}
}

func TestForwardProxyInvalidPolicy(t *testing.T) {
	_, options := newWorld(t)
	s := newTestState(t, options)
	addSOCKS5ForwardRule(t, s, "proxy", freePort(t))
	s = newTestState(t, options)
	f := &s.forwards[0]
	if f.RequireAuth || f.TargetAllowlist != "" {
		t.Fatal("unexpected policy for legacy rule")
	}
	s.openEditForwardID(f.ID)
	const bad = "localhost, *.bad.*"
	replaceForwardField(s, hitForwardDialogAllowlist, bad)
	s.submitForwardDialog()
	want := fmt.Sprintf(s.messages.ErrForwardTargetFmt, 2)
	if s.forwardDialogError != want || f.TargetAllowlist != "" {
		t.Fatal("invalid edit accepted")
	}
	s.closeForwardDialog()
	f.TargetAllowlist = bad
	s.toggleForwardByID(f.ID)
	if f.lastError != want || f.runner != nil || f.pending {
		t.Fatal("invalid policy did not block start")
	}
	f.TargetAllowlist = ""
	f.RequireAuth = true
	s.toggleForwardByID(f.ID)
	if f.lastError != s.messages.ErrForwardCredentials || f.pending || f.runner != nil {
		t.Fatal("missing credentials failed open")
	}
}
