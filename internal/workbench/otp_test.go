// Modified for pshell in 2026 under the Apache License, Version 2.0.

package workbench

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/text"
	"pshell/internal/otp"
	"pshell/internal/sshconn"
)

// The seed of RFC 6238's test key, "12345678901234567890", and the code it gives
// at Unix time 59.
const (
	testOTPSeed = "GEZDGNBVGY3TQOJQGEZDGNBVGY3TQOJQ"
	testOTPCode = "287082"
)

var prodOTPName = hostSecretName(prodCatalogID, hostOTPPart)

func otpState(t *testing.T) (*State, *world) {
	t.Helper()
	world, options := newWorld(t)
	options.WallNow = func() time.Time { return time.Unix(59, 0) }
	return newTestState(t, options), world
}

func editProduction(t *testing.T, state *State) {
	t.Helper()
	for _, host := range state.hosts {
		if host.Label == "Production" {
			state.selectedHostID = host.ID
		}
	}
	state.hostSelections = nil
	state.openEditHost()
	if state.modal != modalNewHost {
		t.Fatal("the edit dialog did not open")
	}
}

func askForCode(state *State, fake *fakeConn, attempt int, question string) {
	fake.set(func(s *sshconn.Status) {
		s.Phase, s.Attempt = sshconn.PhasePasswordPrompt, attempt
		s.Questions = []sshconn.Question{{Text: question, Secret: true}}
		s.Endpoint = sshconn.Endpoint{Host: "prod.example.com", Port: 22, User: "deploy"}
	})
	state.Wake()
}

func TestASecretGivenInTheHostDialogIsKeptInTheVaultAndNeverShownAgain(t *testing.T) {
	state, _ := otpState(t)
	editProduction(t, state)
	if state.editor.otpSaved {
		t.Fatal("a secret that was never given is reported saved")
	}
	typeInto(state, hitDialogOTP, "not a secret!")
	state.Click(hitDialogSubmit)
	if state.modal != modalNewHost || state.dialogError != state.messages.Tools.ErrOTPInvalid {
		t.Fatalf("an invalid secret: modal %d, error %q", state.modal, state.dialogError)
	}
	state.editor.otp = text.Editor{}
	typeInto(state, hitDialogOTP, "otpauth://hotp/Prod:deploy?secret="+testOTPSeed+"&counter=3")
	state.Click(hitDialogSubmit)
	if state.modal != modalNone {
		t.Fatalf("a valid secret was refused: %q", state.dialogError)
	}
	stored, found, err := state.secrets.vault.Get(prodOTPName)
	if err != nil || !found || !strings.Contains(stored, "counter=3") {
		t.Fatalf("vault holds %q, %v, %v", stored, found, err)
	}
	if !strings.Contains(state.status, "deploy@prod.example.com") {
		t.Fatalf("status %q", state.status)
	}
	editProduction(t, state)
	if !state.editor.otpSaved || state.editor.value(fieldOTP) != "" {
		t.Fatalf("the dialog should say it is saved and show nothing: saved %v, text %q", state.editor.otpSaved, state.editor.value(fieldOTP))
	}
	state.Click(hitDialogOTPRemove)
	state.Click(hitDialogSubmit)
	if _, found, _ := state.secrets.vault.Get(prodOTPName); found {
		t.Fatal("the secret was not removed")
	}
}

func TestEditingTheLoginLeavesTheSecretWithTheHost(t *testing.T) {
	state, _ := otpState(t)
	editProduction(t, state)
	typeInto(state, hitDialogOTP, testOTPSeed)
	state.Click(hitDialogSubmit)
	editProduction(t, state)
	if !state.editor.otpSaved {
		t.Fatal("the dialog does not say the host has a secret")
	}
	state.editor.user = text.Editor{}
	state.editor.user.Insert("ops")
	state.Click(hitDialogSubmit)
	if _, found, _ := state.secrets.vault.Get(prodOTPName); !found {
		t.Fatal("the secret did not stay with the host when its login changed")
	}
	if state.hosts[0].User != "ops" {
		t.Fatalf("the login was not edited: %q", state.hosts[0].User)
	}
}

func TestAOneTimeCodeQuestionIsAnsweredOnceFromTheSecret(t *testing.T) {
	state, world := otpState(t)
	editProduction(t, state)
	typeInto(state, hitDialogOTP, testOTPSeed)
	state.Click(hitDialogSubmit)

	fake := connect(t, state, world)
	askForCode(state, fake, 2, "Verification code: ")
	if state.modal != modalNone || len(fake.passwords) != 1 || fake.passwords[0] != testOTPCode {
		t.Fatalf("modal %d, sent %v", state.modal, fake.passwords)
	}
	// Refused and asked again: the person types it, nothing is resent.
	askForCode(state, fake, 3, "Verification code: ")
	if state.modal != modalPassword || len(fake.passwords) != 1 {
		t.Fatalf("a refused code was sent again: modal %d, sent %v", state.modal, fake.passwords)
	}
}

func TestAPasswordQuestionIsNotTakenForACodeQuestion(t *testing.T) {
	state, world := otpState(t)
	editProduction(t, state)
	typeInto(state, hitDialogOTP, testOTPSeed)
	state.Click(hitDialogSubmit)
	fake := connect(t, state, world)
	askForCode(state, fake, 1, "Password: ")
	if state.modal != modalPassword || len(fake.passwords) != 0 {
		t.Fatalf("a password question was answered with a code: modal %d, sent %v", state.modal, fake.passwords)
	}
}

func TestAHOTPCodeAdvancesItsCounterInTheVault(t *testing.T) {
	state, world := otpState(t)
	if err := state.secrets.vault.Prepare(); err != nil {
		t.Fatal(err)
	}
	secret, _ := otp.Parse("otpauth://hotp/x?secret=" + testOTPSeed + "&counter=1")
	if err := state.secrets.vault.Set(prodOTPName, secret.String()); err != nil {
		t.Fatal(err)
	}
	fake := connect(t, state, world)
	askForCode(state, fake, 2, "Enter your one-time token:")
	if len(fake.passwords) != 1 || fake.passwords[0] != "287082" {
		t.Fatalf("counter 1 should give 287082, sent %v", fake.passwords)
	}
	stored, _, _ := state.secrets.vault.Get(prodOTPName)
	if !strings.Contains(stored, "counter=2") {
		t.Fatalf("the counter did not move: %q", stored)
	}
}

func TestWithoutASecretACodeQuestionIsTheUsers(t *testing.T) {
	state, world := otpState(t)
	fake := connect(t, state, world)
	askForCode(state, fake, 2, "Verification code: ")
	if state.modal != modalPassword || len(fake.passwords) != 0 {
		t.Fatalf("modal %d, sent %v", state.modal, fake.passwords)
	}
}

func TestSavingASecretNeedsAnUnlockedVault(t *testing.T) {
	state, _ := otpState(t)
	if err := state.secrets.vault.LegacyForTests("master-pass"); err != nil {
		t.Fatal(err)
	}
	state.secrets.declined = true
	state.secrets.vault.DropKeyForTests()
	editProduction(t, state)
	typeInto(state, hitDialogOTP, testOTPSeed)
	state.Click(hitDialogSubmit)
	if state.modal != modalNewHost || state.dialogError != state.messages.Tools.ErrOTPLocked {
		t.Fatalf("modal %d, error %q", state.modal, state.dialogError)
	}
}

func TestEditingAHostWithASavedPasswordCanAlsoSaveAnOTPSecret(t *testing.T) {
	state, _ := otpState(t)
	if err := state.secrets.vault.Set(prodPasswordName, "already-saved"); err != nil {
		t.Fatal(err)
	}
	editProduction(t, state)
	if got := state.editor.password.String(); got != "already-saved" {
		t.Fatalf("the form should show the saved password, got %q", got)
	}
	typeInto(state, hitDialogOTP, testOTPSeed)
	done := make(chan struct{})
	go func() {
		state.Click(hitDialogSubmit)
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(3 * time.Second):
		t.Fatal("saving a host with a filled password and a new OTP secret blocked")
	}
	if state.modal != modalNone {
		t.Fatalf("submit failed: %q", state.dialogError)
	}
	stored, found, err := state.secrets.vault.Get(prodOTPName)
	if err != nil || !found || !strings.Contains(stored, testOTPSeed) {
		t.Fatalf("vault holds %q, %v, %v", stored, found, err)
	}
	if password, found, err := state.secrets.vault.Get(prodPasswordName); err != nil || !found || password != "already-saved" {
		t.Fatalf("password was not kept: %q, %v, %v", password, found, err)
	}
	if !strings.Contains(state.status, "deploy@prod.example.com") {
		t.Fatalf("status %q", state.status)
	}
}

func TestEditingAHostWithASavedPasswordCanRemoveItsOTPSecret(t *testing.T) {
	state, _ := otpState(t)
	if err := state.secrets.vault.Set(prodPasswordName, "already-saved"); err != nil {
		t.Fatal(err)
	}
	if err := state.secrets.vault.Set(prodOTPName, "otpauth://totp/Prod:deploy?secret="+testOTPSeed); err != nil {
		t.Fatal(err)
	}
	editProduction(t, state)
	if !state.editor.otpSaved {
		t.Fatal("the dialog does not say the host has a secret")
	}
	state.Click(hitDialogOTPRemove)
	done := make(chan struct{})
	go func() {
		state.Click(hitDialogSubmit)
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(3 * time.Second):
		t.Fatal("removing an OTP secret while a password was filled blocked")
	}
	if state.modal != modalNone {
		t.Fatalf("submit failed: %q", state.dialogError)
	}
	if _, found, err := state.secrets.vault.Get(prodOTPName); err != nil || found {
		t.Fatalf("the secret was not removed: found %v, %v", found, err)
	}
	if password, found, err := state.secrets.vault.Get(prodPasswordName); err != nil || !found || password != "already-saved" {
		t.Fatalf("password was not kept: %q, %v, %v", password, found, err)
	}
}

// mutableOTPState is a state whose clock a test moves by hand, to see the shown
// code cross from one period to the next.
func mutableOTPState(t *testing.T, now *time.Time) *State {
	t.Helper()
	_, options := newWorld(t)
	options.WallNow = func() time.Time { return *now }
	return newTestState(t, options)
}

func saveProdTOTP(t *testing.T, state *State) {
	t.Helper()
	if err := state.secrets.vault.Set(prodOTPName, "otpauth://totp/Prod:deploy?secret="+testOTPSeed); err != nil {
		t.Fatal(err)
	}
}

func TestShowingTheCurrentCodeGivesTheCodeAndItsSeconds(t *testing.T) {
	state, _ := otpState(t)
	saveProdTOTP(t, state)
	editProduction(t, state)
	if !state.editor.otpSaved {
		t.Fatal("the dialog does not say the host has a secret")
	}
	state.Click(hitDialogOTPShow)
	if !state.editor.otpShown {
		t.Fatal("pressing Show did not open the current code")
	}
	secret, _ := otp.Parse("otpauth://totp/Prod:deploy?secret=" + testOTPSeed)
	now := time.Unix(59, 0)
	wantCode := secret.Code(now)
	wantLeft := int((secret.Remaining(now) + time.Second - 1) / time.Second)
	if state.editor.otpCode != wantCode || state.editor.otpCode != testOTPCode {
		t.Fatalf("shown code = %q, want %q", state.editor.otpCode, wantCode)
	}
	if state.editor.otpRemaining != wantLeft {
		t.Fatalf("remaining = %d, want %d", state.editor.otpRemaining, wantLeft)
	}
	_, texts := paintedTexts(state)
	if !contains(texts, wantCode) {
		t.Fatalf("the code is not painted: %q", texts)
	}
	if !contains(texts, fmt.Sprintf(state.messages.Tools.OTPRemainingFmt, wantLeft)) {
		t.Fatalf("the seconds left are not painted: %q", texts)
	}
	// Pressing the same button again hides the code and stops its repaint loop.
	state.Click(hitDialogOTPShow)
	if state.editor.otpShown || state.editor.otpRefresh != nil {
		t.Fatalf("pressing Hide left shown=%v, refresh=%v", state.editor.otpShown, state.editor.otpRefresh != nil)
	}
}

func TestWithoutASeedTheShowCodeEntryIsNotPainted(t *testing.T) {
	state := newTestState(t, testOptions(t))
	editProduction(t, state)
	state.editor.advancedOpen = true
	canvas, texts := paintedTexts(state)
	if !state.editor.otpSaved {
		if _, ok := hitByID(canvas, hitDialogOTPShow); ok {
			t.Fatal("a host without a secret offered to show a code")
		}
	}
	if contains(texts, state.messages.Tools.OTPShowCode) {
		t.Fatalf("a host without a secret painted the show-code button: %q", texts)
	}
}

func TestViewingACodeDoesNotAdvanceAnHOTPCounter(t *testing.T) {
	state, _ := otpState(t)
	if err := state.secrets.vault.Prepare(); err != nil {
		t.Fatal(err)
	}
	secret, _ := otp.Parse("otpauth://hotp/Prod:deploy?secret=" + testOTPSeed + "&counter=1")
	if err := state.secrets.vault.Set(prodOTPName, secret.String()); err != nil {
		t.Fatal(err)
	}
	editProduction(t, state)
	before, _, _ := state.secrets.vault.Get(prodOTPName)
	state.Click(hitDialogOTPShow)
	if state.editor.otpCode != secret.Code(time.Unix(59, 0)) {
		t.Fatalf("shown HOTP code = %q, want %q", state.editor.otpCode, secret.Code(time.Unix(59, 0)))
	}
	after, _, _ := state.secrets.vault.Get(prodOTPName)
	if before != after {
		t.Fatalf("viewing a code changed the vault: %q -> %q", before, after)
	}
	state.hideHostDialogOTPCode()
}

func TestCopyingTheCodePutsOnlyTheDigitsOnTheClipboard(t *testing.T) {
	state, _ := otpState(t)
	saveProdTOTP(t, state)
	var copied string
	state.options.SetClipboardText = func(value string) error {
		copied = value
		return nil
	}
	editProduction(t, state)
	state.Click(hitDialogOTPCopy)
	if copied != testOTPCode {
		t.Fatalf("clipboard = %q, want %q", copied, testOTPCode)
	}
	if strings.Trim(copied, "0123456789") != "" {
		t.Fatalf("clipboard holds more than the digits: %q", copied)
	}
	if state.status != state.messages.Tools.OTPCodeCopied {
		t.Fatalf("status = %q, want %q", state.status, state.messages.Tools.OTPCodeCopied)
	}
	if state.editor.value(fieldOTP) != "" {
		t.Fatalf("the shown code leaked into the new-secret field: %q", state.editor.value(fieldOTP))
	}
}

func TestTheShownCodeMovesOnWhenItsPeriodEnds(t *testing.T) {
	now := time.Unix(59, 0)
	state := mutableOTPState(t, &now)
	saveProdTOTP(t, state)
	editProduction(t, state)
	state.Click(hitDialogOTPShow)
	first := state.editor.otpCode
	if first != testOTPCode {
		t.Fatalf("first code = %q, want %q", first, testOTPCode)
	}
	now = time.Unix(60, 0)
	paintedTexts(state)
	secret, _ := otp.Parse("otpauth://totp/Prod:deploy?secret=" + testOTPSeed)
	if want := secret.Code(now); state.editor.otpCode != want {
		t.Fatalf("after the period ended the code = %q, want %q", state.editor.otpCode, want)
	}
	if state.editor.otpCode == first {
		t.Fatal("the code did not move on after its period ended")
	}
	state.hideHostDialogOTPCode()
}

func TestClosingTheDialogClearsTheShownCodeAndStopsItsRefresh(t *testing.T) {
	state, _ := otpState(t)
	saveProdTOTP(t, state)
	editProduction(t, state)
	state.Click(hitDialogOTPShow)
	if state.editor.otpRefresh == nil {
		t.Fatal("showing the code started no repaint loop")
	}
	state.Click(hitDialogCancel)
	if state.modal != modalNone {
		t.Fatalf("cancel left modal %d open", state.modal)
	}
	if state.editor.otpShown || state.editor.otpCode != "" || state.editor.otpRefresh != nil {
		t.Fatalf("closing left shown=%v code=%q refresh=%v", state.editor.otpShown, state.editor.otpCode, state.editor.otpRefresh != nil)
	}
}

func TestAnRDPHostKeepsAndRemovesItsOneTimeCodeSecret(t *testing.T) {
	state := newTestState(t, testOptions(t))
	state.Click(hitAddHost)
	state.editor.setProtocol(protocolRDP)
	typeInto(state, hitDialogLabel, "Windows")
	typeInto(state, hitDialogAddress, "win.example.com")
	typeInto(state, hitDialogUser, "Administrator")
	typeInto(state, hitDialogOTP, testOTPSeed)
	typeInto(state, hitDialogPassword, "secret")
	state.Click(hitDialogSubmit)
	if state.modal != modalNone {
		t.Fatalf("RDP host was refused: %q", state.dialogError)
	}
	var saved Host
	for _, host := range state.hosts {
		if host.Label == "Windows" {
			saved = host
		}
	}
	if saved.ID == 0 {
		t.Fatal("the RDP host was not saved")
	}
	name := hostSecretName(saved.CatalogID, hostOTPPart)
	if stored, found, err := state.secrets.vault.Get(name); err != nil || !found || !strings.Contains(stored, testOTPSeed) {
		t.Fatalf("RDP secret = %q found=%v err=%v", stored, found, err)
	}
	state.selectedHostID = saved.ID
	state.openEditHost()
	if state.modal != modalNewHost || !state.editor.otpSaved {
		t.Fatalf("editing the RDP host: modal %d saved %v", state.modal, state.editor.otpSaved)
	}
	canvas, _ := paintAt(state, gfx.Size{Width: 1400, Height: 2600})
	otpField, ok := hitByID(canvas, hitDialogOTP)
	if !ok || !otpField.Secure {
		t.Fatalf("the RDP secret field is not masked: found=%v hit=%+v", ok, otpField)
	}
	state.Click(hitDialogOTPRemove)
	state.Click(hitDialogSubmit)
	if state.modal != modalNone {
		t.Fatalf("removing the RDP secret failed: %q", state.dialogError)
	}
	if _, found, _ := state.secrets.vault.Get(name); found {
		t.Fatal("the RDP secret was not removed")
	}
}

// Closing the window must end the shown code's repaint loop, and stopping it
// more than once must not panic.
func TestClosingTheWindowStopsTheCodeRefresh(t *testing.T) {
	state, _ := otpState(t)
	saveProdTOTP(t, state)
	editProduction(t, state)
	state.Click(hitDialogOTPShow)
	if state.editor.otpRefresh == nil {
		t.Fatal("showing the code started no repaint loop")
	}
	state.Close()
	if state.editor.otpRefresh != nil {
		t.Fatal("closing the window left the code's repaint loop running")
	}
	// A second and third stop are no-ops, not a panic on a closed channel.
	state.stopOTPRefresh()
	state.stopOTPRefresh()
}

func TestViewingAnHOTPCodeStartsNoRefreshLoop(t *testing.T) {
	state, _ := otpState(t)
	if err := state.secrets.vault.Prepare(); err != nil {
		t.Fatal(err)
	}
	secret, _ := otp.Parse("otpauth://hotp/Prod:deploy?secret=" + testOTPSeed + "&counter=1")
	if err := state.secrets.vault.Set(prodOTPName, secret.String()); err != nil {
		t.Fatal(err)
	}
	editProduction(t, state)
	state.Click(hitDialogOTPShow)
	if state.editor.otpTicking {
		t.Fatal("an HOTP code was treated as following the clock")
	}
	if state.editor.otpRefresh != nil {
		t.Fatal("an HOTP code started a per-second repaint loop")
	}
	if state.editor.otpCode != secret.Code(time.Unix(59, 0)) || state.editor.otpRemaining != 0 {
		t.Fatalf("HOTP shown as code %q remaining %d", state.editor.otpCode, state.editor.otpRemaining)
	}
	state.hideHostDialogOTPCode()
}

func TestCollapsingAdvancedHidesTheShownCode(t *testing.T) {
	state, _ := otpState(t)
	saveProdTOTP(t, state)
	editProduction(t, state)
	if !state.editor.advancedOpen {
		t.Fatal("the advanced section did not open for a saved secret")
	}
	state.Click(hitDialogOTPShow)
	if !state.editor.otpShown {
		t.Fatal("the code was not shown")
	}
	state.Click(hitDialogAdvanced)
	if state.editor.advancedOpen {
		t.Fatal("the advanced section did not collapse")
	}
	if state.editor.otpShown || state.editor.otpRefresh != nil {
		t.Fatalf("collapsing left shown=%v refresh=%v", state.editor.otpShown, state.editor.otpRefresh != nil)
	}
}

func TestAChildDialogHidesTheShownCode(t *testing.T) {
	state, _ := otpState(t)
	saveProdTOTP(t, state)
	editProduction(t, state)
	state.Click(hitDialogOTPShow)
	if !state.editor.otpShown {
		t.Fatal("the code was not shown")
	}
	state.openHostProxyDialog()
	if state.modal == modalNewHost {
		t.Fatal("the child dialog did not open")
	}
	// The repaint that now draws the child dialog puts the code away.
	paintedTexts(state)
	if state.editor.otpShown || state.editor.otpRefresh != nil {
		t.Fatalf("a child dialog left shown=%v refresh=%v", state.editor.otpShown, state.editor.otpRefresh != nil)
	}
}

// The hosts list offers the current one-time code of a host that has a secret
// saved, and nothing at all for a host that has not.
func TestTheHostsListOffersTheCodeOnlyWhereASecretIsSaved(t *testing.T) {
	state, _ := otpState(t)
	saveProdTOTP(t, state)
	canvas, _ := paintedTexts(state)
	if _, ok := hitByID(canvas, hitHostOTP.At(int(state.hosts[0].ID))); !ok {
		t.Fatal("a host with a secret does not offer its current code")
	}
	if _, ok := hitByID(canvas, hitHostOTP.At(int(state.hosts[1].ID))); ok {
		t.Fatal("a host without a secret offers a current code")
	}
	// A host without a secret gives the row none of the button's room.
	if room := state.hostOTPRoom(state.hosts[1]); room != 0 {
		t.Fatalf("a host without a secret took %v of room", room)
	}
	if room := state.hostOTPRoom(state.hosts[0]); room != hostOTPButtonRoom {
		t.Fatalf("a host with a secret took %v of room, want %v", room, hostOTPButtonRoom)
	}
}

// The card view of the hosts page offers the same button, beside the
// checkbox of the card.
func TestTheCardsOfferTheCodeOnlyWhereASecretIsSaved(t *testing.T) {
	state, _ := otpState(t)
	saveProdTOTP(t, state)
	state.hostView = hostViewGrid
	canvas, _ := paintedTexts(state)
	if _, ok := hitByID(canvas, hitHostOTP.At(int(state.hosts[0].ID))); !ok {
		t.Fatal("a card whose host has a secret does not offer its current code")
	}
	if _, ok := hitByID(canvas, hitHostOTP.At(int(state.hosts[1].ID))); ok {
		t.Fatal("a card whose host has no secret offers a current code")
	}
}

// Pressing the button over a host's row shows the code and the seconds it
// stays valid, and the secret behind them never appears.
func TestTheCodeShownOverTheHostsListGivesTheCodeAndItsSeconds(t *testing.T) {
	state, _ := otpState(t)
	saveProdTOTP(t, state)
	paintedTexts(state)
	state.Click(hitHostOTP.At(int(state.hosts[0].ID)))
	if !state.hostOTP.open {
		t.Fatal("pressing the button did not open the current code")
	}
	secret, _ := otp.Parse("otpauth://totp/Prod:deploy?secret=" + testOTPSeed)
	now := time.Unix(59, 0)
	wantCode := secret.Code(now)
	wantLeft := int((secret.Remaining(now) + time.Second - 1) / time.Second)
	if state.hostOTP.code != wantCode || state.hostOTP.code != testOTPCode {
		t.Fatalf("shown code = %q, want %q", state.hostOTP.code, wantCode)
	}
	if state.hostOTP.remaining != wantLeft {
		t.Fatalf("remaining = %d, want %d", state.hostOTP.remaining, wantLeft)
	}
	_, texts := paintedTexts(state)
	if !contains(texts, wantCode) {
		t.Fatalf("the code is not painted: %q", texts)
	}
	if !contains(texts, fmt.Sprintf(state.messages.Tools.OTPRemainingFmt, wantLeft)) {
		t.Fatalf("the seconds left are not painted: %q", texts)
	}
	for _, text := range texts {
		if strings.Contains(text, testOTPSeed) {
			t.Fatalf("the secret was painted: %q", text)
		}
	}
	if strings.Contains(state.status, testOTPSeed) {
		t.Fatalf("the secret reached the status line: %q", state.status)
	}
}

// The code shown over the hosts list moves on when its period ends.
func TestTheCodeShownOverTheHostsListMovesOnWhenItsPeriodEnds(t *testing.T) {
	now := time.Unix(59, 0)
	state := mutableOTPState(t, &now)
	saveProdTOTP(t, state)
	paintedTexts(state)
	state.Click(hitHostOTP.At(int(state.hosts[0].ID)))
	first := state.hostOTP.code
	if first != testOTPCode {
		t.Fatalf("first code = %q, want %q", first, testOTPCode)
	}
	now = time.Unix(60, 0)
	paintedTexts(state)
	secret, _ := otp.Parse("otpauth://totp/Prod:deploy?secret=" + testOTPSeed)
	if want := secret.Code(now); state.hostOTP.code != want {
		t.Fatalf("after the period ended the code = %q, want %q", state.hostOTP.code, want)
	}
	if state.hostOTP.code == first {
		t.Fatal("the code did not move on after its period ended")
	}
}

// Copying from the popup over the hosts list puts only the digits on the
// clipboard.
func TestCopyingTheCodeFromTheHostsListPutsOnlyTheDigitsOnTheClipboard(t *testing.T) {
	state, _ := otpState(t)
	saveProdTOTP(t, state)
	var copied string
	state.options.SetClipboardText = func(value string) error {
		copied = value
		return nil
	}
	paintedTexts(state)
	state.Click(hitHostOTP.At(int(state.hosts[0].ID)))
	state.chooseHostOTP(hitHostOTPCopy)
	if copied != testOTPCode {
		t.Fatalf("clipboard = %q, want %q", copied, testOTPCode)
	}
	if strings.Trim(copied, "0123456789") != "" {
		t.Fatalf("clipboard holds more than the digits: %q", copied)
	}
	if state.status != state.messages.Tools.OTPCodeCopied {
		t.Fatalf("status = %q, want %q", state.status, state.messages.Tools.OTPCodeCopied)
	}
}

// Pressing the button again puts the code away and stops the repaint loop
// that keeps its count-down moving.
func TestClosingTheCodeOverTheHostsListStopsItsRefresh(t *testing.T) {
	state, _ := otpState(t)
	saveProdTOTP(t, state)
	paintedTexts(state)
	state.Click(hitHostOTP.At(int(state.hosts[0].ID)))
	if state.hostOTP.refresh == nil {
		t.Fatal("showing the code started no repaint loop")
	}
	state.Click(hitHostOTP.At(int(state.hosts[0].ID)))
	if state.hostOTP.open || state.hostOTP.code != "" || state.hostOTP.refresh != nil {
		t.Fatalf("closing left open=%v code=%q refresh=%v", state.hostOTP.open, state.hostOTP.code, state.hostOTP.refresh != nil)
	}
}

// Leaving the hosts page puts the code away, and so does closing the window:
// neither leaves the repaint loop running.
func TestLeavingTheHostsPageOrClosingTheWindowStopsTheCodeRefresh(t *testing.T) {
	state, _ := otpState(t)
	saveProdTOTP(t, state)
	paintedTexts(state)
	state.Click(hitHostOTP.At(int(state.hosts[0].ID)))
	if state.hostOTP.refresh == nil {
		t.Fatal("showing the code started no repaint loop")
	}
	state.activeSection = sectionTerminal
	paintedTexts(state)
	if state.hostOTP.open || state.hostOTP.refresh != nil {
		t.Fatalf("leaving the page left open=%v refresh=%v", state.hostOTP.open, state.hostOTP.refresh != nil)
	}
	state.activeSection = sectionHosts
	paintedTexts(state)
	state.Click(hitHostOTP.At(int(state.hosts[0].ID)))
	if state.hostOTP.refresh == nil {
		t.Fatal("showing the code started no repaint loop")
	}
	state.Close()
	if state.hostOTP.refresh != nil {
		t.Fatal("closing the window left the code's repaint loop running")
	}
}

// A code that does not follow the clock has no count-down to keep moving, so
// it starts no repaint loop.
func TestAnHOTPCodeShownOverTheHostsListStartsNoRefreshLoop(t *testing.T) {
	state, _ := otpState(t)
	if err := state.secrets.vault.Prepare(); err != nil {
		t.Fatal(err)
	}
	secret, _ := otp.Parse("otpauth://hotp/Prod:deploy?secret=" + testOTPSeed + "&counter=1")
	if err := state.secrets.vault.Set(prodOTPName, secret.String()); err != nil {
		t.Fatal(err)
	}
	paintedTexts(state)
	state.Click(hitHostOTP.At(int(state.hosts[0].ID)))
	if state.hostOTP.ticking {
		t.Fatal("an HOTP code was treated as following the clock")
	}
	if state.hostOTP.refresh != nil {
		t.Fatal("an HOTP code started a per-second repaint loop")
	}
	if state.hostOTP.code != secret.Code(time.Unix(59, 0)) || state.hostOTP.remaining != 0 {
		t.Fatalf("HOTP shown as code %q remaining %d", state.hostOTP.code, state.hostOTP.remaining)
	}
	state.hideHostOTP()
}
