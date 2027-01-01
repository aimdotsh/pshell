// Adapted for pshell from Motty ea6afed under the Apache License, Version 2.0.

package workbench

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"

	"time"

	"pshell/internal/autofill"
	"pshell/internal/otp"
	"pshell/internal/sshconn"
)

// Two saved hosts can use the same seed under different vault names. Match
// the decoded key and generator settings, not the labels or the current code.
type totpAccount struct {
	endpoint       sshconn.Endpoint
	key            [32]byte
	algorithm      string
	digits, period int
}

// Only the window thread accesses these, including across windows in a Group.
type totpWindows struct {
	salt []byte
	used map[totpAccount]time.Time
}

func (state *State) totpWindows() *totpWindows {
	if group := state.options.Group; group != nil {
		return &group.totp
	}
	return &state.autofillRules.totp
}

func (w *totpWindows) account(endpoint sshconn.Endpoint, secret otp.Secret) totpAccount {
	if w.used == nil {
		w.used = make(map[totpAccount]time.Time)
		w.salt = make([]byte, 32)
		rand.Read(w.salt)
	}
	mac := hmac.New(sha256.New, w.salt)
	mac.Write(secret.Key)
	a := totpAccount{endpoint: endpoint, algorithm: secret.Algorithm, digits: secret.Digits, period: secret.Period}
	copy(a.key[:], mac.Sum(nil))
	return a
}

type totpWait struct {
	rule    *autofill.Rule
	shell   Shell
	account totpAccount
	row     uint64
	version uint32
	due     time.Duration
	stop    func()
}

func (t *terminal) cancelTOTPWait() {
	if w := t.totpWait; w != nil {
		if w.stop != nil {
			w.stop()
		}
		t.totpWait = nil
	}
}

// A wake only asks the UI to inspect the prompt after draining pending output.
// No code, secret, or shell write is captured by the timer.
func (state *State) advanceTOTPWait(session *Session) {
	t := session.term
	w := t.totpWait
	if state.now() < w.due {
		return
	}
	t.cancelTOTPWait()
	if t.shell != w.shell || t.ended || t.autofill.HasInput() || t.preedit.Composing || t.screen.Modes().AltScreen || t.screen.ViewOffset() != 0 || !t.autofill.Allowed(autofillApprovalKey(w.rule)) {
		return
	}
	y := t.screen.Cursor().Y
	row := t.screen.Row(y)
	if row.ID != w.row || row.Version != w.version || !w.rule.Matches(t.screen.RowText(y)) {
		return
	}
	for _, r := range state.autofillRules.rules {
		if r == w.rule && r.Enabled && r.Send == autofill.SendOTP && r.AppliesTo(session.host.Label, session.host.Group) {
			state.sendOTPAnswer(session, r, &w.account)
			return
		}
	}
}

func (state *State) sendOTPAnswer(session *Session, rule *autofill.Rule, expected *totpAccount) vaultResult {
	if state.appendOTPEnabled(session.host, session.endpoint, session.role) {
		return vaultMissing
	}
	name := state.otpSecretName(session)
	raw, result := state.vaultSecret(name)
	if result != vaultFound {
		return result
	}
	secret, err := otp.Parse(raw)
	if err != nil {
		return vaultMissing
	}
	now := state.options.WallNow()
	if secret.Kind == otp.HOTP {
		if expected != nil {
			return vaultMissing
		}
		if err := state.secrets.vault.Set(name, secret.Next().String()); err != nil {
			return vaultMissing
		}
		state.writeAutofill(session, rule, secret.Code(now))
		return vaultFound
	}
	windows := state.totpWindows()
	account := windows.account(session.endpoint, secret)
	if expected != nil && *expected != account {
		return vaultMissing
	}
	for key, until := range windows.used {
		if !until.After(now) {
			delete(windows.used, key)
		}
	}
	if until, used := windows.used[account]; used {
		t := session.term
		t.cancelTOTPWait()
		row := t.screen.Row(t.screen.Cursor().Y)
		delay := until.Sub(now)
		t.totpWait = &totpWait{rule: rule, shell: t.shell, account: account, row: row.ID, version: row.Version, due: state.now() + delay, stop: state.scheduleWake(delay)}
		state.status = state.messages.Autofill.WaitTOTP
	} else if state.writeAutofill(session, rule, secret.Code(now)) {
		windows.used[account] = now.Add(secret.Remaining(now))
	}
	return vaultFound
}
