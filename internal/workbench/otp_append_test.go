// Modified for pshell in 2026 under the Apache License, Version 2.0.

package workbench

import (
	"context"
	"testing"
	"time"

	"github.com/vivaui/viva/gfx"
	"pshell/internal/desktop"
	rdpdesktop "pshell/internal/desktop/rdp"
	"pshell/internal/otp"
	"pshell/internal/sshconn"
)

// Synthetic values the tests use throughout; none of them is a real credential,
// and no failure message prints any of them.
const (
	testAppendPassword = "synthetic-secret-1"
	testTargetPassword = "{{SECRET_ih89h9du}}"
	// testOTPSeedOther is another base32 seed, so a replacement can be told apart
	// from what it replaced.
	testOTPSeedOther = "JBSWY3DPEHPK3PXP"
	// testHOTPSeed is a counter-based seed: the append path must leave it alone.
	testHOTPSeed = "otpauth://hotp/Prod:deploy?secret=" + testOTPSeed + "&counter=3"
)

// stepClock is a clock that moves a whole TOTP window on command, so a retry can
// prove it generated a new code.
type stepClock struct{ unix int64 }

func (clock *stepClock) Now() time.Time { return time.Unix(clock.unix, 0) }

func codeAt(t *testing.T, unix int64) string {
	t.Helper()
	return mustParse(t, testOTPSeed).Code(time.Unix(unix, 0))
}

// expectAnswers reports whether the connection was sent exactly the expected
// answers. The failure names the round and the count, never the answers.
func expectAnswers(t *testing.T, got, want []string, what string) {
	t.Helper()
	if len(got) != len(want) {
		t.Fatalf("%s: sent %d answers, want %d", what, len(got), len(want))
	}
	for index := range want {
		if got[index] != want[index] {
			t.Fatalf("%s: answer %d did not match the round's own question", what, index+1)
		}
	}
}

// sentAnswers copies what a connection was sent, without printing any of it.
func sentAnswers(fake *fakeConn) []string {
	fake.mu.Lock()
	defer fake.mu.Unlock()
	return append([]string(nil), fake.passwords...)
}

// vaultHolds reports whether the vault keeps the expected value under name, and
// says only whether it does.
func vaultHolds(t *testing.T, state *State, name, want string) bool {
	t.Helper()
	value, found, err := state.secrets.vault.Get(name)
	return err == nil && found && value == want
}

func mustParse(t *testing.T, seed string) otp.Secret {
	t.Helper()
	secret, err := otp.Parse(seed)
	if err != nil {
		t.Fatal(err)
	}
	return secret
}

// askForQuestion sets the connection's status like a server asking one secret
// question with its own wording.
func askForQuestion(state *State, fake *fakeConn, attempt int, question string) {
	fake.set(func(s *sshconn.Status) {
		s.Phase, s.Attempt = sshconn.PhasePasswordPrompt, attempt
		s.Questions = []sshconn.Question{{Text: question, Secret: true}}
		s.Endpoint = sshconn.Endpoint{Host: "prod.example.com", Port: 22, User: "deploy"}
	})
	state.Wake()
}

// enableOTPAppend turns the append switch on in the saved Production host, the
// way a user does from the host dialog's Advanced section.
func enableOTPAppend(t *testing.T, state *State) {
	t.Helper()
	editProduction(t, state)
	state.Click(hitDialogOTPAppend)
	if !state.editor.otpAppend {
		t.Fatal("the append switch did not turn on")
	}
	state.Click(hitDialogSubmit)
	if state.modal != modalNone {
		t.Fatalf("the edit was not saved: modal %d, error %q", state.modal, state.dialogError)
	}
	if !savedHostNamed(t, state, "Production").OTPAppend {
		t.Fatal("the saved host did not keep the append switch")
	}
}

func TestOTPAppendTravelsWithTheHostRecord(t *testing.T) {
	state := newTestState(t, testOptions(t))
	for _, test := range []struct {
		name     string
		protocol hostProtocol
		address  string
		user     string
		port     uint16
	}{
		{"ssh", protocolSSH, "otp-ssh.example.com", "deploy", 22},
		{"rdp", protocolRDP, "otp-rdp.example.com", "alice", 3389},
	} {
		t.Run(test.name, func(t *testing.T) {
			host := Host{
				CatalogID: "host_otp_" + test.name, Label: "OTP " + test.name, Protocol: test.protocol,
				Address: test.address, User: test.user, Port: test.port, OTPAppend: true,
			}
			host.finish()
			entry := savedHostFromHost(host)
			if !entry.OTPAppend {
				t.Fatalf("%s: the saved record dropped the append switch", test.name)
			}
			restored, ok := state.hostFromCatalogEntry(entry)
			if !ok || restored.Protocol != test.protocol || !restored.OTPAppend {
				t.Fatalf("%s: the record did not come back as the same appending host (ok %v)", test.name, ok)
			}
		})
	}
}

func TestOTPAppendSurvivesTheStateFile(t *testing.T) {
	_, options := newWorld(t)
	hosts := []savedHost{
		{ID: "host_ssh_append", Label: "SSH append", Address: "ssh.example.com", User: "deploy", Port: 22,
			savedTransport: savedTransport{OTPAppend: true}},
		{ID: "host_rdp_append", Label: "RDP append", Address: "rdp.example.com", User: "alice", Port: 3389,
			savedTransport: savedTransport{Protocol: "rdp", OTPAppend: true}},
		{ID: "host_off", Label: "No append", Address: "plain.example.com", User: "deploy", Port: 22},
	}
	if err := saveState(options.StatePath, savedState{Hosts: hosts}); err != nil {
		t.Fatal(err)
	}
	saved, report, err := loadState(options.StatePath)
	if err != nil || report.outcome != loadOK {
		t.Fatalf("load: outcome %v, err %v", report.outcome, err)
	}
	got := map[string]bool{}
	for _, host := range saved.Hosts {
		got[host.ID] = host.OTPAppend
	}
	if !got["host_ssh_append"] || !got["host_rdp_append"] {
		t.Fatal("the append switches did not survive the state file")
	}
	if got["host_off"] {
		t.Fatal("a host that never opted in came back with the switch on")
	}
}

func TestAppendModeSendsThePasswordAndCodeInOneAnswer(t *testing.T) {
	for _, test := range []struct {
		name     string
		protocol hostProtocol
		address  string
		user     string
		port     uint16
	}{
		{"ssh", protocolSSH, "otp.example.com", "deploy", 22},
		{"rdp", protocolRDP, "otp.example.com", "alice", 3389},
	} {
		t.Run(test.name, func(t *testing.T) {
			state, _ := otpState(t)
			if err := state.secrets.vault.Prepare(); err != nil {
				t.Fatal(err)
			}
			host := Host{
				CatalogID: "host_append_" + test.name, Protocol: test.protocol, Address: test.address,
				User: test.user, Port: test.port, Auth: authAutomatic, OTPAppend: true,
			}
			if err := state.secrets.vault.Set(hostSecretName(host.CatalogID, hostPasswordPart), testAppendPassword); err != nil {
				t.Fatal(err)
			}
			if err := state.secrets.vault.Set(hostSecretName(host.CatalogID, hostOTPPart), testOTPSeed); err != nil {
				t.Fatal(err)
			}
			fake := &fakeConn{}
			session := &Session{
				ID: 1, host: host, conn: fake,
				endpoint: sshconn.Endpoint{Host: host.Address, Port: host.Port, User: host.User},
				phase:    sshconn.PhasePasswordPrompt, attempt: 1,
				questions: []sshconn.Question{{Secret: true}},
			}
			if got := state.autofill(session); got != autofillSent {
				t.Fatalf("%s: autofill did not answer the round (result %v)", test.name, got)
			}
			expectAnswers(t, sentAnswers(fake), []string{testAppendPassword + testOTPCode}, test.name)
			if !vaultHolds(t, state, hostSecretName(host.CatalogID, hostPasswordPart), testAppendPassword) {
				t.Fatalf("%s: the vault no longer holds the account password alone", test.name)
			}
		})
	}
}

func TestAHostThatDidNotOptInNeverAppendsTheCode(t *testing.T) {
	state, world := otpState(t)
	if err := state.secrets.vault.Set(prodPasswordName, testAppendPassword); err != nil {
		t.Fatal(err)
	}
	if err := state.secrets.vault.Set(prodOTPName, testOTPSeed); err != nil {
		t.Fatal(err)
	}
	fake := connect(t, state, world)
	askForPassword(state, fake, 1)
	if state.modal != modalNone {
		t.Fatalf("a saved password still opened the dialog (modal %d)", state.modal)
	}
	expectAnswers(t, sentAnswers(fake), []string{testAppendPassword}, "default host")
}

// combinedQuestion is a single field a server may ask that names the account
// password and its one-time code together.
const combinedQuestion = "Account password and verification code: "

func TestACombinedPromptIsOnePasswordFieldForAHostThatAppends(t *testing.T) {
	state, world := otpState(t)
	enableOTPAppend(t, state)
	if err := state.secrets.vault.Set(prodPasswordName, testAppendPassword); err != nil {
		t.Fatal(err)
	}
	if err := state.secrets.vault.Set(prodOTPName, testOTPSeed); err != nil {
		t.Fatal(err)
	}
	fake := connect(t, state, world)
	askForQuestion(state, fake, 1, combinedQuestion)
	if state.modal != modalNone {
		t.Fatalf("a combined field was not answered (modal %d)", state.modal)
	}
	expectAnswers(t, sentAnswers(fake), []string{testAppendPassword + testOTPCode}, "combined autofill")

	// Refused: the field is the password, so the dialog offers to save it,
	// and the sent answer still carries the code while the vault keeps the
	// password alone.
	askForQuestion(state, fake, 2, combinedQuestion)
	if state.modal != modalPassword || !state.secrets.canSave {
		t.Fatalf("the combined retry is not the password's dialog (modal %d, can save %v)",
			state.modal, state.secrets.canSave)
	}
	if !vaultHolds(t, state, prodPasswordName, testAppendPassword) {
		t.Fatal("the refused combined answer forgot the saved password")
	}
	state.Click(hitPasswordSave)
	typeInto(state, hitPasswordField, testAppendPassword)
	state.Click(hitPasswordSubmit)
	expectAnswers(t, sentAnswers(fake),
		[]string{testAppendPassword + testOTPCode, testAppendPassword + testOTPCode}, "combined retry")
	session, _ := state.sessionByIDPointer(state.activeSessionID)
	if session.pendingSecretValue != testAppendPassword {
		t.Fatal("the combined retry staged more than the account password")
	}
	fake.set(func(s *sshconn.Status) { s.Phase = sshconn.PhaseConnected })
	state.Wake()
	if !vaultHolds(t, state, prodPasswordName, testAppendPassword) {
		t.Fatal("the vault did not keep the password without the code")
	}

	// A host that did not opt in reads the same wording as a code of its own, as
	// it always did.
	plain, plainWorld := otpState(t)
	if err := plain.secrets.vault.Set(prodPasswordName, testAppendPassword); err != nil {
		t.Fatal(err)
	}
	if err := plain.secrets.vault.Set(prodOTPName, testOTPSeed); err != nil {
		t.Fatal(err)
	}
	other := connect(t, plain, plainWorld)
	askForQuestion(plain, other, 1, combinedQuestion)
	expectAnswers(t, sentAnswers(other), []string{testOTPCode}, "unchanged host")
}

func TestALinkPasswordFollowsTheSameAppendRule(t *testing.T) {
	state, world := otpState(t)
	enableOTPAppend(t, state)
	// A seed but no saved account password: the link's own is the only one.
	if err := state.secrets.vault.Set(prodOTPName, testOTPSeed); err != nil {
		t.Fatal(err)
	}
	fake := connect(t, state, world)
	// A connection link carried a password for this one login; the host it
	// matched is the one that decides whether the code rides beside it.
	session, _ := state.sessionByIDPointer(state.activeSessionID)
	session.host.linkPassword = testAppendPassword
	askForPassword(state, fake, 1)
	if state.modal != modalNone {
		t.Fatalf("a link password still opened the dialog (modal %d)", state.modal)
	}
	expectAnswers(t, sentAnswers(fake), []string{testAppendPassword + testOTPCode}, "link password")
	if session.host.linkPassword != "" {
		t.Fatal("the link password was kept for another try")
	}
	if session.pendingSecretValue != "" {
		t.Fatal("the link password was staged to be saved")
	}
	fake.set(func(s *sshconn.Status) { s.Phase = sshconn.PhaseConnected })
	state.Wake()
	if _, found, err := state.secrets.vault.Get(prodPasswordName); err != nil || found {
		t.Fatalf("the link password was stored (found %v, err %v)", found, err)
	}
}

func TestAppendModeRetryGeneratesANewCodeAndStoresTheRawPassword(t *testing.T) {
	clock := &stepClock{unix: 59}
	world, options := newWorld(t)
	options.WallNow = clock.Now
	state := newTestState(t, options)
	enableOTPAppend(t, state)
	// A seed but no saved account password: the dialog asks for it.
	if err := state.secrets.vault.Set(prodOTPName, testOTPSeed); err != nil {
		t.Fatal(err)
	}
	fake := connect(t, state, world)
	askForPassword(state, fake, 1)
	if state.modal != modalPassword {
		t.Fatalf("the dialog did not open for the first round (modal %d)", state.modal)
	}
	state.Click(hitPasswordSave)
	typeInto(state, hitPasswordField, testAppendPassword)
	state.Click(hitPasswordSubmit)
	expectAnswers(t, sentAnswers(fake), []string{testAppendPassword + codeAt(t, 59)}, "first attempt")

	// Refused: the retry happens in a later window and sends the new code.
	clock.unix = 89
	askForPassword(state, fake, 2)
	if state.modal != modalPassword {
		t.Fatalf("the retry did not open the dialog (modal %d)", state.modal)
	}
	state.Click(hitPasswordSave)
	typeInto(state, hitPasswordField, testAppendPassword)
	state.Click(hitPasswordSubmit)
	expectAnswers(t, sentAnswers(fake),
		[]string{testAppendPassword + codeAt(t, 59), testAppendPassword + codeAt(t, 89)}, "retry")
	if sentAnswers(fake)[0] == sentAnswers(fake)[1] {
		t.Fatal("the retry sent the first window's code again")
	}

	// Accepted: the vault keeps the password the user typed, without the code.
	fake.set(func(s *sshconn.Status) { s.Phase = sshconn.PhaseConnected })
	state.Wake()
	if !vaultHolds(t, state, prodPasswordName, testAppendPassword) {
		t.Fatal("the vault did not keep the password without the code after a successful login")
	}
}

// rdpAppendState opens an RDP host that appends the code, whose "server" raises
// the real password question a desktop connection asks and hands every answer
// it was sent to the test over a channel.
func rdpAppendState(t *testing.T, clock *stepClock) (*State, *Session, <-chan string) {
	t.Helper()
	_, options := newWorld(t)
	options.WallNow = clock.Now
	state := newTestState(t, options)
	state.options.Invalidate = func() {}
	state.connectionReconnect = reconnectOff
	host := addStreamHost(state, Host{
		Label: "Win", Address: "win.example.com", User: `CORP\alice`, Protocol: protocolRDP, OTPAppend: true,
	})
	if err := state.secrets.vault.Set(hostSecretName(host.CatalogID, hostPasswordPart), testAppendPassword); err != nil {
		t.Fatal(err)
	}
	if err := state.secrets.vault.Set(hostSecretName(host.CatalogID, hostOTPPart), testOTPSeed); err != nil {
		t.Fatal(err)
	}
	sent := make(chan string, 4)
	asked := 0 // only the dialer's own goroutine touches this
	state.dialDesktop = func(_ context.Context, request desktopRequest) (desktop.Session, error) {
		asked++
		answer, err := request.Ask()
		if err != nil {
			return nil, err
		}
		sent <- answer
		if asked == 1 {
			return nil, rdpdesktop.ErrAuthFailed // the server refused the first answer
		}
		return newPictureOnly(), nil
	}
	openHost(state)
	session, _ := state.sessionByIDPointer(state.activeSessionID)
	return state, session, sent
}

func TestRDPAppendModeRetriesThroughTheRealPasswordQuestion(t *testing.T) {
	clock := &stepClock{unix: 59}
	state, session, sent := rdpAppendState(t, clock)
	waitUntil(t, state, "the retry dialog", func() bool { return state.modal == modalPassword })
	// The refused appended answer must not have forgotten the saved password before
	// the user has a chance to re-submit it.
	if !vaultHolds(t, state, hostSecretName(savedHostNamed(t, state, "Win").CatalogID, hostPasswordPart), testAppendPassword) {
		t.Fatal("the refused appended answer forgot the saved RDP password")
	}
	clock.unix = 89
	state.Click(hitPasswordSave)
	typeInto(state, hitPasswordField, testAppendPassword)
	state.Click(hitPasswordSubmit)
	waitUntil(t, state, "the connected desktop", func() bool {
		return session.phase == sshconn.PhaseConnected
	})
	var got []string
	for range 2 {
		got = append(got, <-sent)
	}
	expectAnswers(t, got, []string{testAppendPassword + codeAt(t, 59), testAppendPassword + codeAt(t, 89)}, "rdp retry")
	if got[0] == got[1] {
		t.Fatal("the RDP retry sent the first window's code again")
	}
	if !vaultHolds(t, state, hostSecretName(savedHostNamed(t, state, "Win").CatalogID, hostPasswordPart), testAppendPassword) {
		t.Fatal("the vault did not keep the RDP password without the code")
	}
}

func TestAnHOTPSeedIsNeverAppendedAndItsCounterIsUntouched(t *testing.T) {
	state, world := otpState(t)
	enableOTPAppend(t, state)
	if err := state.secrets.vault.Set(prodPasswordName, testAppendPassword); err != nil {
		t.Fatal(err)
	}
	if err := state.secrets.vault.Set(prodOTPName, mustParse(t, testHOTPSeed).String()); err != nil {
		t.Fatal(err)
	}
	fake := connect(t, state, world)
	askForPassword(state, fake, 1)
	if state.modal != modalNone {
		t.Fatalf("a saved password still opened the dialog (modal %d)", state.modal)
	}
	expectAnswers(t, sentAnswers(fake), []string{testAppendPassword}, "hotp host")
	if !vaultHolds(t, state, prodOTPName, mustParse(t, testHOTPSeed).String()) {
		t.Fatal("the HOTP counter was advanced behind its owner's back")
	}
}

func TestAJumpHostAndItsTargetAppendWithTheirOwnSettings(t *testing.T) {
	state, _ := otpState(t)
	if err := state.secrets.vault.Prepare(); err != nil {
		t.Fatal(err)
	}
	jump := addStreamHost(state, Host{
		Label: "Jump", Address: "jump.example.com", User: "gate", Port: 22, Protocol: protocolSSH, OTPAppend: true,
	})
	target := addStreamHost(state, Host{
		Label: "Target", Address: "target.example.com", User: "deploy", Port: 22, Protocol: protocolSSH,
	})
	if err := state.secrets.vault.Set(hostSecretName(jump.CatalogID, hostPasswordPart), testAppendPassword); err != nil {
		t.Fatal(err)
	}
	if err := state.secrets.vault.Set(hostSecretName(jump.CatalogID, hostOTPPart), testOTPSeed); err != nil {
		t.Fatal(err)
	}
	// The target keeps both a seed of its own and the switch off: it is the
	// switch, not the presence of a seed, that decides.
	if err := state.secrets.vault.Set(hostSecretName(target.CatalogID, hostPasswordPart), testTargetPassword); err != nil {
		t.Fatal(err)
	}
	if err := state.secrets.vault.Set(hostSecretName(target.CatalogID, hostOTPPart), testOTPSeedOther); err != nil {
		t.Fatal(err)
	}
	// A prompt of the jump host belongs to the jump host: its switch and its seed.
	fake := &fakeConn{}
	session := &Session{
		ID: 1, host: target, conn: fake,
		endpoint: sshconn.Endpoint{Host: jump.Address, Port: jump.Port, User: jump.User},
		role:     sshconn.EndpointProxyJump, phase: sshconn.PhasePasswordPrompt, attempt: 1,
		questions: []sshconn.Question{{Secret: true}},
	}
	if got := state.autofill(session); got != autofillSent {
		t.Fatal("the jump prompt was not answered")
	}
	expectAnswers(t, sentAnswers(fake), []string{testAppendPassword + testOTPCode}, "jump prompt")

	// The target's own prompt answers with the target's password alone.
	other := &fakeConn{}
	session.host, session.conn = target, other
	session.endpoint = sshconn.Endpoint{Host: target.Address, Port: target.Port, User: target.User}
	session.role = sshconn.EndpointTarget
	if got := state.autofill(session); got != autofillSent {
		t.Fatal("the target prompt was not answered")
	}
	expectAnswers(t, sentAnswers(other), []string{testTargetPassword}, "target prompt")
	if state.sessionAppends(session) {
		t.Fatal("the target's prompt took the jump host's switch")
	}
}

func TestRDPHostDialogOffersTheAppendSwitch(t *testing.T) {
	state := newTestState(t, testOptions(t))
	state.openHostDialog()
	state.editor.protocol = protocolRDP
	state.editor.address.Insert("rdp.example.com")
	state.editor.user.Insert("alice")
	paintedTexts(state)
	state.editor.form.scrollTo(100000)
	canvas, _ := paintedTexts(state)
	for _, id := range []gfx.ID{hitDialogOTP, hitDialogOTPAppend} {
		if _, found := hitByID(canvas, id); !found {
			t.Fatalf("the RDP form does not offer control %v", id)
		}
	}
}

func TestRDPHostDialogSavesTheSecretAndTheAppendSwitch(t *testing.T) {
	state := newTestState(t, testOptions(t))
	state.openHostDialog()
	state.editor.setProtocol(protocolRDP)
	typeInto(state, hitDialogLabel, "Windows box")
	typeInto(state, hitDialogAddress, "win.example.com")
	typeInto(state, hitDialogUser, "alice")
	typeInto(state, hitDialogOTP, testOTPSeed)
	state.Click(hitDialogOTPAppend)
	state.Click(hitDialogSubmit)
	if state.modal != modalNone {
		t.Fatalf("the RDP host was not saved: modal %d, error %q", state.modal, state.dialogError)
	}
	host := savedHostNamed(t, state, "Windows box")
	if host.Protocol != protocolRDP || !host.OTPAppend {
		t.Fatal("the saved RDP host lost its protocol or its append switch")
	}
	if !vaultHolds(t, state, otpName(host), mustParse(t, testOTPSeed).String()) {
		t.Fatal("the RDP one-time code secret was not saved")
	}
	// Editing it again reports the saved secret and lets the user remove it.
	state.selectedHostID = host.ID
	state.hostSelections = nil
	state.openEditHost()
	if !state.editor.otpSaved || !state.editor.otpAppend {
		t.Fatalf("the edit form forgot the RDP secret or switch (saved %v, append %v)",
			state.editor.otpSaved, state.editor.otpAppend)
	}
	state.Click(hitDialogOTPRemove)
	state.Click(hitDialogSubmit)
	if state.modal != modalNone {
		t.Fatalf("removing the RDP secret failed: %q", state.dialogError)
	}
	if _, found, err := state.secrets.vault.Get(otpName(host)); err != nil || found {
		t.Fatalf("the RDP one-time code secret was not removed (found %v, err %v)", found, err)
	}
}

func TestRDPSecretCanBeReplacedInTheDialog(t *testing.T) {
	state := newTestState(t, testOptions(t))
	state.openHostDialog()
	state.editor.setProtocol(protocolRDP)
	typeInto(state, hitDialogLabel, "Windows box")
	typeInto(state, hitDialogAddress, "win.example.com")
	typeInto(state, hitDialogUser, "alice")
	typeInto(state, hitDialogOTP, testOTPSeed)
	state.Click(hitDialogOTPAppend)
	state.Click(hitDialogSubmit)
	if state.modal != modalNone {
		t.Fatalf("the RDP host was not saved: modal %d, error %q", state.modal, state.dialogError)
	}
	host := savedHostNamed(t, state, "Windows box")
	if !vaultHolds(t, state, otpName(host), mustParse(t, testOTPSeed).String()) {
		t.Fatal("the first RDP seed was not saved")
	}
	// Typing a new seed over the saved one replaces it.
	state.selectedHostID = host.ID
	state.hostSelections = nil
	state.openEditHost()
	typeInto(state, hitDialogOTP, testOTPSeedOther)
	state.Click(hitDialogSubmit)
	if state.modal != modalNone {
		t.Fatalf("the replacement was not saved: %q", state.dialogError)
	}
	if !vaultHolds(t, state, otpName(host), mustParse(t, testOTPSeedOther).String()) {
		t.Fatal("the replacement seed was not saved")
	}
}

// rdpSeedInputHit is the masked input of the RDP seed field: the label shares
// the field's identity, so the taller hit is the one typed into.
func rdpSeedInputHit(canvas *gfx.Canvas) (gfx.Hit, bool) {
	var input gfx.Hit
	for _, hit := range canvas.Hits() {
		if hit.ID == hitDialogOTP && hit.Role == gfx.RoleTextField && hit.Bounds.Height > input.Bounds.Height {
			input = hit
		}
	}
	return input, !input.ID.IsZero()
}

func TestRDPSeedInputIsMasked(t *testing.T) {
	for _, test := range []struct {
		name  string
		saved bool
	}{
		{name: "freshly filled"},
		{name: "editing a saved host", saved: true},
	} {
		t.Run(test.name, func(t *testing.T) {
			state := newTestState(t, testOptions(t))
			state.openHostDialog()
			state.editor.setProtocol(protocolRDP)
			typeInto(state, hitDialogLabel, "Windows box")
			typeInto(state, hitDialogAddress, "win.example.com")
			typeInto(state, hitDialogUser, "alice")
			if test.saved {
				typeInto(state, hitDialogOTP, testOTPSeed)
				state.Click(hitDialogSubmit)
				if state.modal != modalNone {
					t.Fatalf("the RDP host was not saved: %q", state.dialogError)
				}
				host := savedHostNamed(t, state, "Windows box")
				state.selectedHostID = host.ID
				state.hostSelections = nil
				state.openEditHost()
			}
			typeInto(state, hitDialogOTP, testOTPSeedOther)
			paintedTexts(state)
			state.editor.form.scrollTo(100000)
			canvas, _ := paintedTexts(state)
			hit, found := rdpSeedInputHit(canvas)
			if !found {
				t.Fatal("the RDP seed field is not on the form")
			}
			if !hit.Secure {
				t.Fatal("the RDP seed field is not masked")
			}
		})
	}
}

func TestHostTestAnswersWithTheDraftAppendSettings(t *testing.T) {
	clock := &stepClock{unix: 59}
	world, options := newWorld(t)
	options.WallNow = clock.Now
	state := newTestState(t, options)
	state.Click(hitAddHost)
	hosts := len(state.hosts)
	typeInto(state, hitDialogAddress, "new.example.com")
	typeInto(state, hitDialogUser, "ops")
	typeInto(state, hitDialogPassword, testAppendPassword)
	// The form drafts the switch and a seed that is not saved yet.
	state.Click(hitDialogOTPAppend)
	typeInto(state, hitDialogOTP, testOTPSeed)

	state.Click(hitDialogTest)
	conn := world.conns[0]
	conn.set(passwordPrompt(1))
	state.Wake()
	expectAnswers(t, sentAnswers(conn), []string{testAppendPassword + codeAt(t, 59)}, "draft append test")
	if len(state.hosts) != hosts {
		t.Fatal("testing from the form saved the host")
	}

	// Accepted: the draft's own answer connected.
	conn.set(func(status *sshconn.Status) { status.Phase = sshconn.PhaseConnected })
	state.Wake()
	if state.hostTest.outcome != hostTestConnected {
		t.Fatalf("the draft test did not connect (outcome %v)", state.hostTest.outcome)
	}
	if _, texts := paintedTexts(state); !contains(texts, "Connected") {
		t.Fatal("the draft test result was not painted")
	}
	state.Click(hitDialogOTPAppend)
	if state.hostTest.signature == state.hostTestSignature() {
		t.Fatal("the draft's inputs do not invalidate the previous result")
	}
	if _, texts := paintedTexts(state); contains(texts, "Connected") {
		t.Fatal("a result for the old draft is still shown")
	}
}

func TestAMixedRoundIsPrefilledNotAutoAnswered(t *testing.T) {
	for _, appends := range []bool{false, true} {
		name := "default host"
		if appends {
			name = "appending host"
		}
		t.Run(name, func(t *testing.T) {
			state, world := otpState(t)
			if appends {
				enableOTPAppend(t, state)
			}
			if err := state.secrets.vault.Set(prodPasswordName, testAppendPassword); err != nil {
				t.Fatal(err)
			}
			if err := state.secrets.vault.Set(prodOTPName, testOTPSeed); err != nil {
				t.Fatal(err)
			}
			fake := connect(t, state, world)
			fake.set(func(s *sshconn.Status) {
				s.Phase, s.Attempt = sshconn.PhasePasswordPrompt, 1
				s.Questions = []sshconn.Question{
					{Text: "Password: ", Secret: true},
					{Text: "Verification code: ", Secret: true},
				}
				s.Endpoint = sshconn.Endpoint{Host: "prod.example.com", Port: 22, User: "deploy"}
			})
			state.Wake()
			if state.modal != modalPassword {
				t.Fatalf("a mixed round was not shown field by field (modal %d)", state.modal)
			}
			if len(sentAnswers(fake)) != 0 {
				t.Fatal("a mixed round was answered with fewer fields than it asked")
			}
			if len(state.passwordFields) != 2 {
				t.Fatalf("the dialog has %d fields, want one per question", len(state.passwordFields))
			}
			if got := state.passwordFields[0].String(); got != testAppendPassword {
				t.Fatal("the password field was not prefilled")
			}
			if got := state.passwordFields[1].String(); got != testOTPCode {
				t.Fatal("the code field was not prefilled")
			}
		})
	}
}

func TestAnIndependentCodeNameIsNotACombinedPrompt(t *testing.T) {
	for _, test := range []struct {
		name     string
		question string
		combined bool
	}{
		{"a code's own name", "One-time password: ", false},
		{"ambiguous wording", "Password / OTP: ", false},
		{"explicit combination", "Account password + one-time code: ", true},
	} {
		t.Run(test.name, func(t *testing.T) {
			state, world := otpState(t)
			enableOTPAppend(t, state)
			if err := state.secrets.vault.Set(prodPasswordName, testAppendPassword); err != nil {
				t.Fatal(err)
			}
			if err := state.secrets.vault.Set(prodOTPName, testOTPSeed); err != nil {
				t.Fatal(err)
			}
			fake := connect(t, state, world)
			askForQuestion(state, fake, 1, test.question)
			want := testOTPCode
			if test.combined {
				want = testAppendPassword + testOTPCode
			}
			expectAnswers(t, sentAnswers(fake), []string{want}, test.name)
			if state.modal != modalNone {
				t.Fatalf("%s: the prompt was not answered by itself (modal %d)", test.name, state.modal)
			}
			session, _ := state.sessionByIDPointer(state.activeSessionID)
			if session.pendingSecretValue != "" {
				t.Fatalf("%s: an auto-answered prompt was also staged to be saved", test.name)
			}
		})
	}
}

func TestACombinedFieldIsUnsavableWithoutAUsableTOTP(t *testing.T) {
	type testCase struct {
		name, seed string
		usable     bool
	}
	for _, test := range []testCase{
		{"no seed", "", false},
		{"unreadable seed", "not a seed", false},
		{"hotp seed", mustParseHOTPSeed(t), false},
		{"usable totp", testOTPSeed, true},
	} {
		t.Run(test.name, func(t *testing.T) {
			state, world := otpState(t)
			enableOTPAppend(t, state)
			if test.seed != "" {
				if err := state.secrets.vault.Set(prodOTPName, test.seed); err != nil {
					t.Fatal(err)
				}
			}
			fake := connect(t, state, world)
			askForQuestion(state, fake, 1, combinedQuestion)
			if state.modal != modalPassword {
				t.Fatalf("the combined round did not open its dialog (modal %d)", state.modal)
			}
			if state.secrets.canSave != test.usable {
				t.Fatalf("can save = %v, want %v", state.secrets.canSave, test.usable)
			}
			state.Click(hitPasswordSave)
			typed := testAppendPassword
			if !test.usable {
				typed = testAppendPassword + "123456" // a hand-typed combined answer
			}
			typeInto(state, hitPasswordField, typed)
			state.Click(hitPasswordSubmit)
			session, _ := state.sessionByIDPointer(state.activeSessionID)
			if test.usable {
				if session.pendingSecretValue != testAppendPassword {
					t.Fatal("a combined field with a usable TOTP did not stage the raw password")
				}
			} else if session.pendingSecretValue != "" {
				t.Fatal("a hand-typed combined answer was staged to be saved")
			}
		})
	}
}

// mustParseHOTPSeed is the stored form of the counter-based test seed.
func mustParseHOTPSeed(t *testing.T) string {
	t.Helper()
	return mustParse(t, testHOTPSeed).String()
}

func TestCanAutofillMatchesTheAppendSendPath(t *testing.T) {
	plain := []sshconn.Question{{Secret: true}}
	combined := []sshconn.Question{{Text: combinedQuestion, Secret: true}}
	codeOnly := []sshconn.Question{{Text: "Verification code: ", Secret: true}}
	mixed := []sshconn.Question{
		{Text: "Password: ", Secret: true},
		{Text: "Verification code: ", Secret: true},
	}
	for _, test := range []struct {
		name          string
		questions     []sshconn.Question
		attempt       int
		password, otp string
		want          bool
	}{
		{"plain first attempt", plain, 1, testAppendPassword, "", true},
		{"combined first attempt", combined, 1, testAppendPassword, testOTPSeed, true},
		{"combined retry", combined, 2, testAppendPassword, testOTPSeed, false},
		{"combined hotp seed", combined, 1, testAppendPassword, mustParseHOTPSeed(t), false},
		{"combined no seed", combined, 1, testAppendPassword, "", false},
		{"lone code at a retry", codeOnly, 2, "", testOTPSeed, true},
		{"mixed round", mixed, 1, testAppendPassword, testOTPSeed, false},
	} {
		t.Run(test.name, func(t *testing.T) {
			state, _ := otpState(t)
			if err := state.secrets.vault.Prepare(); err != nil {
				t.Fatal(err)
			}
			host := Host{CatalogID: "host_can_" + test.name, Protocol: protocolSSH, Address: "can.example.com", User: "deploy", Port: 22, OTPAppend: true}
			if test.password != "" {
				if err := state.secrets.vault.Set(hostSecretName(host.CatalogID, hostPasswordPart), test.password); err != nil {
					t.Fatal(err)
				}
			}
			if test.otp != "" {
				if err := state.secrets.vault.Set(hostSecretName(host.CatalogID, hostOTPPart), test.otp); err != nil {
					t.Fatal(err)
				}
			}
			endpoint := sshconn.Endpoint{Host: host.Address, Port: host.Port, User: host.User}
			fake := &fakeConn{}
			session := &Session{
				ID: 1, host: host, conn: fake, endpoint: endpoint,
				phase: sshconn.PhasePasswordPrompt, attempt: test.attempt, questions: test.questions,
			}
			status := sshconn.Status{
				Phase: sshconn.PhasePasswordPrompt, Attempt: test.attempt,
				Questions: test.questions, Endpoint: endpoint,
			}
			if got := state.canAutofill(session, status); got != test.want {
				t.Fatalf("canAutofill = %v, want %v", got, test.want)
			}
			sent := state.autofill(session)
			if test.want && sent != autofillSent {
				t.Fatal("the restore predicate allowed a prompt the send path cannot answer")
			}
			if !test.want && sent != autofillNone {
				t.Fatal("the restore predicate refused a prompt the send path would answer")
			}
		})
	}
}

func TestHostTestJumpPromptUsesTheJumpHostsOwnSettings(t *testing.T) {
	for _, test := range []struct {
		name                       string
		jumpAppends, targetAppends bool
		wantCode                   bool
	}{
		{"jump appends and the target does not", true, false, true},
		{"target appends and the jump does not", false, true, false},
	} {
		t.Run(test.name, func(t *testing.T) {
			state, _ := otpState(t)
			if err := state.secrets.vault.Prepare(); err != nil {
				t.Fatal(err)
			}
			jump := addStreamHost(state, Host{
				Label: "Jump", Address: "jump.example.com", User: "gate", Port: 22, Protocol: protocolSSH, OTPAppend: test.jumpAppends,
			})
			if err := state.secrets.vault.Set(hostSecretName(jump.CatalogID, hostPasswordPart), testAppendPassword); err != nil {
				t.Fatal(err)
			}
			if err := state.secrets.vault.Set(hostSecretName(jump.CatalogID, hostOTPPart), testOTPSeed); err != nil {
				t.Fatal(err)
			}
			fake := &fakeConn{}
			// The form drafts the target; its switch and seed must not leak to a
			// jump host's prompt.
			seed := ""
			if test.targetAppends {
				seed = testOTPSeedOther
			}
			state.hostTest = hostTest{conn: fake, appends: test.targetAppends, otpSeed: seed, password: testTargetPassword}
			state.answerHostTestPassword(sshconn.Status{
				Phase: sshconn.PhasePasswordPrompt, Attempt: 1, EndpointRole: sshconn.EndpointProxyJump,
				Endpoint:  sshconn.Endpoint{Host: jump.Address, Port: jump.Port, User: jump.User},
				Questions: []sshconn.Question{{Secret: true}},
			})
			want := testAppendPassword
			if test.wantCode {
				want += testOTPCode
			}
			expectAnswers(t, sentAnswers(fake), []string{want}, "jump prompt")

			// A jump host nobody saved keeps the prompt for the user.
			silent := &fakeConn{}
			state.hostTest = hostTest{conn: silent, appends: test.targetAppends, otpSeed: seed, password: testTargetPassword}
			state.answerHostTestPassword(sshconn.Status{
				Phase: sshconn.PhasePasswordPrompt, Attempt: 1, EndpointRole: sshconn.EndpointProxyJump,
				Endpoint:  sshconn.Endpoint{Host: "unknown.example.com", Port: 22, User: "gate"},
				Questions: []sshconn.Question{{Secret: true}},
			})
			if len(sentAnswers(silent)) != 0 || state.hostTest.outcome != hostTestReachable {
				t.Fatal("a jump host nobody saved was answered instead of left to the user")
			}
		})
	}
}

func TestHostTestUsesTheSameSeedPriorityAsSaving(t *testing.T) {
	for _, test := range []struct {
		name            string
		typeReplacement bool
		wantCode        bool
	}{
		{"only delete", false, false},
		{"delete then type a new seed", true, true},
	} {
		t.Run(test.name, func(t *testing.T) {
			clock := &stepClock{unix: 59}
			world, options := newWorld(t)
			options.WallNow = clock.Now
			state := newTestState(t, options)
			enableOTPAppend(t, state)
			if err := state.secrets.vault.Set(prodPasswordName, testAppendPassword); err != nil {
				t.Fatal(err)
			}
			if err := state.secrets.vault.Set(prodOTPName, testOTPSeed); err != nil {
				t.Fatal(err)
			}
			editProduction(t, state)
			if !state.editor.otpSaved {
				t.Fatal("the form does not report the saved seed")
			}
			state.Click(hitDialogOTPRemove)
			if test.typeReplacement {
				typeInto(state, hitDialogOTP, testOTPSeedOther)
			}
			state.Click(hitDialogTest)
			conn := world.conns[0]
			conn.set(passwordPrompt(1))
			state.Wake()
			want := testAppendPassword
			if test.wantCode {
				want += mustParse(t, testOTPSeedOther).Code(time.Unix(59, 0))
			}
			expectAnswers(t, sentAnswers(conn), []string{want}, "draft seed priority")
		})
	}
}
