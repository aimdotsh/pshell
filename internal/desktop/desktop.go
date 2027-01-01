// Modified for pshell in 2026 under the Apache License, Version 2.0.

// Package desktop is what a remote-desktop protocol offers the workbench,
// whichever protocol it is: a picture that changes in rectangles, and a way to
// send the pointer, keys and clipboard back. A backend (package vnc today, RDP
// next) implements Session; the workbench shows any Session in the same tab, with
// no knowledge of the protocol under it. See docs/remote-desktop.md.
package desktop

import (
	"context"
	"errors"
	"net"
	"time"
)

// Rect is a region of the remote picture in pixels.
type Rect struct{ X, Y, Width, Height int }

// Empty reports whether the rectangle covers nothing.
func (r Rect) Empty() bool { return r.Width <= 0 || r.Height <= 0 }

// Union is the smallest rectangle holding both.
func (r Rect) Union(other Rect) Rect {
	switch {
	case r.Empty():
		return other
	case other.Empty():
		return r
	}
	left, top := min(r.X, other.X), min(r.Y, other.Y)
	right, bottom := max(r.X+r.Width, other.X+other.Width), max(r.Y+r.Height, other.Y+other.Height)
	return Rect{left, top, right - left, bottom - top}
}

// Expand 将矩形向四周扩展 margin 像素并裁剪到 [0, maxWidth) x [0, maxHeight) 范围内。
func (r Rect) Expand(margin, maxWidth, maxHeight int) Rect {
	if r.Empty() || margin <= 0 || maxWidth <= 0 || maxHeight <= 0 {
		return r
	}
	left := max(0, r.X-margin)
	top := max(0, r.Y-margin)
	right := min(maxWidth, r.X+r.Width+margin)
	bottom := min(maxHeight, r.Y+r.Height+margin)
	if right <= left || bottom <= top {
		return Rect{}
	}
	return Rect{X: left, Y: top, Width: right - left, Height: bottom - top}
}

// Buttons is the set of pointer buttons held.
type Buttons uint8

const (
	ButtonLeft Buttons = 1 << iota
	ButtonMiddle
	ButtonRight
)

// Wheel is a scroll of whole notches: positive Y is down (toward newer
// content), positive X is right.
type Wheel struct{ X, Y int }

// Modifiers is a set of held modifier keys.
type Modifiers uint8

const (
	ModShift Modifiers = 1 << iota
	ModControl
	ModAlt
	// ModMeta is the Command key on a Mac, the Windows key elsewhere: what the
	// remote system calls Super, Windows or Command.
	ModMeta
)

// Key names a key that is not a character. Characters are the Rune of a
// KeyEvent.
type Key uint16

const (
	KeyNone Key = iota
	KeyEnter
	KeyTab
	KeyBackspace
	KeyEscape
	KeyDelete
	KeyInsert
	KeyHome
	KeyEnd
	KeyPageUp
	KeyPageDown
	KeyLeft
	KeyRight
	KeyUp
	KeyDown
	KeyF1 // KeyF1..KeyF12 are consecutive
	KeyF2
	KeyF3
	KeyF4
	KeyF5
	KeyF6
	KeyF7
	KeyF8
	KeyF9
	KeyF10
	KeyF11
	KeyF12
	KeyShift
	KeyControl
	KeyAlt
	KeyMeta
	KeyCapsLock
	KeyMenu
)

// KeyEvent is one key going down or up. Exactly one of Key and Rune is set. A
// Rune is the character the key stands for without modifiers applied ("c" for
// Ctrl+C, "a" for what the user typed as "A" with Shift held: the modifiers are
// sent as their own KeyShift, KeyControl events around it), except that
// printable text from an input method arrives as the committed character itself
// (see Session.SendText).
//
// Typed is the character the press types with the modifiers held ("A" for Shift
// and a, "!" for Shift and 1 on a US layout), zero when it is the Rune or the
// system cannot say. A backend that names characters (VNC) sends it instead of
// the Rune; a backend that names keys (RDP) ignores it, the remote applies the
// modifiers itself.
//
// Repeat marks a press that repeats a key the remote already has down: the
// local system's auto-repeat. A backend whose server repeats a held key by
// itself ignores it; one whose server waits for the client (RDP) sends the key
// down again and says that it was already down.
type KeyEvent struct {
	Key    Key
	Rune   rune
	Typed  rune
	Scan   uint16 // 物理按键的 PC/AT Set 1 扫描码（扩展键含 0xE000），0 表示未知
	Down   bool
	Repeat bool
}

// Info describes a connection for display.
type Info struct {
	// Protocol is "VNC" or "RDP".
	Protocol string
	// Name is what the remote system calls itself, if it says.
	Name string
	// Encrypted reports whether the traffic is protected between here and the
	// server: false for a plain VNC connection, true through an SSH tunnel's or
	// RDP's own encryption.
	Encrypted bool
}

// Presenter receives the picture. ui.Surface implements it.
type Presenter interface {
	// Resize sets the picture's size; its content is undefined until updated.
	Resize(width, height int)
	// Update copies a width x height rectangle of BGRA pixels with its top-left
	// at (x, y), rows stride bytes apart. The fourth byte of a pixel is not
	// meaningful. pix is valid only during the call.
	Update(x, y, width, height int, pix []byte, stride int)
}

// Session is one live connection to a remote desktop. Methods may be called from
// any goroutine except Present, which belongs to the goroutine that paints and
// draws the picture.
type Session interface {
	// Info describes the connection.
	Info() Info
	// Size is the picture's current size, zero until the first Present has run.
	Size() (width, height int)
	// Present brings dst up to date: Resize if the size changed since the last
	// call, then Update for the rectangles that changed, and returns whether it
	// did anything. A backend keeps the full picture and a list of changed
	// rectangles, so the cost of a call follows what changed and not the picture's
	// size.
	Present(dst Presenter) bool
	// Done is closed when the connection has ended; Err then says why (nil for a
	// close requested by Close).
	Done() <-chan struct{}
	Err() error

	// SendPointer reports the pointer at (x, y) of the picture with the buttons
	// held.
	SendPointer(x, y int, buttons Buttons) error
	// SendWheel scrolls at (x, y).
	SendWheel(x, y int, wheel Wheel, buttons Buttons) error
	// SendKey presses or releases a key.
	SendKey(KeyEvent) error
	// SendText types text that is not a key: what an input method committed, a
	// paste. The backend sends it however the protocol types characters.
	SendText(text string) error
	// SetClipboard gives the remote system text for its clipboard.
	SetClipboard(text string) error
	// RemoteClipboard returns the text the remote system last put on its clipboard
	// since the previous call, if any.
	RemoteClipboard() (text string, ok bool)
	// Bells returns how many times the remote system rang its bell since the
	// previous call.
	Bells() int

	// SetActive tells the backend whether anyone can see the picture. While it is
	// false a backend asks for no more picture data.
	SetActive(active bool)
	// Close ends the connection. It is safe to call more than once.
	Close() error
}

// InputScheduler accepts input from the window without waiting for transport.
// Only neighbouring pointer moves may replace one another in the queue.
type InputScheduler interface {
	ScheduleInput(move bool, send func()) error
}

// UnicodeTextInput 是支持直接发送 Unicode 字符事件（如 RDP TS_UNICODE_KEYBOARD_EVENT）从而绕过远端输入法组词的桌面会话。
type UnicodeTextInput interface {
	SupportsUnicodeInput() bool
}

// FileClipboard is a Session that can give files from this computer to the
// remote system's clipboard, so that the remote user pastes them: RDP does, as
// a clipboard file transfer; VNC has no such transfer and does not implement it.
type FileClipboard interface {
	Session
	// SetClipboardFiles makes the files and folders at paths what the remote
	// clipboard holds. The list is made before it returns, which walks folders, so
	// a caller does not call it from a goroutine that paints. What the remote then
	// pastes is read from this computer when it does. The error is one of the
	// Err values below or a failure of the connection; the FileOffer comes back
	// with it so the path that caused it can be named.
	SetClipboardFiles(paths []string) (FileOffer, error)
}

// ImageClipboard is a Session that can give the picture on this computer's
// clipboard to the remote system's clipboard, so that its user pastes it: RDP
// does; VNC carries text only.
type ImageClipboard interface {
	Session
	// SetClipboardImage makes the PNG picture what the remote clipboard holds,
	// replacing the text it held before.
	SetClipboardImage(png []byte) error
}

// ImageClipboardSync 是支持在宣告图片格式后同步等待远端确认的远程桌面会话：
// 未就绪、被远端策略拒绝或超时未确认时返回错误，调用方在确认接受之前不应发送
// 粘贴按键。
type ImageClipboardSync interface {
	ImageClipboard
	SetClipboardImageSync(png []byte, timeout time.Duration) error
}

// FileClipboardSync 是支持在宣告文件格式后同步等待远端确认的远程桌面会话：
// 未就绪、被远端策略拒绝或超时未确认时返回错误，调用方在确认接受之前不应发送
// 粘贴按键。
type FileClipboardSync interface {
	FileClipboard
	SetClipboardFilesSync(paths []string, timeout time.Duration) (FileOffer, error)
}

// FileReceiver is a Session that can take files the remote system put on its
// clipboard. The files are saved beside this computer's own clipboard, so the
// user can paste them where they are working.
type FileReceiver interface {
	Session
	// RemoteFiles returns the files the remote clipboard delivered since the
	// previous call, if any. Paths names the top-level entries to put on the
	// local clipboard; Err says why none or only some arrived.
	RemoteFiles() (ReceivedFiles, bool)
	// ReceivingFiles reports the files the remote copied that are being saved
	// now, and false when none are; a change wakes the window like the rest.
	ReceivingFiles() (FileProgress, bool)
	// CancelReceivingFiles stops saving them. What arrived is deleted and
	// RemoteFiles delivers nothing for them.
	CancelReceivingFiles()
}

// FileListing is one entry of the file list a remote system's clipboard holds:
// Name is the path inside the copied selection (`\` separated), Size is the
// length the server named, and Dir says the entry is a folder.
type FileListing struct {
	Name string
	Size int64
	Dir  bool
}

// ClipboardFileList is a remote clipboard's file list, or why none arrived.
type ClipboardFileList struct {
	Files []FileListing
	// Version names this list: a read, release or download of it passes it back,
	// so one that has since been replaced is left alone.
	Version uint64
	// Generation is the remote clipboard generation the list was read for, so a
	// download of it can be bound to the transfer that was approved.
	Generation uint64
	Err        error
}

// FileLister is a Session that can take the file list the remote system put on
// its clipboard and leave the content on the server until a paste here reads
// it. The workbench promises the files to the local clipboard (Windows), so a
// copy inside the remote session transfers nothing until it is pasted; the
// promise reads the content a range at a time.
type FileLister interface {
	Session
	// RemoteFileList returns the list the remote clipboard delivered since the
	// previous call, if any.
	RemoteFileList() (ClipboardFileList, bool)
	// ReadRemoteFile returns up to length bytes at offset of the file at index
	// of the list called version. It blocks until the server answers.
	ReadRemoteFile(version uint64, index int, offset int64, length int) ([]byte, error)
	// ReleaseRemoteFileList drops the list called version and lets the server's
	// clipboard data go, once the local clipboard no longer holds the promise.
	// A newer list is left alone.
	ReleaseRemoteFileList(version uint64)
	// DownloadRemoteFileList reads the list called version, which belongs to the
	// remote clipboard generation called generation, into a staging
	// directory instead, for a caller that decided not to promise it; the files
	// then arrive through FileReceiver. It fails when the list is gone.
	DownloadRemoteFileList(version, generation uint64) error
}

// FileProgress is how far files being received have come.
type FileProgress struct {
	// Name is the entry being saved, a `/` separated path inside the selection.
	Name string
	// Done is the bytes saved so far out of Size, which is -1 when the remote
	// did not say how large its files are.
	Done, Size int64
}

// ReceivedFiles is a remote file list saved on this computer.
type ReceivedFiles struct {
	// Paths are the top-level files and folders, absolute and local.
	Paths []string
	// Files and Folders count what arrived; Bytes is their total size.
	Files, Folders int
	Bytes          uint64
	// Skipped counts entries that could not be saved.
	Skipped int
	// Err reports a failure, including one that left only some entries saved.
	Err error
}

// FileOffer says what SetClipboardFiles put on the remote clipboard.
type FileOffer struct {
	// Files and Folders count what is offered; Bytes is the total size of the files.
	Files, Folders int
	Bytes          uint64
	// Skipped counts what could not be offered (links, devices, files the server
	// cannot take, unreadable entries) and FirstSkipped names the first. With an
	// error, FirstSkipped names the path that caused it.
	Skipped      int
	FirstSkipped string
}

// Why SetClipboardFiles refuses.
var (
	// ErrFilesUnsupported: the server does not take files through the clipboard.
	ErrFilesUnsupported = errors.New("the remote system does not take files through the clipboard")
	// ErrClipboardOff: the host shares no clipboard.
	ErrClipboardOff = errors.New("clipboard sharing is off for this host")
	// ErrClipboardNotReady: the clipboard channel is still starting.
	ErrClipboardNotReady = errors.New("the clipboard channel is not ready")
	// ErrClipboardAnnouncementChanged is why a pull refused: the announcement it
	// was made for was replaced before the content could be read.
	ErrClipboardAnnouncementChanged = errors.New("the remote clipboard changed before it was read")
	// ErrNothingToOffer: none of the paths can be offered.
	ErrNothingToOffer = errors.New("there is nothing to offer")
	// ErrTooManyFiles: the selection is larger than one offer holds (MaxOfferFiles).
	ErrTooManyFiles = errors.New("the selection holds too many files")
	// ErrPathTooLong: a path inside the selection does not fit what the remote can name.
	ErrPathTooLong = errors.New("a path in the selection is too long")
)

// MaxOfferFiles is the most files and folders one offer holds, as RDP counts them.
const MaxOfferFiles = 20000

// Resizer is a Session whose server changes the desktop's size while the
// session runs, so that the picture can be kept the size of the pane and shown
// pixel for pixel, as a window of the remote machine would be.
type Resizer interface {
	Session
	// CanResize reports whether the server accepts Resize now. A server that
	// does not (or not yet) leaves the picture the size it was opened at.
	CanResize() bool
	// Resize asks for a width x height desktop, in device pixels, whose
	// interface is drawn at scale (see Options.Scale). The new size arrives
	// through Present, when the server has made it.
	Resize(width, height int, scale float32) error
}

// QualityAdjuster is a Session whose colour depth and encoding can change while
// it runs, without a new connection (VNC). RDP fixes both in its handshake and
// is not one: a change there needs the session opened again.
type QualityAdjuster interface {
	Session
	// SetQuality asks the server for colorDepth bits per pixel (see
	// Options.ColorDepth) and the encoding preferred (see Options.Encoding). The
	// whole picture is sent again in the new format.
	SetQuality(colorDepth int, encoding Encoding) error
}

// ClipboardAdjuster 表示支持在连接运行期间实时开启或关闭剪贴板共享而无需重连的远程桌面会话。
type ClipboardAdjuster interface {
	Session
	SetClipboardSharing(enabled bool)
}

// SyncedClipboard 表示支持在触发远程粘贴按键前同步等待剪贴板通道确认就绪的远程桌面会话。
type SyncedClipboard interface {
	Session
	// SyncClipboardText 推送本地剪贴板文本并等待远端确认格式列表；若通道未就绪或被远端策略拒绝则返回错误。
	SyncClipboardText(text string, timeout time.Duration) error
	// ClipboardReady 返回剪贴板通道是否已完成握手且未被远端策略拒绝。
	ClipboardReady() bool
}

// ClipboardPuller is a backend that announces the remote clipboard's formats and
// waits to be asked for their content, so a transfer can be confirmed before any
// payload is read. ClipboardAnnouncement consumes the latest announcement;
// PullRemoteClipboardText and PullRemoteClipboardFiles then start the read the
// workbench asked for. A backend that does not implement it delivers the content
// in its own callbacks, and the workbench can only confirm before writing it
// locally.
type ClipboardPuller interface {
	Session
	// ClipboardAnnouncement reports the formats announced since the last call and
	// the generation that announcement belongs to. ok is false when none is
	// waiting. The generation is what a pull and its result are bound to.
	ClipboardAnnouncement() (hasText, hasFiles bool, version uint64, ok bool)
	// PullRemoteClipboardText requests the text of the announcement called
	// version. It fails when that generation is no longer the current one at the
	// protocol layer, so an approval given for an older announcement cannot read
	// a newer one's content.
	PullRemoteClipboardText(version uint64) error
	// PullRemoteClipboardFiles requests the files of the announcement called
	// version; deferred asks for the file list alone (see FileLister) instead of
	// downloading them. It fails the same way for a replaced announcement.
	PullRemoteClipboardFiles(deferred bool, version uint64) error
	// RemoteClipboardWithGeneration consumes the text the remote delivered and
	// the generation its pull was made for, so a caller can check the result
	// belongs to the transfer it allowed.
	RemoteClipboardWithGeneration() (text string, version uint64, ok bool)
	// RemoteFilesWithGeneration consumes the files the remote delivered and the
	// generation their pull was made for.
	RemoteFilesWithGeneration() (files ReceivedFiles, version uint64, ok bool)
	// RemoteFileListWithGeneration consumes the deferred file list the remote
	// delivered and the generation its pull was made for.
	RemoteFileListWithGeneration() (list ClipboardFileList, version uint64, ok bool)
}

// LatencySource reports the remote server's last network RTT measurement.
// A zero timestamp means the server has not supplied a measurement.
type LatencySource interface {
	NetworkRTT() (time.Duration, time.Time)
}

// PointerKind is what a session's remote system last said about its pointer.
type PointerKind uint8

const (
	// PointerNone: the session has not named a pointer shape at all.
	PointerNone PointerKind = iota
	// PointerHidden: the remote system hides its pointer (full-screen video
	// and the like); the viewer hides its own and paints nothing.
	PointerHidden
	// PointerSystem: the remote asks for the local system's ordinary pointer.
	PointerSystem
	// PointerBitmap: the remote paints its pointer with PointerShape's bitmap.
	PointerBitmap
)

// PointerShape is a pointer as the remote system paints it: BGRA rows, top
// down, the color not multiplied by alpha, with the hotspot that names which
// pixel of it is the pointer's point.
//
// Invert, when not empty, holds one entry per pixel for those that show the
// inverse of the picture behind them instead of a color: the remote's
// monochrome inverting pointer, whose body is white over a dark picture and
// black over a light one. A static system cursor cannot express that, so the
// workbench makes a picture of the shape for the pointer's place, each
// inverting pixel the inverse of the picture under it, and hands that to the
// system as the pointer; the BGRA entry there is transparent and says nothing.
type PointerShape struct {
	Width, Height int
	HotX, HotY    int
	BGRA          []byte
	Invert        []bool
}

// PointerSource is a Session whose remote system names its pointer's shape.
// The workbench hands the bitmap to the system as the local pointer over the
// picture, which draws and moves it like any pointer. A shape with inverting
// pixels becomes a picture made for the pointer's place, so it follows what
// lies under the pointer.
type PointerSource interface {
	Session
	// PointerShape returns what the remote last said about its pointer, the
	// shape itself when the kind is PointerBitmap, and a version that changes
	// whenever the answer does. The BGRA bytes and the invert mask belong to
	// the caller: a session makes new ones for every shape and never writes to
	// them again.
	PointerShape() (PointerKind, PointerShape, int)
}

// Options are what a backend needs to connect that is not in its own address.
type Options struct {
	// Password is the secret the server asks for, empty if none was saved.
	Password string
	// AskPassword is called while connecting if the server wants a secret and
	// Password is empty. It may block until the user has answered; the same
	// connection then goes on. An error ends the attempt.
	AskPassword func() (string, error)
	// AskCredentials obtains a VNC RSA-AES account and its password, separately
	// from a legacy VNC password.
	AskCredentials func() (username, password string, err error)
	// Notify is called, from any goroutine, when the session has something new:
	// a changed picture, a clipboard, the end of the connection. It must not
	// block.
	Notify func()
	// Encrypted says the stream the Dialer returns is already protected, as a
	// channel through an SSH connection is: the backend reports it in Info.
	Encrypted bool
	// TargetSSHTunnel permits ARD only over SSH to the desktop host's loopback.
	// A jump host can protect just the first leg of an Encrypted connection.
	TargetSSHTunnel bool
	// Clipboard allows the clipboard to cross in both directions. Off, the
	// backend neither sends the local clipboard nor keeps the remote's.
	Clipboard   bool
	VNCViewOnly bool
	// Audio plays the remote system's sound on this computer's default output
	// device. Off, the backend asks the server for no audio at all. A machine
	// whose device cannot be opened, or whose server offers no PCM format,
	// simply plays nothing; the connection is unaffected.
	Audio bool
	// Console asks an RDP server for its console (administrative) session
	// instead of a new one, as mstsc /admin does. Windows decides whether the
	// request is granted: the account still needs the right to log on, and what
	// happens when someone is already at the console is its decision, not the
	// client's. VNC has no such session.
	Console bool
	// IdleKeepAlive is how often the backend sends a protocol-level keep-alive
	// on an idle connection. RDP writes a Refresh Rect PDU (one pixel) through
	// the session's own Dial stream, which keeps a VPN or SSH tunnel carrying
	// the session from expiring on a traffic-based idle timeout; it injects no
	// input. Zero is off. A VNC server has no such client-to-server PDU and
	// ignores it.
	IdleKeepAlive time.Duration
	// StandardSecurity makes an RDP connection use Standard RDP Security only,
	// with no TLS and no NLA, for a server that offers nothing else or whose
	// administrator chose that layer. Its traffic is encrypted from a server key
	// that is never authenticated, so anyone on the path can read and alter the
	// session; the backend reports the connection as not encrypted. VNC chooses
	// its security types with the server and ignores this.
	StandardSecurity bool
	// AllowTLSOnly lets a trusted RDP host connect over TLS without NLA.
	AllowTLSOnly bool
	// LegacyTLS lets an RDP connection offer the TLS suites that use RSA key
	// exchange (with AES-CBC, AES-GCM or 3DES) to a server that offers nothing newer.
	// They have no forward secrecy and CBC has known weaknesses, so this is an
	// explicit accommodation for an old server, not a default. Modern suites
	// stay in the offer; VNC ignores this.
	LegacyTLS bool
	H264      bool
	// ColorDepth is the bits per pixel to ask the server for, to spend less
	// bandwidth at the cost of colours: 32, 16 or 8 for VNC, 32, 24 or 16 for
	// RDP. Zero, and any depth the protocol has no format for, is 32. An RDP
	// depth below 32 also leaves out the graphics pipeline, which draws in 32
	// bits whatever the session's depth says, so that the server sends the
	// bitmaps at the depth asked for.
	ColorDepth int
	// Encoding is the pixel encoding a VNC server is asked to prefer; the empty
	// value lets the client list them in its own order. RDP ignores it.
	Encoding Encoding
	// Effects is which visual effects an RDP server may render into the session.
	// Nil is DefaultEffects. VNC ignores it: its server draws the desktop as it
	// is.
	Effects *Effects
	// DisplayLevels 控制客户端本地渲染时的显示色阶与对比度范围模式。
	DisplayLevels DisplayLevels
	// Username and Domain are the account a protocol with accounts signs in as.
	// VNC account authentication uses Username; Domain belongs to RDP.
	Username, Domain string
	// Width and Height are the size, in device pixels, of the desktop to ask for
	// when the protocol lets the client choose it (RDP); zero lets the backend
	// choose.
	Width, Height int
	// Scale is the device pixels the client shows per logical pixel (1 for a
	// 100% display, 1.25 for 125%). A backend that can tell the server draws
	// its interface at that scale (RDP), so that text and controls come out the
	// size the user's own display makes them; zero is 1.
	Scale float32
	// VerifyCertificate checks an RDP server's DER certificate before any
	// secret is sent. address is the user-entered name used for pinning.
	// A callback error ends the connection. Protected RDP sessions require it.
	VerifyCertificate func(address string, der []byte) error
	// VerifyServerKey checks a RealVNC server's canonical PKIX RSA public key
	// before the client sends credentials. Nil does not trust an RSA-AES server.
	VerifyServerKey func(address string, publicKeyDER []byte) error
}

// Encoding is a VNC pixel encoding the user may ask the server to prefer.
type Encoding string

const (
	// EncodingAuto lets the client list the encodings in the order of its
	// choice: the most compact first.
	EncodingAuto Encoding = ""
	// EncodingZRLE is compact and cheap to decode; the usual choice of a slow link.
	EncodingZRLE Encoding = "zrle"
	// EncodingHextile is lighter on the server's processor than ZRLE and
	// heavier on the network.
	EncodingHextile Encoding = "hextile"
	// EncodingRaw is uncompressed pixels: the least work for both ends and the
	// most bytes, for a fast local link.
	EncodingRaw Encoding = "raw"
	// EncodingBitmap 请求 RDP 服务端关闭 RDPGFX 图形管线，改走 32 位色普通位图更新模式。
	EncodingBitmap Encoding = "bitmap"
)

// Valid reports whether encoding is one of the constants above.
func (encoding Encoding) Valid() bool {
	switch encoding {
	case EncodingAuto, EncodingZRLE, EncodingHextile, EncodingRaw, EncodingBitmap:
		return true
	}
	return false
}

// Effects are the visual effects of a remote Windows session: each one that is
// on costs bandwidth on the screen updates it produces, and the experience
// settings of Windows' own remote desktop client switch the same ones.
type Effects struct {
	// Wallpaper shows the desktop background picture instead of a plain colour.
	Wallpaper bool `json:"wallpaper,omitempty"`
	// FontSmoothing smooths the edges of text (ClearType).
	FontSmoothing bool `json:"font_smoothing,omitempty"`
	// Composition renders windows with the desktop window manager (transparent
	// glass, live thumbnails).
	Composition bool `json:"composition,omitempty"`
	// WindowDrag shows a window's contents while it is dragged, instead of only
	// its outline.
	WindowDrag bool `json:"window_drag,omitempty"`
	// Animations animates menus and windows.
	Animations bool `json:"animations,omitempty"`
	// Themes draws windows and controls in the system's visual style.
	Themes bool `json:"themes,omitempty"`
	// CursorShadow draws a shadow under the pointer.
	CursorShadow bool `json:"cursor_shadow,omitempty"`
}

// DefaultEffects are the effects of a host that never chose: what a session
// has always had, with the effects that cost the most (the wallpaper, window
// contents while dragging, animations, composition) off.
func DefaultEffects() Effects {
	return Effects{FontSmoothing: true, Themes: true, CursorShadow: true}
}

// Dialer opens the byte stream to the server: a direct TCP connection, or a
// channel through an SSH connection, or one through a proxy.
type Dialer func(ctx context.Context, network, address string) (net.Conn, error)
