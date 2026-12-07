// Modified for pshell in 2026 under the Apache License, Version 2.0.

package workbench

import (
	"testing"

	"github.com/vivaui/viva/gfx"
	"pshell/internal/sshconn"
)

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
				t.Fatalf("%s: restored host %+v, ok %v", test.name, restored, ok)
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
		t.Fatalf("load: %v, %v", report.outcome, err)
	}
	got := map[string]bool{}
	for _, host := range saved.Hosts {
		got[host.ID] = host.OTPAppend
	}
	if !got["host_ssh_append"] || !got["host_rdp_append"] {
		t.Fatalf("the append switches did not survive the state file: %v", got)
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
			if err := state.secrets.vault.Set(hostSecretName(host.CatalogID, hostPasswordPart), "hunter2"); err != nil {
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
				t.Fatalf("autofill = %v", got)
			}
			if len(fake.passwords) != 1 || fake.passwords[0] != "hunter2"+testOTPCode {
				t.Fatalf("%s sent %v, want the password and code together", test.name, fake.passwords)
			}
		})
	}
}

func TestAHostThatDidNotOptInNeverAppendsTheCode(t *testing.T) {
	state, world := otpState(t)
	if err := state.secrets.vault.Set(prodPasswordName, "hunter2"); err != nil {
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
	if len(fake.passwords) != 1 || fake.passwords[0] != "hunter2" {
		t.Fatalf("sent %v, want the password alone", fake.passwords)
	}
}

func TestAppendModeRetryAddsAFreshCodeAndKeepsTheSavedPassword(t *testing.T) {
	state, world := otpState(t)
	enableOTPAppend(t, state)
	if err := state.secrets.vault.Set(prodPasswordName, "hunter2"); err != nil {
		t.Fatal(err)
	}
	if err := state.secrets.vault.Set(prodOTPName, testOTPSeed); err != nil {
		t.Fatal(err)
	}
	fake := connect(t, state, world)
	askForPassword(state, fake, 1)
	if len(fake.passwords) != 1 || fake.passwords[0] != "hunter2"+testOTPCode {
		t.Fatalf("first attempt sent %v", fake.passwords)
	}
	// The server refused the answer and asked again.
	askForPassword(state, fake, 2)
	if state.modal != modalPassword {
		t.Fatalf("the retry did not open the password dialog (modal %d)", state.modal)
	}
	if _, found := vaultValue(t, state, prodPasswordName); !found {
		t.Fatal("an appended answer that was refused forgot the saved password")
	}
	state.Click(hitPasswordSave)
	typeInto(state, hitPasswordField, "hunter2")
	state.Click(hitPasswordSubmit)
	if len(fake.passwords) != 2 || fake.passwords[1] != "hunter2"+testOTPCode {
		t.Fatalf("the retry sent %v", fake.passwords)
	}
	session, _ := state.sessionByIDPointer(state.activeSessionID)
	if session.pendingSecretValue != "hunter2" {
		t.Fatalf("the retry staged %q, want the password without the code", session.pendingSecretValue)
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
		t.Fatalf("saved host %+v", host)
	}
	if value, found := vaultValue(t, state, otpName(host)); !found || value == "" {
		t.Fatalf("the RDP one-time code secret was not saved: %q, %v", value, found)
	}
	// Editing it again reports the saved secret and lets the user remove it.
	state.selectedHostID = host.ID
	state.hostSelections = nil
	state.openEditHost()
	if !state.editor.otpSaved || !state.editor.otpAppend {
		t.Fatalf("the edit form forgot the RDP secret or switch: saved %v, append %v", state.editor.otpSaved, state.editor.otpAppend)
	}
	state.Click(hitDialogOTPRemove)
	state.Click(hitDialogSubmit)
	if state.modal != modalNone {
		t.Fatalf("removing the RDP secret failed: %q", state.dialogError)
	}
	if _, found := vaultValue(t, state, otpName(host)); found {
		t.Fatal("the RDP one-time code secret was not removed")
	}
}
