// Modified for pshell in 2026 under the Apache License, Version 2.0.

package workbench

import (
	"errors"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/components"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/text"
	"github.com/vivaui/viva/ui"

	"pshell/internal/otp"
	"pshell/internal/sshconn"
	"pshell/internal/vault"
)

// One-time code secrets are kept in the saved-passwords vault, one per account,
// as an otpauth:// address. The host dialog is where they are given and taken
// away; the connection (vault_ui.go) answers the server's question with them.

// otpName is where the one-time code secret of a host is kept: under the host,
// so that it follows the host wherever its address or login is edited.
func otpName(host Host) string { return hostSecretName(host.CatalogID, hostOTPPart) }

// otpProtocol reports whether a protocol's hosts can keep a one-time code
// secret. SSH asks for the code as its own question; an RDP server may want it
// at its own login screen, where the user can request manual entry.
func otpProtocol(protocol hostProtocol) bool {
	return protocol == protocolSSH || protocol == protocolRDP
}

// prepareOTPState tells the host dialog whether the host being edited has a
// secret saved. The secret itself is never read into the form.
func (state *State) prepareOTPState(host Host) {
	editor, vaultFile := &state.editor, state.secrets.vault
	editor.otpSaved, editor.otpRemove = false, false
	if vaultFile == nil || !otpProtocol(host.Protocol) {
		return
	}
	_, editor.otpSaved, _ = vaultFile.Get(otpName(host))
}

// otpPrecheck says why the secret cannot be kept, before anything is saved, so a
// host is not stored with its secret silently dropped.
func (state *State) otpPrecheck() string {
	editor := &state.editor
	if !otpProtocol(editor.protocol) || (editor.value(fieldOTP) == "" && !editor.otpRemove) {
		return ""
	}
	vaultFile := state.secrets.vault
	switch {
	case vaultFile == nil:
		return state.messages.Tools.ErrOTPNoVault
	case vaultFile.NeedsConversion():
		return state.messages.Tools.ErrOTPLocked
	case vaultFile.Prepare() != nil:
		return state.messages.Tools.ErrOTPNoVault
	}
	return ""
}

// hostDialogOTPChanges plans the one-time code secret typed in the form, so it
// can go into the same vault transaction as the password. The secret is never
// part of Host. A parse failure is reported here; the vault itself is checked
// by otpPrecheck before this is called.
func (state *State) hostDialogOTPChanges(host Host) (changes []vault.Change, failure string) {
	editor := &state.editor
	if !otpProtocol(host.Protocol) || (editor.value(fieldOTP) == "" && !editor.otpRemove) {
		return nil, ""
	}
	if state.secrets.vault == nil {
		return nil, state.messages.Tools.ErrOTPNoVault
	}
	name := otpName(host)
	switch typed := editor.value(fieldOTP); {
	case typed != "":
		secret, err := otp.Parse(typed)
		if err != nil {
			return nil, state.messages.Tools.ErrOTPInvalid
		}
		return []vault.Change{{Name: name, Value: secret.String()}}, ""
	case editor.otpRemove:
		return []vault.Change{{Name: name, Delete: true}}, ""
	}
	return nil, ""
}

// noteOTPCommit records that the secret was stored or removed, after the vault
// transaction has released its lock. It does not touch the vault.
func (state *State) noteOTPCommit(host Host) {
	if !otpProtocol(host.Protocol) {
		return
	}
	label := state.login(host) + "@" + host.Address
	switch {
	case state.editor.value(fieldOTP) != "":
		state.status = fmt.Sprintf(state.messages.Tools.OTPSavedFmt, label)
	case state.editor.otpRemove:
		state.status = fmt.Sprintf(state.messages.Tools.OTPRemovedFmt, label)
	}
}

// scanOTPImage asks for an image of a QR code and puts the secret in it into the
// form's field, where it is shown, checked and saved like a pasted address. The
// image is read once; neither it nor the text in it is kept or logged.
func (state *State) scanOTPImage() {
	m := state.messages.Tools
	paths, err := state.options.OpenFiles(app.OpenFileOptions{
		Title:   m.OTPScanTitle,
		Filters: []app.FileFilter{{Name: m.OTPScanFilter, Pattern: "*.png;*.jpg;*.jpeg;*.gif"}},
	})
	if errors.Is(err, app.ErrCanceled) || err == nil && len(paths) == 0 {
		return
	}
	if err != nil {
		state.dialogError = fmt.Sprintf(m.ErrOTPScanReadFmt, err)
		return
	}
	secrets, err := otp.FromImageFile(paths[0])
	state.takeScannedSecrets(secrets, err)
}

// pasteOTPImage reads the QR code from an image on the clipboard, as scanOTPImage
// does from a file. The clipboard is read when the button is pressed and not
// before: asking another program whether it holds an image can take a while, and a
// picture copied after the dialog opened must still be found.
func (state *State) pasteOTPImage() {
	m := state.messages.Tools
	data, err := state.options.ClipboardImagePNG()
	switch {
	case errors.Is(err, app.ErrNoImage):
		state.dialogError = m.ErrOTPPasteNoImage
		return
	case errors.Is(err, app.ErrTooLarge):
		state.dialogError = m.ErrOTPScanTooLarge
		return
	case err != nil:
		state.dialogError = fmt.Sprintf(m.ErrOTPScanReadFmt, err)
		return
	}
	secrets, err := otp.FromImage(data)
	state.takeScannedSecrets(secrets, err)
}

// takeScannedSecrets puts what a QR code carried into the form's field, or says
// why it could not.
func (state *State) takeScannedSecrets(secrets []otp.Secret, err error) {
	m := state.messages.Tools
	if err != nil {
		state.dialogError = state.otpScanErrorText(err)
		return
	}
	secret, ok := state.pickScannedSecret(secrets)
	if !ok {
		state.dialogError = fmt.Sprintf(m.ErrOTPScanManyFmt, len(secrets))
		return
	}
	state.editor.otp = text.Editor{}
	state.editor.otp.Insert(secret.String())
	state.editor.otpRemove = false
	state.dialogError = ""
	state.status = fmt.Sprintf(m.OTPScannedFmt, scannedLabel(secret))
}

// pickScannedSecret chooses the secret for this host. An export QR code holds
// every account of the authenticator, so with several the one named like the
// host's user is taken, and when none is, the choice is left to the person.
func (state *State) pickScannedSecret(secrets []otp.Secret) (otp.Secret, bool) {
	if len(secrets) == 1 {
		return secrets[0], true
	}
	user := strings.ToLower(state.editor.value(fieldUser))
	address := strings.ToLower(state.editor.value(fieldAddress))
	var found []otp.Secret
	for _, secret := range secrets {
		account := strings.ToLower(secret.Account)
		local, _, _ := strings.Cut(account, "@")
		if user != "" && (account == user || local == user) || address != "" && strings.Contains(account, address) {
			found = append(found, secret)
		}
	}
	if len(found) == 1 {
		return found[0], true
	}
	return otp.Secret{}, false
}

func scannedLabel(secret otp.Secret) string {
	switch {
	case secret.Issuer != "" && secret.Account != "":
		return secret.Issuer + " · " + secret.Account
	case secret.Issuer != "":
		return secret.Issuer
	}
	return secret.Account
}

func (state *State) otpScanErrorText(err error) string {
	m := state.messages.Tools
	switch {
	case errors.Is(err, otp.ErrImageTooLarge):
		return m.ErrOTPScanTooLarge
	case errors.Is(err, otp.ErrImageDimension):
		return m.ErrOTPScanDimension
	case errors.Is(err, otp.ErrNotImage):
		return m.ErrOTPScanNotImage
	case errors.Is(err, otp.ErrNoQRCode):
		return m.ErrOTPScanNoCode
	case errors.Is(err, otp.ErrNotOTPQRCode):
		return m.ErrOTPScanNotOTP
	case errors.Is(err, otp.ErrMigration):
		return m.ErrOTPScanMigration
	case errors.Is(err, os.ErrNotExist), errors.Is(err, os.ErrPermission):
		return fmt.Sprintf(m.ErrOTPScanReadFmt, err)
	case errors.Is(err, otp.ErrSecret), errors.Is(err, otp.ErrScheme), errors.Is(err, otp.ErrParameter), errors.Is(err, otp.ErrNoSecretKey), errors.Is(err, otp.ErrEmpty):
		return m.ErrOTPInvalid
	}
	return fmt.Sprintf(m.ErrOTPScanReadFmt, err)
}

// hostDialogOTPHost is the saved host the open host dialog edits. A host being
// added or copied has no secret of its own to show.
func (state *State) hostDialogOTPHost() (Host, bool) {
	if state.hostDialogMode != hostDialogEdit || state.hostDialogID == 0 {
		return Host{}, false
	}
	return state.hostByID(state.hostDialogID)
}

func (state *State) savedOTPSecret(host Host) (otp.Secret, string) {
	m := state.messages.Tools
	vaultFile := state.secrets.vault
	if vaultFile == nil {
		return otp.Secret{}, m.ErrOTPNoVault
	}
	value, found, err := vaultFile.Get(otpName(host))
	switch {
	case errors.Is(err, vault.ErrNeedsConversion):
		return otp.Secret{}, m.ErrOTPLocked
	case err != nil || !found:
		return otp.Secret{}, m.ErrOTPNoVault
	}
	secret, err := otp.Parse(value)
	if err != nil {
		return otp.Secret{}, m.ErrOTPInvalid
	}
	return secret, ""
}

// currentOTPCode reads a host's saved secret and gives the code for now with the
// seconds it stays valid, and whether it follows the clock at all. It is a pure
// read: it never advances an HOTP counter and never writes the vault. Viewing a
// code must not use it up.
func (state *State) currentOTPCode(host Host, now time.Time) (code string, remaining int, ticking bool, failure string) {
	secret, failure := state.savedOTPSecret(host)
	if failure != "" {
		return "", 0, false, failure
	}
	// An HOTP code has no period: it stands until it is used, and the clock has
	// nothing to count down.
	if secret.Kind != otp.TOTP {
		return secret.Code(now), 0, false, ""
	}
	left := secret.Remaining(now)
	if left > 0 {
		remaining = int((left + time.Second - 1) / time.Second)
	}
	return secret.Code(now), remaining, true, ""
}

// hostHasOTPSeed reports whether a saved host of a protocol that keeps one-time
// code secrets has one. It is read once when a host menu opens, never per frame.
func (state *State) hostHasOTPSeed(host Host) bool {
	if !otpProtocol(host.Protocol) {
		return false
	}
	vaultFile := state.secrets.vault
	if vaultFile == nil {
		return false
	}
	_, found, err := vaultFile.Get(otpName(host))
	return err == nil && found
}

// copyOTPCode puts a host's current code on the clipboard, through the same
// policy the terminal's own copy obeys, and says why when the vault cannot give
// one. Only the digits leave: the secret itself is never copied or drawn.
func (state *State) copyOTPCode(host Host) {
	code, _, _, failure := state.currentOTPCode(host, state.options.WallNow())
	if failure != "" {
		state.status = failure
		return
	}
	if code == "" || state.options.SetClipboardText == nil {
		return
	}
	if err := state.options.SetClipboardText(code); err != nil {
		state.status = err.Error()
		return
	}
	state.status = state.messages.Tools.OTPCodeCopied
}

// toggleHostDialogOTPCode opens or closes the view of the current code in the
// host dialog. The code is made only on this press; nothing is shown before it.
func (state *State) toggleHostDialogOTPCode() {
	editor := &state.editor
	if editor.otpShown {
		state.hideHostDialogOTPCode()
		return
	}
	host, ok := state.hostDialogOTPHost()
	if !ok || !editor.otpSaved {
		return
	}
	now := state.options.WallNow()
	code, remaining, ticking, failure := state.currentOTPCode(host, now)
	if failure != "" {
		state.dialogError = failure
		return
	}
	editor.otpShown, editor.otpCode, editor.otpRemaining = true, code, remaining
	editor.otpTicking, editor.otpSecond = ticking, now.Unix()
	state.dialogError = ""
	// Only a code that follows the clock has a count-down to keep moving.
	if ticking {
		state.startOTPRefresh()
	}
}

// hideHostDialogOTPCode closes the view and stops the repaint loop that keeps
// its count-down moving.
func (state *State) hideHostDialogOTPCode() {
	editor := &state.editor
	editor.otpShown, editor.otpCode, editor.otpRemaining = false, "", 0
	editor.otpTicking, editor.otpSecond = false, 0
	state.stopOTPRefresh()
}

// refreshShownOTPCode makes the shown code afresh for the present moment, so a
// period that ended while it was shown gives the next code. It stays a pure
// read, and does nothing for an HOTP code, whose value the clock cannot change.
func (state *State) refreshShownOTPCode() {
	editor := &state.editor
	if !editor.otpShown || !editor.otpTicking {
		return
	}
	now := state.options.WallNow()
	if now.Unix() == editor.otpSecond {
		// The code and its whole seconds cannot change inside one second: keep
		// the last read rather than decrypting the vault on every repaint.
		return
	}
	host, ok := state.hostDialogOTPHost()
	if !ok {
		state.hideHostDialogOTPCode()
		return
	}
	code, remaining, ticking, failure := state.currentOTPCode(host, now)
	if failure != "" {
		editor.otpShown, editor.otpCode, editor.otpRemaining = false, "", 0
		editor.otpTicking, editor.otpSecond = false, 0
		state.stopOTPRefresh()
		state.dialogError = failure
		return
	}
	editor.otpCode, editor.otpRemaining, editor.otpTicking = code, remaining, ticking
	editor.otpSecond = now.Unix()
}

// otpRefreshInterval is how often a shown code is repainted: often enough that
// the count-down ticks a second at a time, without any timer per frame.
const otpRefreshInterval = time.Second

// The one-time code button in the hosts list and on a card: its size, the gap
// around it, and the room it and its gaps take beside the status column.
const (
	hostOTPButtonSize = float32(26)
	hostOTPButtonGap  = float32(8)
	// hostOTPButtonRoom is the room the button takes. Only a row whose host
	// has a secret gives it up; a row without one keeps every pixel.
	hostOTPButtonRoom = hostOTPButtonSize + 2*hostOTPButtonGap
)

// The rows of the popup over the hosts list: the code, and the seconds it
// stays valid.
const (
	hostOTPCodeRow    = float32(34)
	hostOTPSecondsRow = float32(22)
	// hostOTPPopupWidth is the width of the popup: room for the code and the
	// word that copies it.
	hostOTPPopupWidth = float32(170)
)

// hostOTPPopup is the one-time code shown over the hosts list and the cards.
// The host dialog has one of its own (the editor's otpShown and the rest);
// this one belongs to the hosts page and keeps its own code, so the dialog's
// is left alone.
type hostOTPPopup struct {
	// open says the popup is showing, and host whose code it shows.
	open bool
	host uint32
	// code is the digits on show, and remaining the seconds they stay valid.
	// ticking says the code follows the clock, so there is a count-down to
	// keep moving; second is the Unix second the code was made for, so a
	// paint within the same second reuses it.
	code      string
	remaining int
	ticking   bool
	second    int64
	// anchor is the rectangle of the button the popup hangs off.
	anchor gfx.Rect
	// refresh ends the repaint loop that keeps the count-down moving; nil
	// when nothing is shown.
	refresh chan struct{}
}

// Cache only the catalog identities of OTP entries. Directory edits and row
// reordering need no vault scan, and row IDs can safely be reused.
type otpSeedIndex struct {
	source         *vault.Vault
	revision       uint64
	ready, pending bool
	hosts          map[string]bool
}

func readOTPIndex(source *vault.Vault) otpSeedIndex {
	names, revision, err := source.NamesAtRevision()
	index := otpSeedIndex{source: source, revision: revision, ready: true}
	if err != nil {
		return index // retry after a vault change
	}
	index.hosts = make(map[string]bool)
	for _, name := range names {
		id, host := strings.CutPrefix(name, "host:")
		id, seed := strings.CutSuffix(id, ":"+hostOTPPart)
		if host && seed && id != "" {
			index.hosts[id] = true
		}
	}
	return index
}

// Paint never waits for a busy vault or decrypts the inventory. Each active index
// has at most one scan in flight. A late result cannot cross profiles.
func (state *State) refreshOTPSeeds() {
	source := state.secrets.vault
	index := &state.otpSeeds
	if source != index.source {
		*index = otpSeedIndex{source: source}
		state.hideHostOTP()
	}
	if source == nil || index.pending {
		return
	}
	revision, empty, ok := source.TryInventory()
	if ok && index.ready && index.revision == revision {
		return
	}
	if ok && empty {
		*index = otpSeedIndex{source: source, revision: revision, ready: true}
		return
	}
	index.pending = true
	invalidate := state.options.Invalidate
	go func() {
		next := readOTPIndex(source)
		state.aiPostWithInvalidator(func(s *State) {
			if s.otpSeeds.source != source {
				return
			}
			s.otpSeeds.pending = false
			if revision, _, ok := source.TryInventory(); s.secrets.vault == source && ok && revision == next.revision {
				s.otpSeeds = next
			}
		}, invalidate)
	}()
}

func (state *State) hostHasOTPSeedCached(host Host) bool {
	return otpProtocol(host.Protocol) && state.otpSeeds.hosts[host.CatalogID]
}

// hostOTPRoom is the room a host's one-time code button takes in its row. A
// host without a secret takes none, so its row keeps every pixel it had.
func (state *State) hostOTPRoom(host Host) float32 {
	if !state.hostHasOTPSeedCached(host) {
		return 0
	}
	return hostOTPButtonRoom
}

// rememberOTPButton keeps where a host's one-time code button was painted, so
// the popup can hang off the button that was pressed.
func (state *State) rememberOTPButton(hostID uint32, bounds gfx.Rect) {
	if state.otpButtons == nil {
		state.otpButtons = make(map[uint32]gfx.Rect)
	}
	state.otpButtons[hostID] = bounds
}

// toggleHostOTPCode opens the popup over a host's row or card, or closes it
// when it is already open for that host. The code is made only on this press;
// nothing is shown before it.
func (state *State) toggleHostOTPCode(hostID uint32) {
	popup := &state.hostOTP
	if popup.open && popup.host == hostID {
		state.hideHostOTP()
		return
	}
	host, ok := state.hostByID(hostID)
	if !ok {
		return
	}
	now := state.options.WallNow()
	code, remaining, ticking, failure := state.currentOTPCode(host, now)
	if failure != "" {
		state.status = failure
		return
	}
	popup.open, popup.host = true, hostID
	popup.code, popup.remaining = code, remaining
	popup.ticking, popup.second = ticking, now.Unix()
	popup.anchor = state.otpButtons[hostID]
	// Only a code that follows the clock has a count-down to keep moving.
	if ticking {
		state.startHostOTPRefresh()
	} else {
		state.stopHostOTPRefresh()
	}
}

// hideHostOTP closes the popup over the hosts list and stops the repaint loop
// that keeps its count-down moving.
func (state *State) hideHostOTP() {
	popup := &state.hostOTP
	popup.open = false
	popup.host = 0
	popup.code = ""
	popup.remaining = 0
	popup.ticking = false
	popup.second = 0
	state.stopHostOTPRefresh()
}

// hostOTPPopupHost is the host the popup over the hosts list shows, when that
// host is still listed with a one-time code secret saved. The popup belongs to
// the host and to the row or card that offers it: when either is gone, so is
// the popup.
func (state *State) hostOTPPopupHost() (Host, bool) {
	host, ok := state.hostByID(state.hostOTP.host)
	if !ok || !state.hostHasOTPSeedCached(host) {
		return Host{}, false
	}
	if state.hostListRowIndex(host.ID) < 0 {
		return Host{}, false
	}
	return host, true
}

// refreshHostOTPCode makes the code shown over the hosts list afresh for the
// present moment, so a period that ended while it was shown gives the next
// code. It stays a pure read, and keeps the popup honest about the host it
// shows: a host deleted, filtered away or without its secret any more takes
// the popup with it, and a code that stops or starts following the clock stops
// or starts its repaint loop.
func (state *State) refreshHostOTPCode() {
	popup := &state.hostOTP
	if !popup.open {
		// The popup was dismissed: its repaint loop has nothing left to do.
		state.stopHostOTPRefresh()
		return
	}
	if state.activeSection != sectionHosts || state.modal != modalNone {
		state.hideHostOTP()
		return
	}
	host, ok := state.hostOTPPopupHost()
	if !ok {
		// The host, its secret or its row is gone: a code with nothing to
		// show it against is put away.
		state.hideHostOTP()
		return
	}
	// The popup hangs off the button, which the list may have scrolled or the
	// view may have repainted elsewhere: follow where it was last painted.
	if bounds, painted := state.otpButtons[host.ID]; painted && bounds.Width > 0 {
		popup.anchor = bounds
	}
	now := state.options.WallNow()
	if now.Unix() == popup.second {
		// The code and its whole seconds cannot change inside one second: keep
		// the last read rather than decrypting the vault on every repaint.
		return
	}
	code, remaining, ticking, failure := state.currentOTPCode(host, now)
	if failure != "" {
		state.hideHostOTP()
		state.status = failure
		return
	}
	wasTicking := popup.ticking
	popup.code, popup.remaining, popup.ticking = code, remaining, ticking
	popup.second = now.Unix()
	switch {
	case ticking && !wasTicking:
		// A code that began to follow the clock has a count-down to keep
		// moving.
		state.startHostOTPRefresh()
	case !ticking && wasTicking:
		// An HOTP code has none: the loop stops rather than waking the window
		// every second for a count-down that cannot move.
		state.stopHostOTPRefresh()
	}
}

// clickHostOTP opens or closes the popup over a host's row or card.
func (state *State) clickHostOTP(id gfx.ID) bool {
	if id.Scope() != hitHostOTP {
		return false
	}
	if state.activeSection != sectionHosts || state.modal != modalNone {
		return false
	}
	state.toggleHostOTPCode(uint32(item(id)))
	return true
}

// chooseHostOTP runs a choice of the popup over the hosts list.
func (state *State) chooseHostOTP(id gfx.ID) {
	if id != hitHostOTPCopy {
		return
	}
	host, ok := state.hostByID(state.hostOTP.host)
	if !ok {
		return
	}
	state.copyOTPCode(host)
}

// declareHostOTPPopup declares the popup over the hosts list: the code, the
// seconds it stays valid and a row that copies it. It hangs off the button
// that opened it, and holds the digits only: the secret behind them is never
// read into it.
func (state *State) declareHostOTPPopup(c ui.C) {
	popup := &state.hostOTP
	if !popup.open {
		return
	}
	if state.activeSection != sectionHosts || state.modal != modalNone {
		state.hideHostOTP()
		return
	}
	if _, ok := state.hostOTPPopupHost(); !ok {
		state.hideHostOTP()
		return
	}
	m := state.messages.Tools
	var rows menuRows
	rows.addContent(hostOTPCodeRow, func(canvas *gfx.Canvas, bounds gfx.Rect, theme gfx.Theme) {
		state.paintHostOTPCode(canvas, bounds)
	})
	if popup.ticking {
		rows.addContent(hostOTPSecondsRow, func(canvas *gfx.Canvas, bounds gfx.Rect, theme gfx.Theme) {
			state.paintHostOTPSeconds(canvas, bounds)
		})
	}
	rows.add(components.ContextMenuItem{ID: hitHostOTPCopy, Label: m.OTPCopyCode, Icon: lucideIcons[iconCopy]})
	ui.PopupLayer(c, dialogLayer)
	ui.MenuAt(c, &popup.open, popup.anchor, func(menu *ui.MenuItems) {
		menu.WidthRange(hostOTPPopupWidth, hostOTPPopupWidth)
		rows.declare(c, menu, state.chooseHostOTP)
	})
}

// paintHostOTPCode draws the code itself in the popup over the hosts list: the
// digits alone, centered.
func (state *State) paintHostOTPCode(canvas *gfx.Canvas, bounds gfx.Rect) {
	popup := &state.hostOTP
	if popup.code == "" {
		return
	}
	style := gfx.TextStyle{Size: metrics.FontSizeM + 4, Weight: gfx.WeightSemibold, Color: state.pal.text}
	width := canvas.TextWidthWeight(popup.code, style.Size, style.Weight)
	x := bounds.X + max((bounds.Width-width)/2, 0)
	canvas.Label(popup.code, gfx.Rect{X: x, Y: bounds.Y + (bounds.Height-24)/2, Width: width + 1, Height: 24}, style)
}

// paintHostOTPSeconds draws the seconds the code stays valid, under it.
func (state *State) paintHostOTPSeconds(canvas *gfx.Canvas, bounds gfx.Rect) {
	popup := &state.hostOTP
	label := fmt.Sprintf(state.messages.Tools.OTPRemainingFmt, popup.remaining)
	style := gfx.TextStyle{Size: metrics.FontSizeS, Weight: gfx.WeightMedium, Color: state.pal.muted}
	width := canvas.TextWidthWeight(label, style.Size, style.Weight)
	x := bounds.X + max((bounds.Width-width)/2, 0)
	canvas.Label(label, gfx.Rect{X: x, Y: bounds.Y + (bounds.Height-18)/2, Width: width + 1, Height: 18}, style)
}

// startOTPRefresh runs one repaint loop for the shown code. The loop reads no
// UI-thread state: it only asks for a paint, which recomputes the code on the
// window's thread. It ends when the view is hidden, its dialog closes, or the
// window is closing.
func (state *State) startOTPRefresh() {
	state.startCodeRefresh(&state.editor.otpRefresh)
}

// startHostOTPRefresh runs the repaint loop that keeps the code shown over the
// hosts list moving.
func (state *State) startHostOTPRefresh() {
	state.startCodeRefresh(&state.hostOTP.refresh)
}

// startCodeRefresh runs one repaint loop for a shown code and keeps the
// channel that ends it in target.
func (state *State) startCodeRefresh(target *chan struct{}) {
	state.stopCodeRefresh(target)
	done := make(chan struct{})
	state.otpRefreshMu.Lock()
	if state.callbacksClosed.Load() {
		// The window is already closing: no loop may start for it.
		state.otpRefreshMu.Unlock()
		return
	}
	*target = done
	state.otpRefreshMu.Unlock()
	go func() {
		ticker := time.NewTicker(otpRefreshInterval)
		defer ticker.Stop()
		for {
			select {
			case <-done:
				return
			case <-ticker.C:
				// callbacksClosed is atomic, so a closing window can end the
				// loop without the goroutine reading the UI thread's state.
				if state.callbacksClosed.Load() {
					return
				}
				if state.options.Invalidate != nil {
					state.options.Invalidate()
				}
			}
		}
	}()
}

// stopOTPRefresh ends the repaint loop, if one is running. It is idempotent and
// safe to call from more than one path: only the call that takes the channel
// closes it, so a second close cannot panic.
func (state *State) stopOTPRefresh() {
	state.stopCodeRefresh(&state.editor.otpRefresh)
}

// stopHostOTPRefresh ends the repaint loop of the code shown over the hosts
// list, if one is running.
func (state *State) stopHostOTPRefresh() {
	state.stopCodeRefresh(&state.hostOTP.refresh)
}

// stopCodeRefresh ends the repaint loop held by target, if one is running.
func (state *State) stopCodeRefresh(target *chan struct{}) {
	state.otpRefreshMu.Lock()
	done := *target
	*target = nil
	state.otpRefreshMu.Unlock()
	if done != nil {
		close(done)
	}
}

// A jump answers for its own account, never with the destination's seed.
func (state *State) appendOTPEnabled(host Host, endpoint sshconn.Endpoint, role sshconn.EndpointRole) bool {
	if role == sshconn.EndpointProxyJump {
		host, _ = state.hostByConnection(endpoint.Host, endpoint.User, endpoint.Port)
	}
	return host.OTPAppendToPassword && otpProtocol(host.Protocol)
}

// Called only at submission. Keep the original password in the editor and vault.
func (state *State) loginPassword(session *Session, password string) string {
	if !state.appendOTPEnabled(session.host, session.endpoint, session.role) {
		return password
	}
	raw, result := state.vaultSecret(state.otpSecretName(session))
	if result != vaultFound {
		return password
	}
	secret, err := otp.Parse(raw)
	if err != nil || secret.Kind != otp.TOTP {
		return password
	}
	return password + secret.Code(state.options.WallNow())
}
