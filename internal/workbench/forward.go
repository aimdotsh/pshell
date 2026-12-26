// Modified for pshell in 2026 under the Apache License, Version 2.0.

package workbench

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"net"
	"slices"
	"strconv"
	"strings"

	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/text"
	"github.com/vivaui/viva/ui"
	"pshell/internal/i18n"
	"pshell/internal/portforward"
	"pshell/internal/sshconn"
	"pshell/internal/vault"
)

// defaultForwardBindAddress keeps a newly created forward private to this
// computer. A record without an address means the same.
const defaultForwardBindAddress = "127.0.0.1"

type forwardRecord struct {
	ID          uint32
	Label       string
	Mode        portforward.Mode
	HostLabel   string
	HostAddress string
	HostUser    string
	HostPort    uint16
	// BindAddress is the address this device's listener binds to. Empty means
	// defaultForwardBindAddress; a non-loopback address comes only from this
	// device's ForwardBindAddresses or the user editing the dialog here.
	BindAddress     string
	LocalPort       uint16
	DestinationHost string
	DestinationPort uint16
	// Resume makes the forward wait through an automatic reconnect of its tab
	// and start again once it is connected, instead of stopping.
	Resume bool
	// AutoStart starts the forward whenever a tab connects to its host, so it
	// does not have to be opened by hand from the forwards page.
	AutoStart bool
	// ViaShell carries each connection through a relay program run in a shell on
	// the host, for a server that refuses forwarded channels: the shell becomes
	// the TCP stream. Relay is that program, with the tokens of a proxy command;
	// empty means defaultRelayCommand.
	ViaShell bool
	Relay    string
	// AuthUser, AuthSecret and AllowTargets are the dynamic proxy's client
	// login and destination allowlist. The secret itself is never here:
	// AuthSecret names its vault entry. They are empty for every other mode.
	AuthUser     string
	AuthSecret   string
	AllowTargets []string

	runner        *portforward.Forward
	runnerVersion uint64
	sessionID     uint32
	pending       bool
	starting      bool
	startID       uint64
	// reviveSessionID remembers the tab session whose automatic reconnect
	// exhausted its attempts while this Resume forward was waiting, so a later
	// network recovery that revives that tab re-attaches the forward too.
	reviveSessionID uint32
	lastError       string
	refusedNotified bool
	detail          string
	cells           [5]string
}

type forwardStartResult struct {
	forwardID uint32
	startID   uint64
	runner    *portforward.Forward
	err       error
}

// initForwardList names the forward list's rows by their forward numbers, so a
// row keeps its keyboard place as forwards are added above it or removed.
func (state *State) initForwardList() {
	state.forwardRowDecl = state.declareForwardRow
	state.forwardList.Key = func(row int) int {
		if row >= 0 && row < len(state.forwards) {
			return int(state.forwards[row].ID)
		}
		return row
	}
	state.forwardList.Label = func(row int) string {
		if row >= 0 && row < len(state.forwards) {
			return state.forwards[row].Label
		}
		return ""
	}
}

// syncForwardList makes the list show the forward the application selected.
func (state *State) syncForwardList() {
	row := -1
	for index := range state.forwards {
		if state.forwards[index].ID == state.selectedForwardID {
			row = index
			break
		}
	}
	state.forwardList.Select(row)
}

// takeForwardListSelection adopts the row a click or a key moved the list to.
func (state *State) takeForwardListSelection() {
	row := state.forwardList.Selected()
	if row >= 0 && row < len(state.forwards) {
		state.selectForward(state.forwards[row].ID)
	}
}

// forwardListKey moves the forward list's keyboard row: the arrows, Home and End
// and Page Up and Down, from a row that has the keyboard, as the canvas table
// did.
func (state *State) forwardListKey(event gfx.KeyEvent) (gfx.EventResult, bool) {
	if state.activeSection != sectionForwards || state.modal != modalNone {
		return gfx.EventResult{}, false
	}
	if event.Modifiers&(gfx.ModifierControl|gfx.ModifierMeta|gfx.ModifierAlt) != 0 {
		return gfx.EventResult{}, false
	}
	row, ok := event.Target.In(hitForwardRowList)
	if !ok {
		return gfx.EventResult{}, false
	}
	last := len(state.forwards) - 1
	if last < 0 {
		return gfx.EventResult{}, false
	}
	first, lastVisible := state.forwardList.Visible()
	page := max(lastVisible-first, 1)
	switch event.Key {
	case gfx.KeyUp:
		row--
	case gfx.KeyDown:
		row++
	case gfx.KeyPageUp:
		row -= page
	case gfx.KeyPageDown:
		row += page
	case gfx.KeyHome:
		row = 0
	case gfx.KeyEnd:
		row = last
	default:
		return gfx.EventResult{}, false
	}
	row = min(max(row, 0), last)
	state.forwardList.Select(row)
	state.forwardList.ScrollIntoView(row)
	state.takeForwardListSelection()
	return gfx.EventResult{
		Handled: true, Repaint: true,
		Focus: hitForwardRowList.At(row), FocusVisible: true,
	}, true
}

// listenHost is the address the listener binds to, with older records that
// saved no address kept on loopback.
func (forward *forwardRecord) listenHost() string {
	if forward.BindAddress == "" {
		return defaultForwardBindAddress
	}
	return forward.BindAddress
}

func (forward *forwardRecord) listenAddress() string {
	return net.JoinHostPort(forward.listenHost(), strconv.Itoa(int(forward.LocalPort)))
}

func (forward *forwardRecord) canResume() bool {
	return forward.Resume && net.ParseIP(forward.listenHost()).IsLoopback()
}

// forwardBindKey names a forward in the device-local listener map. It is the
// identity the shared records carry (see the "forwards" record key), so renaming a
// forward on another device does not detach this device's address from it.
func forwardBindKey(forward forwardRecord) string {
	return joinKey(forward.savedMode(), forward.HostAddress, forward.HostUser,
		strconv.Itoa(int(forward.HostPort)), strconv.Itoa(int(forward.LocalPort)),
		forward.DestinationHost, strconv.Itoa(int(forward.DestinationPort)))
}

// bindAddressForSave keeps the default out of the device document, so a forward
// that never changed the setting needs no local entry.
func bindAddressForSave(address string) string {
	if address == defaultForwardBindAddress {
		return ""
	}
	return address
}

// validForwardBindAddress reports whether address is a literal IP address, the
// only form the listener accepts. An empty address means the default.
func validForwardBindAddress(address string) bool {
	return address == "" || net.ParseIP(address) != nil
}

func (forward *forwardRecord) destination() string {
	if forward.Mode != portforward.ModeLocal && forward.Mode != portforward.ModeRemote {
		return ""
	}
	return net.JoinHostPort(forward.DestinationHost, strconv.Itoa(int(forward.DestinationPort)))
}

func (forward *forwardRecord) displayListener(messages i18n.Messages) string {
	address := forward.listenAddress()
	if forward.Mode == portforward.ModeRemote {
		return fmt.Sprintf(messages.ForwardRemoteListenerFmt, address)
	}
	return address
}

func (forward *forwardRecord) displayDestination(messages i18n.Messages) string {
	switch forward.Mode {
	case portforward.ModeSOCKS5:
		return messages.ForwardModeSOCKS5
	case portforward.ModeHTTPConnect:
		return messages.ForwardModeHTTPConnect
	default:
		return forward.destination()
	}
}

func (forward *forwardRecord) savedMode() string {
	switch forward.Mode {
	case portforward.ModeRemote:
		return "remote"
	case portforward.ModeSOCKS5:
		return "socks5"
	case portforward.ModeHTTPConnect:
		return "http-connect"
	default:
		return ""
	}
}

func (forward forwardRecord) matchesHost(host Host) bool {
	return forward.HostAddress == host.Address && forward.HostUser == host.User && forward.HostPort == host.Port
}

// relayCommand is the program a ViaShell forward runs on the host.
func (forward *forwardRecord) relayCommand() string {
	if command := strings.TrimSpace(forward.Relay); command != "" {
		return command
	}
	return defaultRelayCommand
}

func (forward *forwardRecord) refresh(messages i18n.Messages, hostAvailable bool) {
	status := messages.ForwardStopped
	forward.detail = forward.lastError
	switch {
	case !hostAvailable:
		status = messages.ForwardHostUnavailable
	case forward.pending:
		status = messages.ForwardWaiting
		forward.detail = ""
	case forward.starting:
		status = messages.ForwardStarting
		forward.detail = ""
	case forward.runner != nil:
		runtime := forward.runner.Status()
		forward.runnerVersion = runtime.Version
		if runtime.LastError != nil {
			forward.lastError = runtime.LastError.Error()
			forward.detail = forwardFailureText(messages, *forward, runtime.LastError)
			status = messages.ForwardRunningError
		} else {
			forward.lastError = ""
			forward.refusedNotified = false
			forward.detail = fmt.Sprintf(messages.ForwardTrafficFmt, runtime.Accepted, runtime.Uploaded, runtime.Downloaded)
			status = fmt.Sprintf(messages.ForwardRunningFmt, runtime.Active)
		}
	case forward.lastError != "":
		status = messages.ForwardStoppedError
	}
	forward.cells = [5]string{forward.Label, forward.HostLabel, forward.displayListener(messages), forward.displayDestination(messages), status}
}

// forwardFailureText is what a failed connection says in the page: a server
// that refuses the channel gets an explanation naming the way out instead of
// the protocol's own words.
func forwardFailureText(messages i18n.Messages, forward forwardRecord, err error) string {
	if !sshconn.IsChannelRefused(err) {
		return err.Error()
	}
	if forward.ViaShell {
		return messages.ForwardRelayRefused
	}
	return messages.ForwardRefusedHint
}

func (forward *forwardRecord) stop() {
	if forward.runner != nil {
		runner := forward.runner
		if forward.Mode == portforward.ModeRemote {
			go runner.Close()
		} else {
			runner.CloseAsync()
		}
	}
	forward.runner = nil
	forward.runnerVersion = 0
	forward.sessionID = 0
	forward.pending = false
	forward.starting = false
	forward.startID = 0
	forward.reviveSessionID = 0
	forward.refusedNotified = false
}

// hold closes what the forward runs and leaves it waiting for its session to
// connect again, as it waits for a session that is still connecting.
func (forward *forwardRecord) hold() {
	sessionID := forward.sessionID
	forward.stop()
	forward.sessionID = sessionID
	forward.pending = true
	forward.lastError = ""
}

type forwardEditor struct {
	label           text.Editor
	bindAddress     text.Editor
	localPort       text.Editor
	destinationHost text.Editor
	destinationPort text.Editor
	hostID          uint32
	// hostChoice is the page host combobox's value: when the user picks a host
	// it changes, and the dialog adopts it.
	hostChoice uint32
	// hostChoices are the hosts the combobox offers, rebuilt when the dialog is
	// declared.
	hostChoices []uint32
	// hostRow is the labelled row the host combobox sits in.
	hostRow   ui.FormFieldState
	mode      portforward.Mode
	resume    bool
	autoStart bool
	viaShell  bool
	relay     text.Editor
	// authUser, authPassword and allowTargets configure a dynamic proxy. The
	// saved secret is not shown: authSecret is its vault name, and an empty
	// secret field on an edit keeps whatever that entry holds.
	authUser        text.Editor
	authPassword    text.Editor
	allowTargets    text.Editor
	authSecret      string
	authSecretSaved bool
	editing         bool
	forwardID       uint32
	// dialogBody is where the dialog body laid out the controls painted by hand.
	dialogBody forwardDialogBody
	// The dialog's text fields are page fields, indexed by forwardField: a labelled row and a
	// text bound to the editor above, which the dialog binds when it is first declared.
	rows  [forwardFieldCount]ui.FormFieldState
	texts [forwardFieldCount]ui.Field
	bound bool
}

// forwardDialogBody is where the forward editor's body put each control it
// paints by hand.
type forwardDialogBody struct {
	viaShell, viaShellHelp   ui.Box
	resume, resumeHelp       ui.Box
	autoStart, autoStartHelp ui.Box
}

type forwardField uint8

const (
	forwardFieldLabel forwardField = iota
	forwardFieldBindAddress
	forwardFieldLocalPort
	forwardFieldDestinationHost
	forwardFieldDestinationPort
	forwardFieldRelay
	forwardFieldAuthUser
	forwardFieldAuthPassword
	forwardFieldAllowTargets
	forwardFieldCount
)

func (editor *forwardEditor) field(field forwardField) *text.Editor {
	switch field {
	case forwardFieldLabel:
		return &editor.label
	case forwardFieldBindAddress:
		return &editor.bindAddress
	case forwardFieldLocalPort:
		return &editor.localPort
	case forwardFieldDestinationHost:
		return &editor.destinationHost
	case forwardFieldRelay:
		return &editor.relay
	case forwardFieldAuthUser:
		return &editor.authUser
	case forwardFieldAuthPassword:
		return &editor.authPassword
	case forwardFieldAllowTargets:
		return &editor.allowTargets
	default:
		return &editor.destinationPort
	}
}

func (editor *forwardEditor) value(field forwardField) string {
	return strings.TrimSpace(editor.field(field).String())
}

func (editor *forwardEditor) reset(hostID uint32) {
	*editor = forwardEditor{hostID: hostID, hostChoice: hostID}
	digits := func(value rune) bool { return value >= '0' && value <= '9' }
	editor.localPort.Restrict(digits, 5)
	editor.destinationPort.Restrict(digits, 5)
	editor.bindAddress.Insert(defaultForwardBindAddress)
	editor.localPort.Insert("8080")
	editor.destinationPort.Insert("80")
	editor.relay.Insert(defaultRelayCommand)
}

func (editor *forwardEditor) load(forward forwardRecord, hostID uint32) {
	*editor = forwardEditor{
		hostID:     hostID,
		hostChoice: hostID,
		mode:       forward.Mode,
		resume:     forward.Resume,
		autoStart:  forward.AutoStart,
		viaShell:   forward.ViaShell,
		authSecret: forward.AuthSecret,
		editing:    true,
		forwardID:  forward.ID,
	}
	digits := func(value rune) bool { return value >= '0' && value <= '9' }
	editor.localPort.Restrict(digits, 5)
	editor.destinationPort.Restrict(digits, 5)
	editor.label.Insert(forward.Label)
	editor.bindAddress.Insert(forward.listenHost())
	editor.localPort.Insert(strconv.Itoa(int(forward.LocalPort)))
	if forward.DestinationHost != "" {
		editor.destinationHost.Insert(forward.DestinationHost)
	}
	if forward.DestinationPort != 0 {
		editor.destinationPort.Insert(strconv.Itoa(int(forward.DestinationPort)))
	}
	editor.relay.Insert(forward.relayCommand())
	editor.authUser.Insert(forward.AuthUser)
	editor.allowTargets.Insert(strings.Join(forward.AllowTargets, ", "))
}

func (editor *forwardEditor) usesClientDestination() bool {
	return modeUsesClientDestination(editor.mode)
}

// relayCommand is the program a ViaShell forward runs on the host, as typed.
func (editor *forwardEditor) relayCommand() string {
	if command := strings.TrimSpace(editor.relay.String()); command != "" {
		return command
	}
	return defaultRelayCommand
}

// modeUsesClientDestination reports whether a forward of this kind ends at the
// client, so the destination fields are not shown.
func modeUsesClientDestination(mode portforward.Mode) bool {
	return mode == portforward.ModeSOCKS5 || mode == portforward.ModeHTTPConnect
}

// modeUsesServerDestination reports whether a forward of this kind dials its
// destination through the SSH server, which is when relaying through the host's
// shell can stand in for a forwarded channel. A remote forward listens on the
// server and dials locally, so it cannot.
func modeUsesServerDestination(mode portforward.Mode) bool {
	return mode != portforward.ModeRemote
}

func (editor *forwardEditor) port(field forwardField) (uint16, bool) {
	value, err := strconv.Atoi(editor.value(field))
	if err != nil || value < 1 || value > 65535 {
		return 0, false
	}
	return uint16(value), true
}

// bindHost is the address the editor will bind to, with an empty field falling
// back to the private default.
func (editor *forwardEditor) bindHost() string {
	if value := editor.value(forwardFieldBindAddress); value != "" {
		return value
	}
	return defaultForwardBindAddress
}

// bindExposed reports whether the chosen address reaches beyond this computer
// (or beyond the SSH server, for a remote forward), which is what the dialog
// warns about.
func (editor *forwardEditor) bindExposed() bool {
	ip := net.ParseIP(editor.bindHost())
	return ip != nil && !ip.IsLoopback()
}

// splitForwardAllowTargets turns the dialog's comma- or line-separated targets
// into the entries a proxy policy takes.
func splitForwardAllowTargets(value string) []string {
	fields := strings.FieldsFunc(value, func(character rune) bool {
		return character == ',' || character == '\n' || character == '\r'
	})
	targets := make([]string, 0, len(fields))
	for _, field := range fields {
		if target := strings.TrimSpace(field); target != "" {
			targets = append(targets, target)
		}
	}
	return targets
}

// forwardProxyCredentialError says which field holds a credential the mode's
// protocol cannot carry: a SOCKS5 client counts the user name and the secret in
// one byte, and an HTTP Basic client sends the user name before the first
// colon, so a name with a colon in it can never match.
func (state *State) forwardProxyCredentialError(mode portforward.Mode, user, credential string) string {
	switch mode {
	case portforward.ModeSOCKS5:
		limit := portforward.Socks5CredentialLimit()
		if len(user) > limit {
			return fmt.Sprintf(state.messages.ErrForwardProxyUserTooLongFmt, limit)
		}
		if len(credential) > limit {
			return fmt.Sprintf(state.messages.ErrForwardProxySecretTooLongFmt, limit)
		}
	case portforward.ModeHTTPConnect:
		if strings.Contains(user, ":") {
			return state.messages.ErrForwardProxyUserColon
		}
		encoded := base64.StdEncoding.EncodedLen(len(user) + 1 + len(credential))
		if limit := portforward.HTTPConnectCredentialLimit(); encoded > limit {
			return fmt.Sprintf(state.messages.ErrForwardProxyHeaderFmt, limit)
		}
	}
	return ""
}

// proxyPolicyError checks the dynamic proxy's login and allowlist with the same
// parser that Start uses, so the dialog cannot save a rule that cannot start.
// A blank secret field stands for the saved credential, so the saved value is
// what gets checked: a rule kept across a switch of protocol has to survive the
// new protocol's limits too.
func (editor *forwardEditor) proxyPolicyError(state *State) string {
	user := strings.TrimSpace(editor.authUser.String())
	if user == "" {
		return state.messages.ErrForwardProxyUserRequired
	}
	targets := splitForwardAllowTargets(editor.allowTargets.String())
	if len(targets) == 0 {
		return state.messages.ErrForwardProxyAllowRequired
	}
	credential := editor.authPassword.String()
	if credential == "" {
		if !(editor.authSecret != "" && editor.authSecretSaved) {
			return state.messages.ErrForwardProxyPasswordRequired
		}
		vaultFile := state.secrets.vault
		if vaultFile == nil {
			return fmt.Sprintf(state.messages.ErrForwardProxyVaultFmt, state.messages.VaultUnavailable)
		}
		value, found, err := vaultFile.Get(forwardProxySecretName(editor.authSecret))
		if err != nil {
			return fmt.Sprintf(state.messages.ErrForwardProxyVaultFmt, state.vaultErrorText(err))
		}
		if !found {
			return state.messages.ErrForwardProxyPasswordRequired
		}
		credential = value
	}
	if message := state.forwardProxyCredentialError(editor.mode, user, credential); message != "" {
		return message
	}
	if err := portforward.ValidatePolicy(editor.mode, &portforward.Policy{Username: user, Password: credential, AllowTargets: targets}); err != nil {
		return fmt.Sprintf(state.messages.ErrForwardProxyAllowFmt, err.Error())
	}
	return ""
}

func (editor *forwardEditor) validate(state *State) string {
	if editor.value(forwardFieldLabel) == "" {
		return state.messages.ErrForwardNameRequired
	}
	if _, ok := state.hostByID(editor.hostID); !ok {
		if editor.editing {
			return state.messages.ErrForwardHostMissing
		}
		return state.messages.ErrForwardHostRequired
	}
	if !validForwardBindAddress(editor.value(forwardFieldBindAddress)) {
		return state.messages.ErrForwardBindInvalid
	}
	if editor.usesClientDestination() && editor.bindExposed() {
		return state.messages.ErrForwardProxyBind
	}
	if editor.usesClientDestination() {
		if message := editor.proxyPolicyError(state); message != "" {
			return message
		}
	}
	if _, ok := editor.port(forwardFieldLocalPort); !ok {
		return state.messages.ErrForwardPortInvalid
	}
	if !editor.usesClientDestination() {
		if _, ok := editor.port(forwardFieldDestinationPort); !ok {
			return state.messages.ErrForwardPortInvalid
		}
		destination := editor.value(forwardFieldDestinationHost)
		if destination == "" || strings.ContainsAny(destination, " \t\r\n") {
			return state.messages.ErrForwardDestinationRequired
		}
	}
	if editor.viaShell && modeUsesServerDestination(editor.mode) {
		if err := sshconn.CheckRelay(sshconn.Relay{Command: editor.relayCommand()}); err != nil {
			return fmt.Sprintf(state.messages.ErrForwardRelayFmt, err.Error())
		}
	}
	// A port may sit on several forwards: the catalog keeps only names unique,
	// and which of them gets to listen is decided when a forward starts.
	for _, forward := range state.forwards {
		if editor.editing && forward.ID == editor.forwardID {
			continue
		}
		if strings.EqualFold(forward.Label, editor.value(forwardFieldLabel)) {
			return state.messages.ErrForwardNameTaken
		}
	}
	return ""
}

func (editor *forwardEditor) record(id uint32, host Host) forwardRecord {
	localPort, _ := editor.port(forwardFieldLocalPort)
	forward := forwardRecord{
		ID: id, Label: editor.value(forwardFieldLabel), Mode: editor.mode,
		HostLabel: host.Label, HostAddress: host.Address, HostUser: host.User, HostPort: host.Port,
		BindAddress: bindAddressForSave(editor.bindHost()),
		LocalPort:   localPort, Resume: editor.resume, AutoStart: editor.autoStart,
	}
	if editor.viaShell && modeUsesServerDestination(editor.mode) {
		forward.ViaShell, forward.Relay = true, editor.relayCommand()
	}
	if editor.usesClientDestination() {
		forward.AuthUser = strings.TrimSpace(editor.authUser.String())
		forward.AuthSecret = editor.authSecret
		forward.AllowTargets = splitForwardAllowTargets(editor.allowTargets.String())
	} else {
		forward.DestinationHost = editor.value(forwardFieldDestinationHost)
		forward.DestinationPort, _ = editor.port(forwardFieldDestinationPort)
	}
	return forward
}

// forwardHostChoices are the hosts a forward can travel through: the SSH hosts
// that start their own connection rather than a mosh one.
func (state *State) forwardHostChoices() []uint32 {
	editor := &state.forwardEditor
	choices := editor.hostChoices[:0]
	for _, host := range state.hosts {
		if host.isSSH() && !host.mosh() {
			choices = append(choices, host.ID)
		}
	}
	editor.hostChoices = choices
	return choices
}

// applyForwardHostChoice commits a host chosen in the page combobox.
func (state *State) applyForwardHostChoice(id uint32) {
	if _, ok := state.hostByID(id); !ok {
		return
	}
	state.forwardEditor.hostID = id
}

func (state *State) openForwardDialog() {
	if len(state.hosts) == 0 {
		state.showActionWarning(state.messages.ForwardDialogTitle, state.messages.ErrForwardHostRequired)
		return
	}
	hostID := state.selectedHostID
	if host, ok := state.hostByID(hostID); !ok || !host.isSSH() || host.mosh() {
		hostID = 0
		for _, host := range state.hosts {
			if host.isSSH() && !host.mosh() {
				hostID = host.ID
				break
			}
		}
	}
	if hostID == 0 {
		state.showActionWarning(state.messages.ForwardDialogTitle, state.messages.ErrForwardHostRequired)
		return
	}
	state.forwardEditor.reset(hostID)
	state.forwardDialogError = ""
	state.modal = modalNewForward
}

func (state *State) openEditForwardID(id uint32) {
	forward, ok := state.forwardByID(id)
	if !ok {
		return
	}
	state.selectedForwardID = id
	// The host the forward travels through is chosen explicitly: falling back to
	// the first SSH host would move the tunnel to another machine as soon as the
	// original one was removed, while the user only meant to change a port.
	hostID := uint32(0)
	if host, ok := state.forwardHost(forward); ok {
		hostID = host.ID
	}
	state.forwardEditor.load(forward, hostID)
	if forward.AuthSecret != "" {
		state.forwardEditor.authSecretSaved = state.forwardProxySecretExists(forward.AuthSecret)
	}
	state.forwardDialogError = ""
	state.modal = modalNewForward
}

func (state *State) clickForwardDialog(id gfx.ID) {
	switch id {
	case hitForwardDialogClose, hitForwardDialogCancel:
		state.closeForwardDialog()
		state.status = state.messages.StatusEditCanceled
	case hitForwardDialogResume:
		state.forwardEditor.resume = !state.forwardEditor.resume
	case hitForwardDialogAutoStart:
		state.forwardEditor.autoStart = !state.forwardEditor.autoStart
	case hitForwardDialogViaShell:
		state.forwardEditor.viaShell = !state.forwardEditor.viaShell
	case hitForwardDialogSubmit:
		state.submitForwardDialog()
	}
}

// forwardProxySecretName is where a dynamic proxy's client secret is kept in
// the vault. The id is random and travels with the record, so the secret is
// never written to the settings file or an export.
func forwardProxySecretName(secretID string) string { return "forward:" + secretID + ":proxy" }

// isForwardProxySecret reports whether a vault name holds a local proxy's
// client credential. Such a secret stays out of a whole-machine backup.
func isForwardProxySecret(name string) bool {
	return strings.HasPrefix(name, "forward:") && strings.HasSuffix(name, ":proxy")
}

func freshForwardSecretID() string {
	var random [16]byte
	if _, err := rand.Read(random[:]); err != nil {
		panic("workbench: no randomness for a forward secret id: " + err.Error())
	}
	return "fwd_" + hex.EncodeToString(random[:])
}

func (state *State) forwardProxySecretExists(secretID string) bool {
	if secretID == "" || state.secrets.vault == nil {
		return false
	}
	_, found, err := state.secrets.vault.Get(forwardProxySecretName(secretID))
	return err == nil && found
}

// forwardProxyPolicy reads a dynamic forward's saved credentials and builds the
// policy Start requires. A rule saved before this hardening has none, so its
// message tells the user what to edit rather than starting an unauthenticated
// listener.
func (state *State) forwardProxyPolicy(forward forwardRecord) (*portforward.Policy, error) {
	if forward.AuthUser == "" || forward.AuthSecret == "" || len(forward.AllowTargets) == 0 {
		return nil, errors.New(state.messages.ForwardProxyPolicyMissing)
	}
	vaultFile := state.secrets.vault
	if vaultFile == nil {
		return nil, fmt.Errorf(state.messages.ErrForwardProxyVaultFmt, state.messages.VaultUnavailable)
	}
	value, found, err := vaultFile.Get(forwardProxySecretName(forward.AuthSecret))
	if err != nil {
		return nil, fmt.Errorf(state.messages.ErrForwardProxyVaultFmt, state.vaultErrorText(err))
	}
	if !found {
		return nil, errors.New(state.messages.ForwardProxyPolicyMissing)
	}
	if message := state.forwardProxyCredentialError(forward.Mode, forward.AuthUser, value); message != "" {
		return nil, errors.New(message)
	}
	return &portforward.Policy{Username: forward.AuthUser, Password: value, AllowTargets: forward.AllowTargets}, nil
}

// applyForwardVaultChanges commits secret changes and the configuration write
// as one unit. A failed configuration write rolls the vault back, so a rule
// whose record stayed behind still has the credential it refers to.
func (state *State) applyForwardVaultChanges(changes []vault.Change, commit func() error) error {
	if len(changes) == 0 {
		return commit()
	}
	vaultFile := state.secrets.vault
	if vaultFile == nil {
		return errors.New(state.messages.VaultUnavailable)
	}
	if err := vaultFile.Prepare(); err != nil {
		return err
	}
	return vaultFile.ApplyWithCommit(changes, commit)
}

// persistForwardChange writes a forward change to the store and refuses to
// swallow a conflict. The ordinary save lets another window's records win and
// reports success; that would leave a vault entry beside records it was not
// committed with, so a forward commit wants the conflict back.
func (state *State) persistForwardChange() error {
	return state.persistSnapshot(false)
}

// notifyForwardChange tells the other windows that a forward record changed, so
// each of them stops a listener the change no longer describes. It runs after
// the vault transaction has closed: the windows it wakes read the shared vault
// too, and reading it while the transaction still holds it would deadlock.
func (state *State) notifyForwardChange() {
	if state.options.Group != nil && state.configBase.stored {
		state.options.Group.settingsChanged(state)
	}
}

// forwardCommitError is what the dialog reports when the vault and the
// configuration could not agree: the write's own words, and — when the vault
// could not roll back — the vault's diagnosis beside them, never one hiding
// the other.
func (state *State) forwardCommitError(commitErr string, err error) string {
	vaultText := fmt.Sprintf(state.messages.ErrForwardProxyVaultFmt, state.vaultErrorText(err))
	if commitErr == "" {
		return vaultText
	}
	return errors.Join(errors.New(commitErr), errors.New(vaultText)).Error()
}

func (state *State) submitForwardDialog() {
	editor := &state.forwardEditor
	if state.forwardDialogError = editor.validate(state); state.forwardDialogError != "" {
		return
	}
	host, _ := state.hostByID(editor.hostID)
	dynamic := editor.usesClientDestination()
	typedSecret := ""
	if dynamic {
		typedSecret = editor.authPassword.String()
	}
	if editor.editing {
		index := slices.IndexFunc(state.forwards, func(forward forwardRecord) bool {
			return forward.ID == editor.forwardID
		})
		if index < 0 {
			// The forward this dialog was opened on is gone: saving must not
			// quietly become a second copy of it under a new number.
			state.forwardDialogError = state.messages.ErrForwardEditMissing
			return
		}
		previous := state.forwards[index]
		updated := previous
		updated.Label = editor.value(forwardFieldLabel)
		updated.Mode = editor.mode
		updated.HostLabel = host.Label
		updated.HostAddress = host.Address
		updated.HostUser = host.User
		updated.HostPort = host.Port
		updated.BindAddress = bindAddressForSave(editor.bindHost())
		updated.LocalPort, _ = editor.port(forwardFieldLocalPort)
		updated.Resume = editor.resume
		updated.AutoStart = editor.autoStart
		updated.ViaShell, updated.Relay = false, ""
		if editor.viaShell && modeUsesServerDestination(editor.mode) {
			updated.ViaShell, updated.Relay = true, editor.relayCommand()
		}
		updated.lastError = ""
		if dynamic {
			updated.AuthUser = strings.TrimSpace(editor.authUser.String())
			updated.AllowTargets = splitForwardAllowTargets(editor.allowTargets.String())
			updated.DestinationHost, updated.DestinationPort = "", 0
			switch {
			case typedSecret != "":
				// A rotated credential takes a fresh name. The configuration
				// change is what tells every window to stop the listener still
				// running with the old secret compiled into its policy; reusing
				// the name would leave no difference to broadcast.
				updated.AuthSecret = freshForwardSecretID()
				editor.authSecret = updated.AuthSecret
			case updated.AuthSecret != "" && editor.authSecretSaved:
				// Keep the saved secret the blank field stands for.
			default:
				state.forwardDialogError = state.messages.ErrForwardProxyPasswordRequired
				return
			}
		} else {
			updated.AuthUser, updated.AuthSecret, updated.AllowTargets = "", "", nil
			updated.DestinationHost = editor.value(forwardFieldDestinationHost)
			updated.DestinationPort, _ = editor.port(forwardFieldDestinationPort)
		}
		var changes []vault.Change
		if dynamic && typedSecret != "" {
			changes = append(changes, vault.Change{Name: forwardProxySecretName(updated.AuthSecret), Value: typedSecret})
		}
		if previous.AuthSecret != "" && previous.AuthSecret != updated.AuthSecret {
			changes = append(changes, vault.Change{Name: forwardProxySecretName(previous.AuthSecret), Delete: true})
		}
		commitErr := ""
		commit := func() error {
			state.forwards[index] = updated
			if err := state.persistForwardChange(); err != nil {
				// The rule, its credential and its running listener stay as
				// they were.
				state.forwards[index] = previous
				commitErr = fmt.Sprintf(state.messages.StatusSaveFailedFmt, err)
				return err
			}
			// The configuration is committed: now the running state follows it.
			state.forwards[index].stop()
			state.releaseForwardTunnel(previous.sessionID)
			state.syncLinkWatch()
			state.status = state.messages.ForwardUpdated + state.forwards[index].Label
			return nil
		}
		if err := state.applyForwardVaultChanges(changes, commit); err != nil {
			state.forwardDialogError = state.forwardCommitError(commitErr, err)
			return
		}
		state.notifyForwardChange()
		state.closeForwardDialog()
		return
	}
	forward := editor.record(state.nextForwardID, host)
	var changes []vault.Change
	if dynamic {
		if typedSecret == "" {
			state.forwardDialogError = state.messages.ErrForwardProxyPasswordRequired
			return
		}
		if forward.AuthSecret == "" {
			forward.AuthSecret = freshForwardSecretID()
			editor.authSecret = forward.AuthSecret
		}
		changes = append(changes, vault.Change{Name: forwardProxySecretName(forward.AuthSecret), Value: typedSecret})
	}
	forward.refresh(state.messages, true)
	previousSelected, previousNext := state.selectedForwardID, state.nextForwardID
	commitErr := ""
	commit := func() error {
		state.forwards = append(state.forwards, forward)
		state.selectedForwardID = forward.ID
		state.nextForwardID++
		state.refreshForwardCount()
		state.status = state.messages.ForwardAdded + forward.Label
		if err := state.persistForwardChange(); err != nil {
			state.forwards = state.forwards[:len(state.forwards)-1]
			state.selectedForwardID, state.nextForwardID = previousSelected, previousNext
			state.refreshForwardCount()
			commitErr = fmt.Sprintf(state.messages.StatusSaveFailedFmt, err)
			return err
		}
		return nil
	}
	if err := state.applyForwardVaultChanges(changes, commit); err != nil {
		state.forwardDialogError = state.forwardCommitError(commitErr, err)
		return
	}
	state.notifyForwardChange()
	state.closeForwardDialog()
}

func (state *State) closeForwardDialog() {
	state.modal = modalNone
	state.forwardDialogError = ""
	state.forwardEditor = forwardEditor{}
}

func (state *State) clickForwards(id gfx.ID) {
	if state.activeSection != sectionForwards || state.modal != modalNone {
		return
	}
	switch {
	case id == hitForwardAdd:
		state.openForwardDialog()
	case id.Scope() == hitForwardRowList:
		if row, ok := id.In(hitForwardRowList); ok && row >= 0 && row < len(state.forwards) {
			state.selectForward(state.forwards[row].ID)
		}
	case id.Scope() == hitForwardRowEditList:
		if forwardID, ok := id.In(hitForwardRowEditList); ok {
			state.openEditForwardID(uint32(forwardID))
		}
	case id.Scope() == hitForwardRowToggleList:
		if forwardID, ok := id.In(hitForwardRowToggleList); ok {
			state.toggleForwardByID(uint32(forwardID))
		}
	case id.Scope() == hitForwardRowRemoveList:
		if forwardID, ok := id.In(hitForwardRowRemoveList); ok {
			state.removeForwardByID(uint32(forwardID))
		}
	}
}

// selectForward makes a forward the selected one. The list calls it from the
// paint that delivers the click on its row.
func (state *State) selectForward(id uint32) {
	if _, ok := state.forwardByID(id); ok {
		state.selectedForwardID = id
		state.status = state.messages.ForwardSelected + state.forwardLabel(id)
	}
}

// removeForwardByID removes a forward from the list. A forward that is not the
// selected one leaves the selection where it is.
func (state *State) removeForwardByID(id uint32) {
	index := slices.IndexFunc(state.forwards, func(forward forwardRecord) bool { return forward.ID == id })
	if index < 0 {
		return
	}
	removed := state.forwards[index]
	var changes []vault.Change
	if removed.AuthSecret != "" {
		changes = append(changes, vault.Change{Name: forwardProxySecretName(removed.AuthSecret), Delete: true})
	}
	tunnelID := removed.sessionID
	commit := func() error {
		// The list loses the record before it is written: a snapshot that still
		// holds it would have nothing to commit. The listener and its tunnel
		// keep running until the write is in.
		state.forwards = slices.Delete(state.forwards, index, index+1)
		if err := state.persistForwardChange(); err != nil {
			state.forwards = slices.Insert(state.forwards, index, removed)
			return err
		}
		removed.stop()
		state.releaseForwardTunnel(tunnelID)
		state.syncLinkWatch()
		if state.selectedForwardID == removed.ID {
			state.selectedForwardID = 0
			if len(state.forwards) > 0 {
				state.selectedForwardID = state.forwards[min(index, len(state.forwards)-1)].ID
			}
		}
		state.refreshForwardCount()
		state.status = state.messages.ForwardRemoved + removed.Label
		return nil
	}
	if err := state.applyForwardVaultChanges(changes, commit); err != nil {
		// The credential stays in the vault while the rule stays in the list.
		state.status = fmt.Sprintf(state.messages.StatusSaveFailedFmt, err)
		return
	}
	state.notifyForwardChange()
}

// toggleForwardByID starts the forward if it is stopped, and stops it if it
// runs, waits or starts.
func (state *State) toggleForwardByID(id uint32) {
	forward, ok := state.forwardByIDPointer(id)
	if !ok {
		return
	}
	if forward.runner != nil || forward.pending || forward.starting {
		tunnelID := forward.sessionID
		forward.stop()
		forward.lastError = ""
		forward.refresh(state.messages, state.forwardHostAvailable(*forward))
		state.releaseForwardTunnel(tunnelID)
		state.syncLinkWatch()
		state.status = state.messages.ForwardStoppedStatus + forward.Label
		return
	}
	forward.reviveSessionID = 0
	host, ok := state.forwardHost(*forward)
	if !ok {
		forward.lastError = state.messages.ForwardHostUnavailable
		forward.refresh(state.messages, false)
		state.status = state.messages.ForwardHostUnavailable
		return
	}
	// A running forward already holds the port: say so before dialing anything.
	if message := state.forwardPortConflict(*forward); message != "" {
		state.failForward(forward, message)
		return
	}
	if session := state.connectedSessionForHost(host); session != nil {
		state.startForward(forward, session)
		return
	}
	if tunnel := state.connectedForwardTunnel(host); tunnel != nil {
		state.startForward(forward, &tunnel.session)
		return
	}
	// No tab carries a connection to this host: dial one for the forwards alone,
	// so a tunnel never costs a terminal window.
	tunnel := state.forwardTunnelForHost(host)
	fresh := tunnel == nil
	if fresh {
		tunnel = state.newForwardTunnel(host)
	}
	forward.pending = true
	forward.lastError = ""
	forward.sessionID = tunnel.id
	forward.refresh(state.messages, true)
	state.status = fmt.Sprintf(state.messages.ForwardConnectingFmt, host.Label)
	if fresh {
		state.dialForwardTunnel(tunnel)
		state.syncLinkWatch()
	}
	state.save()
}

// forwardPortConflict reports the message of a running forward that already
// listens on this forward's port, or "" when the port is free. A port can be
// saved on several forwards; the listener decides which of them runs, so the
// second one to start is told which port it lost.
func (state *State) forwardPortConflict(forward forwardRecord) string {
	for index := range state.forwards {
		other := &state.forwards[index]
		if other.ID == forward.ID || other.runner == nil || !forwardListenersOverlap(*other, forward) {
			continue
		}
		if forward.Mode == portforward.ModeRemote {
			if other.Mode == portforward.ModeRemote &&
				other.HostAddress == forward.HostAddress && other.HostUser == forward.HostUser && other.HostPort == forward.HostPort {
				return state.messages.ErrForwardRemoteTaken
			}
			continue
		}
		if other.Mode != portforward.ModeRemote {
			return state.messages.ErrForwardLocalTaken
		}
	}
	return ""
}

// forwardListenersOverlap reports whether two listeners compete for one socket:
// they share a port, and either bind the same address or one binds every
// interface.
func forwardListenersOverlap(one, other forwardRecord) bool {
	if one.LocalPort != other.LocalPort {
		return false
	}
	oneHost, otherHost := one.listenHost(), other.listenHost()
	if oneHost == otherHost {
		return true
	}
	oneIP, otherIP := net.ParseIP(oneHost), net.ParseIP(otherHost)
	return oneIP == nil || otherIP == nil || oneIP.IsUnspecified() || otherIP.IsUnspecified()
}

// failForward leaves a forward that could not start stopped, with the reason on
// its row and the status line.
func (state *State) failForward(forward *forwardRecord, message string) {
	tunnelID := forward.sessionID
	forward.sessionID = 0
	forward.pending = false
	forward.starting = false
	forward.startID = 0
	forward.reviveSessionID = 0
	forward.lastError = message
	forward.refresh(state.messages, state.forwardHostAvailable(*forward))
	state.releaseForwardTunnel(tunnelID)
	state.status = fmt.Sprintf(state.messages.ForwardStartFailedFmt, message)
}

func (state *State) startForward(forward *forwardRecord, session *Session) {
	forward.pending = false
	forward.reviveSessionID = 0
	forward.lastError = ""
	forward.refusedNotified = false
	if message := state.forwardPortConflict(*forward); message != "" {
		state.failForward(forward, message)
		return
	}
	if forward.Mode == portforward.ModeRemote {
		state.startRemoteForward(forward, session)
		return
	}
	dial := session.conn.DialContext
	if forward.ViaShell {
		// The server refuses forwarded channels but gives a shell: each accepted
		// connection starts the relay program there, and that shell's input and
		// output are the stream.
		command := forward.relayCommand()
		dial = func(ctx context.Context, network, address string) (net.Conn, error) {
			return session.conn.DialShellContext(ctx, command, address)
		}
	}
	config := portforward.Config{
		ListenAddress:    forward.listenAddress(),
		Destination:      forward.destination(),
		Mode:             forward.Mode,
		AllowNonLoopback: forward.Mode == portforward.ModeLocal,
		Dial:             dial,
		Notify:           state.options.Invalidate,
	}
	if forward.Mode == portforward.ModeSOCKS5 || forward.Mode == portforward.ModeHTTPConnect {
		policy, policyErr := state.forwardProxyPolicy(*forward)
		if policyErr != nil {
			state.failForward(forward, policyErr.Error())
			return
		}
		config.Policy = policy
	}
	runner, err := portforward.Start(config)
	if err != nil {
		state.failForward(forward, err.Error())
		return
	}
	forward.runner = runner
	forward.sessionID = session.ID
	forward.refresh(state.messages, true)
	state.status = fmt.Sprintf(state.messages.ForwardStartedFmt, forward.displayListener(state.messages), forward.displayDestination(state.messages))
}

func (state *State) startRemoteForward(forward *forwardRecord, session *Session) {
	state.nextForwardStartID++
	startID := state.nextForwardStartID
	forward.startID = startID
	forward.starting = true
	forward.sessionID = session.ID
	forward.refresh(state.messages, true)
	state.status = fmt.Sprintf(state.messages.ForwardStartingFmt, forward.listenAddress())

	forwardID := forward.ID
	listenAddress := forward.listenAddress()
	destination := forward.destination()
	listen := session.conn.Listen
	go func() {
		runner, err := portforward.Start(portforward.Config{
			ListenAddress:    listenAddress,
			Destination:      destination,
			Mode:             portforward.ModeRemote,
			AllowNonLoopback: true,
			Listen:           listen,
			Dial:             (&net.Dialer{}).DialContext,
			Notify:           state.options.Invalidate,
		})
		state.forwardStarts <- forwardStartResult{forwardID: forwardID, startID: startID, runner: runner, err: err}
		if state.options.Invalidate != nil {
			state.options.Invalidate()
		}
	}()
}

// startPendingForwards starts the forwards waiting for this session, and those
// set to start with their host.
func (state *State) startPendingForwards(session *Session) {
	if !session.hasServer() {
		return // a mosh, Telnet, serial or local session has no SSH server to forward through
	}
	for index := range state.forwards {
		forward := &state.forwards[index]
		if forward.pending && forward.sessionID == session.ID {
			state.startForward(forward, session)
			continue
		}
		// An idle forward that asked to follow its host starts with the first
		// tab that connects to it; one already running or waiting is left alone.
		if forward.AutoStart && net.ParseIP(forward.listenHost()).IsLoopback() && forward.matchesHost(session.host) &&
			forward.runner == nil && !forward.pending && !forward.starting {
			state.startForward(forward, session)
		}
	}
}

// stopSessionForwards stops the forwards that run over a session. A connection
// that was lost (failed) while the automatic reconnect setting will dial the tab
// again leaves the forwards marked Resume waiting instead: they start again once
// the tab is connected, and stop if the retry is canceled or gives up.
func (state *State) stopSessionForwards(sessionID uint32, failed bool) {
	resume := false
	revive := false
	if failed {
		session, ok := state.sessionByIDPointer(sessionID)
		resume = ok && session.reconnectPending
		revive = ok && session.reconnectExhausted
	}
	for index := range state.forwards {
		forward := &state.forwards[index]
		if forward.sessionID != sessionID {
			continue
		}
		if resume && forward.canResume() {
			forward.hold()
		} else {
			forward.stop()
			if failed {
				forward.lastError = state.messages.ForwardConnectionClosed
			}
			if revive && forward.canResume() {
				forward.reviveSessionID = sessionID
			}
		}
		forward.refresh(state.messages, state.forwardHostAvailable(*forward))
	}
}

// clearRevivingForwardsForSession forgets forwards that were waiting for a
// tab's exhausted reconnect to revive, as when the user cancels or closes the
// tab.
func (state *State) clearRevivingForwardsForSession(sessionID uint32) {
	for index := range state.forwards {
		if state.forwards[index].reviveSessionID == sessionID {
			state.forwards[index].reviveSessionID = 0
		}
	}
}

// clearAllRevivingForwards forgets every forward waiting for a network
// recovery, as when automatic reconnect is turned off.
func (state *State) clearAllRevivingForwards() {
	for index := range state.forwards {
		state.forwards[index].reviveSessionID = 0
	}
}

// reviveSessionForwards re-attaches Resume forwards whose tab just revived
// after a network recovery so they start again once the tab connects.
func (state *State) reviveSessionForwards(sessionID uint32) {
	for index := range state.forwards {
		forward := &state.forwards[index]
		if !forward.canResume() || forward.reviveSessionID != sessionID ||
			forward.runner != nil || forward.pending || forward.starting {
			continue
		}
		forward.reviveSessionID = 0
		forward.sessionID = sessionID
		forward.pending = true
		forward.lastError = ""
		forward.refresh(state.messages, state.forwardHostAvailable(*forward))
	}
}

// redialSessionForwards readies a session's forwards for a new connection of
// the same tab. Those waiting for it keep waiting, so pressing Enter during an
// automatic retry does not lose them; those running over the connection that is
// being replaced stop.
func (state *State) redialSessionForwards(sessionID uint32) {
	for index := range state.forwards {
		forward := &state.forwards[index]
		if forward.sessionID != sessionID || forward.pending {
			continue
		}
		forward.stop()
		forward.refresh(state.messages, state.forwardHostAvailable(*forward))
	}
}

// releaseWaitingForwards stops the forwards that wait for a session which will
// not connect again by itself: the tab is gone, or it is closed and no
// automatic retry is planned any more.
func (state *State) releaseWaitingForwards() {
	for index := range state.forwards {
		forward := &state.forwards[index]
		if !forward.pending || forward.sessionID == 0 {
			continue
		}
		// A tunnel owns the wait for its own connection, retries included; only
		// a tunnel that is already gone leaves the forward to stop here.
		if tunnel := state.forwardTunnelByID(forward.sessionID); tunnel != nil {
			if !tunnel.closed {
				continue
			}
		}
		session, ok := state.sessionByIDPointer(forward.sessionID)
		if ok && (session.reconnectPending || session.phase != sshconn.PhaseClosed && session.phase != sshconn.PhaseFailed) {
			continue
		}
		// A tab whose retries just ran out (a stricter reconnect policy took
		// effect) is revived by the next network recovery, so its Resume
		// forwards stay attached to it, as stopSessionForwards does.
		sessionID := forward.sessionID
		revive := ok && session.reconnectExhausted && forward.canResume()
		forward.stop()
		forward.lastError = state.messages.ForwardConnectionClosed
		if revive {
			forward.reviveSessionID = sessionID
		}
		forward.refresh(state.messages, state.forwardHostAvailable(*forward))
	}
}

func (state *State) pumpForwards() {
	state.pumpForwardStarts()
	state.releaseWaitingForwards()
	for index := range state.forwards {
		forward := &state.forwards[index]
		if forward.runner == nil {
			continue
		}
		status := forward.runner.Status()
		if status.Version == forward.runnerVersion {
			continue
		}
		forward.refresh(state.messages, state.forwardHostAvailable(*forward))
		if status.LastError != nil && sshconn.IsChannelRefused(status.LastError) && !forward.refusedNotified {
			forward.refusedNotified = true
			state.showActionWarning(forward.Label, forwardFailureText(state.messages, *forward, status.LastError))
		}
	}
}

func (state *State) pumpForwardStarts() {
	for {
		select {
		case result := <-state.forwardStarts:
			forward, ok := state.forwardByIDPointer(result.forwardID)
			if !ok || !forward.starting || forward.startID != result.startID {
				if result.runner != nil {
					go result.runner.Close()
				}
				continue
			}
			forward.starting = false
			forward.startID = 0
			if result.err != nil {
				message := result.err.Error()
				if sshconn.IsRemoteForwardRefused(result.err) {
					message = state.messages.ForwardRemoteRefusedHint
					state.showActionWarning(forward.Label, message)
				}
				state.failForward(forward, message)
				continue
			}
			forward.runner = result.runner
			forward.refresh(state.messages, true)
			state.status = fmt.Sprintf(state.messages.ForwardStartedFmt, forward.displayListener(state.messages), forward.displayDestination(state.messages))
		default:
			return
		}
	}
}

// forwardBindAddressFrom is the device-local address this forward should use,
// or "" when this device has no custom address for it. A value that is not a
// literal IP is ignored, so a damaged local document leaves the listener on
// loopback instead of failing to start.
func forwardBindAddressFrom(forward forwardRecord, addresses map[string]string) string {
	if len(addresses) == 0 {
		return ""
	}
	address := strings.TrimSpace(addresses[forwardBindKey(forward)])
	if !validForwardBindAddress(address) || address == "" || address == defaultForwardBindAddress {
		return ""
	}
	return address
}

// restoreForwards replaces the list of forwards with the shared records alone,
// leaving every listener on loopback.
func (state *State) restoreForwards(saved []savedForward) {
	state.restoreForwardsWithBindAddresses(saved, nil)
}

// restoreForwardsWithBindAddresses replaces the list of forwards with a saved
// one, applying the addresses this device keeps. A forward that is in both
// keeps the number it was saved with and whatever it is running, so a list that
// changes under a forward that is still wanted does not stop it; one that is
// gone is stopped. A forward whose saved configuration differs from the one that
// was running under the same number is stopped and restored fresh: its tunnel
// listens on the old settings.
func (state *State) restoreForwardsWithBindAddresses(saved []savedForward, addresses map[string]string) {
	previous := state.forwards
	state.forwards = nil
	wanted := make([]uint32, len(saved))
	for index, entry := range saved {
		wanted[index] = entry.ID
	}
	numbers := recordNumbers(wanted)
	next := uint32(1)
	for index, entry := range saved {
		mode, modeOK := restoreForwardMode(entry.Mode)
		if !modeOK || entry.Label == "" || entry.HostAddress == "" || entry.HostPort == 0 || entry.LocalPort == 0 {
			continue
		}
		if (mode == portforward.ModeLocal || mode == portforward.ModeRemote) && (entry.DestinationHost == "" || entry.DestinationPort == 0) {
			continue
		}
		if numbers[index] == 0 {
			numbers[index] = freeRecordNumber(numbers, &next)
		}
		forward := forwardRecord{
			ID: numbers[index], Label: entry.Label, Mode: mode,
			HostLabel: entry.HostLabel, HostAddress: entry.HostAddress, HostUser: entry.HostUser, HostPort: entry.HostPort,
			LocalPort: entry.LocalPort, Resume: entry.Resume, AutoStart: entry.AutoStart, ViaShell: entry.ViaShell, Relay: entry.Relay,
			AuthUser: entry.AuthUser, AuthSecret: entry.AuthSecret, AllowTargets: slices.Clone(entry.AllowTargets),
		}
		if !modeUsesServerDestination(mode) {
			forward.ViaShell, forward.Relay = false, ""
		}
		if !modeUsesClientDestination(mode) {
			forward.AuthUser, forward.AuthSecret, forward.AllowTargets = "", "", nil
		}
		if mode == portforward.ModeLocal || mode == portforward.ModeRemote {
			forward.DestinationHost = entry.DestinationHost
			forward.DestinationPort = entry.DestinationPort
		}
		forward.BindAddress = forwardBindAddressFrom(forward, addresses)
		// A number tells which record this is; an older save without one falls
		// back to recognising the forward by what it listens on and where it goes.
		match := -1
		if entry.ID != 0 {
			match = slices.IndexFunc(previous, func(kept forwardRecord) bool { return kept.ID == forward.ID })
		}
		if match < 0 {
			match = slices.IndexFunc(previous, forward.sameAs)
		}
		if match >= 0 {
			kept := previous[match]
			previous = slices.Delete(previous, match, match+1)
			if kept.sameAs(forward) {
				kept.ID = forward.ID
				kept.Label, kept.HostLabel, kept.Resume, kept.AutoStart = forward.Label, forward.HostLabel, forward.Resume, forward.AutoStart
				forward = kept
			} else {
				kept.stop()
			}
		}
		forward.refresh(state.messages, state.forwardHostAvailable(forward))
		state.forwards = append(state.forwards, forward)
	}
	state.nextForwardID = max(state.nextForwardID, highestRecordNumber(state.forwards))
	for index := range previous {
		previous[index].stop()
	}
	if _, ok := state.forwardByID(state.selectedForwardID); !ok {
		state.selectedForwardID = 0
		if len(state.forwards) > 0 {
			state.selectedForwardID = state.forwards[0].ID
		}
	}
	state.refreshForwardCount()
}

// highestRecordNumber is one past the largest number these forwards use: the
// number the next one takes.
func highestRecordNumber(forwards []forwardRecord) uint32 {
	var highest uint32
	for _, forward := range forwards {
		highest = max(highest, forward.ID)
	}
	return highest + 1
}

// sameAs says whether two records are the same forward: what is listened on and
// where it goes, whatever it is called.
func (forward forwardRecord) sameAs(other forwardRecord) bool {
	return forward.Mode == other.Mode && forward.HostAddress == other.HostAddress && forward.HostUser == other.HostUser &&
		forward.HostPort == other.HostPort && forward.listenHost() == other.listenHost() && forward.LocalPort == other.LocalPort &&
		forward.DestinationHost == other.DestinationHost && forward.DestinationPort == other.DestinationPort &&
		forward.ViaShell == other.ViaShell && forward.relayCommand() == other.relayCommand() &&
		forward.AuthUser == other.AuthUser && forward.AuthSecret == other.AuthSecret &&
		slices.Equal(forward.AllowTargets, other.AllowTargets)
}

func restoreForwardMode(saved string) (portforward.Mode, bool) {
	switch saved {
	case "", "local":
		return portforward.ModeLocal, true
	case "remote":
		return portforward.ModeRemote, true
	case "socks5":
		return portforward.ModeSOCKS5, true
	case "http-connect":
		return portforward.ModeHTTPConnect, true
	default:
		return 0, false
	}
}

func (state *State) refreshForwards() {
	for index := range state.forwards {
		state.forwards[index].refresh(state.messages, state.forwardHostAvailable(state.forwards[index]))
	}
	state.refreshForwardCount()
}

func (state *State) refreshForwardCount() {
	state.forwardCountText = fmt.Sprintf(state.messages.ForwardCountFmt, len(state.forwards))
}

func (state *State) forwardHost(forward forwardRecord) (Host, bool) {
	for _, host := range state.hosts {
		if forward.matchesHost(host) {
			return host, true
		}
	}
	return Host{}, false
}

func (state *State) forwardHostAvailable(forward forwardRecord) bool {
	_, ok := state.forwardHost(forward)
	return ok
}

func (state *State) connectedSessionForHost(host Host) *Session {
	for index := range state.sessions {
		session := &state.sessions[index]
		if session.conn != nil && session.phase == sshconn.PhaseConnected && session.host.ID == host.ID {
			return session
		}
	}
	return nil
}

func (state *State) forwardByID(id uint32) (forwardRecord, bool) {
	for _, forward := range state.forwards {
		if forward.ID == id {
			return forward, true
		}
	}
	return forwardRecord{}, false
}

func (state *State) forwardByIDPointer(id uint32) (*forwardRecord, bool) {
	for index := range state.forwards {
		if state.forwards[index].ID == id {
			return &state.forwards[index], true
		}
	}
	return nil, false
}

func (state *State) forwardLabel(id uint32) string {
	forward, _ := state.forwardByID(id)
	return forward.Label
}

func forwardDialogField(id gfx.ID) forwardField {
	switch id {
	case hitForwardDialogBindAddress:
		return forwardFieldBindAddress
	case hitForwardDialogLocalPort:
		return forwardFieldLocalPort
	case hitForwardDialogDestination:
		return forwardFieldDestinationHost
	case hitForwardDialogDestinationPort:
		return forwardFieldDestinationPort
	case hitForwardDialogRelay:
		return forwardFieldRelay
	case hitForwardDialogAuthUser:
		return forwardFieldAuthUser
	case hitForwardDialogAuthPassword:
		return forwardFieldAuthPassword
	case hitForwardDialogAllowTargets:
		return forwardFieldAllowTargets
	default:
		return forwardFieldLabel
	}
}
