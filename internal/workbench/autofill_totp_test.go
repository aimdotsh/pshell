// Adapted for pshell from Motty ea6afed under the Apache License, Version 2.0.

package workbench

import (
	"path/filepath"

	"testing"
	"time"

	"github.com/vivaui/viva/gfx"
	"pshell/internal/i18n"
	"pshell/internal/sshconn"
	"pshell/internal/vault"
)

func totpTerminals(t *testing.T) (*State, func(time.Duration)) {
	t.Helper()
	s := &State{messages: i18n.For(i18n.English), cellWidth: 8, cellHeight: 16, viewport: gfx.Size{Width: 800, Height: 500}}
	var elapsed time.Duration
	s.options.Now = func() time.Duration { return elapsed }
	s.options.WallNow = func() time.Time { return time.Unix(59, 0).Add(elapsed) }
	s.restoreAutofill(savedState{Autofill: []savedAutofill{
		{ID: "otp", Name: "Code", Pattern: "^Code:", Send: "otp", Enabled: true, Enter: true},
		{ID: "a", Name: "Select A", Pattern: "^Select:", Send: "text", Enabled: true, Enter: true, Scope: []string{"A"}},
		{ID: "b", Name: "Select B", Pattern: "^Select:", Send: "text", Enabled: true, Enter: true, Scope: []string{"B"}},
	}})
	v, err := vault.Open(filepath.Join(t.TempDir(), "vault.json"), &memKeys{})
	if err != nil {
		t.Fatal(err)
	}
	s.secrets.vault = v
	changes := []vault.Change{{Name: autofillSecretName(s.autofillRules.rules[1]), Value: "1"}, {Name: autofillSecretName(s.autofillRules.rules[2]), Value: "2"}}
	for i, label := range []string{"A", "B", "C"} {
		host := Host{CatalogID: label, Label: label, Protocol: protocolSSH}
		a := Session{ID: uint32(i + 1), host: host, endpoint: sshconn.Endpoint{Host: "gateway", Port: 22, User: "tester"}, term: newTerminal(80, 8)}
		a.term.shell = &fakeShell{}
		s.sessions = append(s.sessions, a)
		changes = append(changes, vault.Change{Name: otpName(host), Value: "otpauth://totp/" + label + "?secret=" + testOTPSeed})
	}
	if err := v.Apply(changes); err != nil {
		t.Fatal(err)
	}
	s.fitTerminals()
	return s, func(d time.Duration) {
		elapsed += d
		s.Wake()
	}
}

func confirmRule(t *testing.T, s *State, i int, line, id string) {
	t.Helper()
	a := &s.sessions[i]
	a.term.screen.Write([]byte("\r\n" + line))
	a.term.autofill.Retry(s.now())
	s.scanAutofill(a)
	if s.modal != modalAutofillConfirm || s.autofillRules.ask.rule.ID != id {
		t.Fatalf("expected confirmation for %s", id)
	}
	s.clickAutofillConfirm(hitAutofillAllow)
}

func TestAutofillTOTPSerializesAndRechecksPrompt(t *testing.T) {
	s, advance := totpTerminals(t)
	for i := 0; i < 3; i++ {
		confirmRule(t, s, i, "Code:", "otp")
	}
	a, b, c := s.sessions[0].term, s.sessions[1].term, s.sessions[2].term
	if a.shell.(*fakeShell).typed() == "" || b.totpWait == nil || c.totpWait == nil {
		t.Fatal("second and third sessions should wait")
	}
	c.screen.Write([]byte("\r\nShell:"))
	advance(time.Second)
	if b.shell.(*fakeShell).typed() != "359152\r" || c.shell.(*fakeShell).typed() != "" || c.totpWait != nil {
		t.Fatal("stale prompt or incorrect TOTP period")
	}
}
