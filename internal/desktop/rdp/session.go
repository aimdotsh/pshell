// Modified for pshell in 2026 under the Apache License, Version 2.0.

// Package rdp implements desktop.Session over the RDP client of package
// rdpcore (a trimmed copy of an MIT-licensed library, see
// docs/remote-desktop.md).
package rdp

import (
	"context"
	"errors"
	"fmt"
	"io"
	"math"
	"net"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf16"
	"unicode/utf8"

	"github.com/vivaui/viva/audio"

	"pshell/internal/desktop"
	rdpcore "pshell/internal/rdpcore"
)

// ErrAuthFailed is returned by Open when the server refused the account or the
// password: the caller asks the user and opens again.
var ErrAuthFailed = errors.New("rdp: the server refused the account or password")

// ErrAuthRequired is returned by Open when there is no password and no way to
// ask for one.
var ErrAuthRequired = errors.New("rdp: a password is required")

// ErrTLSFailed is returned by Open when the TLS handshake failed. It is the
// library's error, kept here so a caller can tell a handshake a legacy server
// may accept from other failures without importing the client package.
var ErrTLSFailed = rdpcore.ErrTLSFailed

// Defaults of the picture a session asks for when the caller gives no size:
// the client chooses the size when it connects. The workbench gives the size of
// its pane and follows it through Resize; this is only for a caller that does
// not.
const (
	DefaultWidth  = 1600
	DefaultHeight = 900
	// minSize is the smallest side the server's display channel accepts.
	minSize = 200
	// maxSize bounds what a caller may ask for, and what a server may hand
	// back: the largest desktop the frame buffer is built for.
	maxSize = rdpcore.MaxDesktopSize
	// handshakeTimeout bounds everything up to the first picture: dialing, the
	// security negotiation, authentication and the capability exchange.
	handshakeTimeout = 45 * time.Second
	// maxTyped bounds a SendText, which types a character at a time.
	maxTyped = 16 << 10
)

// Session is a desktop.Session on an RDP connection.
type Session struct {
	client *rdpcore.Client
	// closeTransport closes the connection the library last dialed: when the
	// library ends a connection on its own account it leaves the socket open.
	closeTransport func()
	opts           desktop.Options
	info           desktop.Info

	done  chan struct{}
	input inputQueue

	mu          sync.Mutex
	err         error
	closed      bool
	remote      string
	hasText     bool
	remoteFiles desktop.ReceivedFiles
	hasFiles    bool
	// announcement is the remote clipboard's latest format list, waiting for the
	// workbench to confirm the transfer before any content is read. version is
	// the protocol layer's clipboard generation, the same one a pull and its
	// result are bound to.
	announcement    clipboardAnnouncement
	hasAnnouncement bool
	// remoteTextVersion, remoteFilesVersion and remoteListVersion are the
	// generations the payloads waiting to be consumed were read for, as the
	// protocol layer reported them with their callbacks.
	remoteTextVersion  uint64
	remoteFilesVersion uint64
	remoteListVersion  uint64
	// remoteFileList is the server's file list when the caller reads it on
	// demand instead of downloading it, and hasFileList says one arrived.
	remoteFileList desktop.ClipboardFileList
	hasFileList    bool
	// receiving is the download of the server's files under way, when
	// isReceiving; receivingStep is how far it had come when the window was
	// last woken for it.
	receiving     desktop.FileProgress
	isReceiving   bool
	receivingStep int64
	// pointerKind is what the server last said about its pointer,
	// pointerShape its pixels when the kind is PointerBitmap, and
	// pointerVersion how many statements it has made. Guarded by mu.
	pointerKind    desktop.PointerKind
	pointerShape   desktop.PointerShape
	pointerVersion int
	// buttons are the pointer buttons the server believes are down, so a change
	// is sent as the press or release it is; shift says whether Shift is held, so
	// a character that needs it on a US keyboard can add it by itself.
	buttons desktop.Buttons
	shift   bool
	// buffer is the painting goroutine's scratch for the rows of a rectangle
	// read out of the library's framebuffer.
	buffer []byte
	// picture is the size the server last made the desktop and the rectangles
	// changed since the last Present. Guarded by pictureMu.
	pictureMu     sync.Mutex
	width, height int
	sized         bool
	levels        desktop.DisplayLevels
	dirty         []desktop.Rect
	// presentRects is the painting goroutine's copy of dirty for the Present in
	// progress; it may keep its capacity between calls.
	presentRects  []desktop.Rect
	surfaceFilter surfaceFilter
	pictureChange chan struct{}
}

var _ desktop.Session = (*Session)(nil)
var _ desktop.LevelsAdjuster = (*Session)(nil)
var _ desktop.ClipboardAdjuster = (*Session)(nil)
var _ desktop.SyncedClipboard = (*Session)(nil)
var _ desktop.ClipboardPuller = (*Session)(nil)
var _ desktop.ScreenCapturer = (*Session)(nil)
var _ desktop.FileReceiver = (*Session)(nil)
var _ desktop.FileLister = (*Session)(nil)

// clipboardAnnouncement is one remote clipboard format list waiting for the
// workbench to confirm what to read.
type clipboardAnnouncement struct {
	hasText, hasFiles bool
	version           uint64
}

// CaptureScreen 从 RDP 客户端帧缓冲读取当前完整画面副本，并在启用显示色阶模式时同步应用映射。
func (session *Session) CaptureScreen() (width, height int, bgra []byte, err error) {
	return session.CaptureScreenInto(nil)
}

func (session *Session) CaptureScreenInto(scratch []byte) (width, height int, bgra []byte, err error) {
	select {
	case <-session.done:
		return 0, 0, nil, desktop.ErrNoScreen
	default:
	}
	session.syncSize()
	session.pictureMu.Lock()
	width, height, levels := session.width, session.height, session.levels
	session.pictureMu.Unlock()
	if width <= 0 || height <= 0 {
		return 0, 0, nil, desktop.ErrNoScreen
	}
	pictureBytes := width * height * 4
	need := pictureBytes + width*min(height, rectBandRows)*4
	if cap(scratch) < need {
		scratch = make([]byte, need)
	}
	scratch = scratch[:need]
	bgra, band := scratch[:pictureBytes], scratch[pictureBytes:]
	copied := 0
	session.client.ReadRectBGRA(band, 0, 0, width, height, min(height, rectBandRows), func(x, y, w, h int, pix []byte, stride int) {
		rowBytes := w * 4
		for row := 0; row < h; row++ {
			dstRow := y + row
			if dstRow < 0 || dstRow >= height {
				continue
			}
			copy(bgra[(dstRow*width+x)*4:][:rowBytes], pix[row*stride:][:rowBytes])
			copied += rowBytes
		}
	})
	if copied != pictureBytes {
		return 0, 0, nil, desktop.ErrNoScreen
	}
	if levels != desktop.DisplayLevelsFull {
		levels.ApplyBGRA(bgra, width, height, width*4)
	}
	return width, height, bgra, nil
}

func (session *Session) NextPictureChange() <-chan struct{} {
	session.pictureMu.Lock()
	defer session.pictureMu.Unlock()
	if session.pictureChange == nil {
		session.pictureChange = make(chan struct{})
	}
	return session.pictureChange
}

func (session *Session) signalPictureChange() {
	if session.pictureChange != nil {
		close(session.pictureChange)
		session.pictureChange = nil
	}
}

// SetDisplayLevels 动态切换 RDP 画面的显示色阶范围并立即触发全屏重绘，无需断开重连。
func (session *Session) SetDisplayLevels(levels desktop.DisplayLevels) {
	session.pictureMu.Lock()
	if session.levels == levels {
		session.pictureMu.Unlock()
		return
	}
	session.levels = levels
	session.surfaceFilter.reset()
	if !levels.UsesSurfaceClean() {
		session.surfaceFilter.buffer = nil
	}
	if session.width > 0 && session.height > 0 {
		session.dirty = append(session.dirty[:0], desktop.Rect{X: 0, Y: 0, Width: session.width, Height: session.height})
	}
	session.pictureMu.Unlock()
	session.wake()
}

func (session *Session) NetworkRTT() (time.Duration, time.Time) {
	return session.client.NetworkRTT()
}

// applyQuality sets the picture quality a host asked for: the session's color
// depth and the visual effects the server may render.
func applyQuality(config *rdpcore.Options, opts desktop.Options) {
	config.GFX = true
	switch opts.ColorDepth {
	case 16, 24:
		config.Depth = uint16(opts.ColorDepth)
		// The graphics pipeline draws in 32 bits per pixel whatever the session
		// says, so a lower depth is only honoured by the plain bitmap updates the
		// server falls back to without it, as Windows' own client does.
		config.GFX = false
	}
	effects := desktop.DefaultEffects()
	if opts.Effects != nil {
		effects = *opts.Effects
	}
	config.Wallpaper = effects.Wallpaper
	config.FontSmoothing = effects.FontSmoothing
	config.DesktopComposition = effects.Composition
	config.FullWindowDrag = effects.WindowDrag
	config.MenuAnimations = effects.Animations
	config.Theming = effects.Themes
	config.CursorShadow = effects.CursorShadow
}

// Open connects to address through dial and starts reading the server. It
// returns ErrAuthFailed when the server refused the account, and
// ErrAuthRequired when there is no password to try.
func Open(ctx context.Context, dial desktop.Dialer, address string, opts desktop.Options) (*Session, error) {
	host, portText, err := net.SplitHostPort(address)
	if err != nil {
		return nil, fmt.Errorf("rdp: address %q: %w", address, err)
	}
	port, err := strconv.Atoi(portText)
	if err != nil {
		return nil, fmt.Errorf("rdp: address %q: bad port", address)
	}
	if opts.Password == "" && opts.AskPassword == nil {
		return nil, ErrAuthRequired
	}
	if !opts.StandardSecurity && opts.VerifyCertificate == nil {
		return nil, errors.New("rdp: the desktop connection requires a certificate verifier")
	}
	width, height := opts.Width, opts.Height
	if width <= 0 || height <= 0 {
		width, height = DefaultWidth, DefaultHeight
	}
	width, height = clampSize(width, height)

	session := &Session{opts: opts, done: make(chan struct{}), width: width, height: height, sized: true, levels: opts.DisplayLevels}
	session.dirty = append(session.dirty, desktop.Rect{X: 0, Y: 0, Width: width, Height: height})

	transport := newSessionTransport(dial, address)
	config := rdpcore.DefaultOptions()
	config.Host, config.Port = host, port
	config.Username, config.Domain, config.Password = opts.Username, opts.Domain, opts.Password
	config.Width, config.Height = uint16(width), uint16(height)
	config.DesktopScaleFactor = scalePercent(opts.Scale)
	// 始终注册底层 cliprdr 虚拟通道并用 SetClipboardEnabled 按需开关，支持会话连接后实时开启剪贴板共享无需重连
	config.Clipboard = true
	config.ConsoleSession = opts.Console
	config.IdleKeepAlive = opts.IdleKeepAlive
	if opts.StandardSecurity {
		config.Security = rdpcore.SecurityStandard
	}
	config.LegacyTLS = opts.LegacyTLS
	config.AllowTLSOnly = opts.AllowTLSOnly
	applyQuality(config, opts)
	config.NoAVC = !opts.H264 || !h264Supported()
	if !config.NoAVC {
		config.H264DecoderFactory = newH264Decoder
	}
	if opts.Audio {
		// The server picks one of the PCM formats the player accepts; opening
		// happens then, not at connect, so a session that never plays sound
		// never touches the output device.
		config.Sound = func(sampleRate uint32, channels uint16) (io.WriteCloser, error) {
			return audio.Open(audio.Format{SampleRate: int(sampleRate), Channels: int(channels)})
		}
	}
	config.Dial = transport.dialConn
	// The user is asked while the handshake waits, so its timeout is suspended
	// for the question. The certificate comes first and the password after it,
	// as with an SSH host key: nothing secret is sent to a server that was not
	// accepted, and the library reads the password only when it authenticates.
	asking := func(ask func() error) error {
		resume := transport.suspend()
		err := ask()
		resume()
		return err
	}
	if verify := opts.VerifyCertificate; verify != nil {
		config.VerifyCertificate = func(target string, der []byte) error {
			if err := asking(func() error { return verify(target, der) }); err != nil {
				return err
			}
			if config.Password != "" {
				return nil
			}
			return asking(func() error {
				password, err := opts.AskPassword()
				config.Password = password
				return err
			})
		}
	}
	// Standard RDP security sends the account in the first client information
	// PDU, with no certificate to check first and therefore no handshake step
	// to ask at. Ask before connecting; the switch has already said that this
	// layer does not authenticate the server.
	if opts.StandardSecurity && config.Password == "" {
		if err := asking(func() error {
			password, err := opts.AskPassword()
			config.Password = password
			return err
		}); err != nil {
			return nil, err
		}
	}

	client, err := rdpcore.NewClient(config)
	if err != nil {
		return nil, err
	}
	session.client = client
	session.closeTransport = transport.close
	client.OnBitmap(session.onBitmap)
	client.OnStridedBitmap(session.onStrided)
	client.OnResize(func(width, height int) {
		session.syncSize()
		_ = client.RefreshRect(0, 0, width, height)
	})
	client.OnPointer(session.onPointer)
	client.OnNetworkRTTChanged(session.wake)
	client.OnDisconnect(func(err error) { session.finish(err) })
	client.SetClipboardEnabled(opts.Clipboard)
	// A format list is only an announcement: its content is read when the
	// workbench has confirmed the transfer and asks for it (ClipboardPuller), so
	// a refusal never reads text or starts a file download.
	client.OnClipboardUpdate(func(hasText, _, hasFiles bool, generation uint64) {
		if !session.clipboardEnabled() {
			return
		}
		session.mu.Lock()
		session.announcement = clipboardAnnouncement{hasText: hasText, hasFiles: hasFiles, version: generation}
		session.hasAnnouncement = true
		session.mu.Unlock()
		session.wake()
	})
	client.OnClipboardText(func(text string, generation uint64) {
		if !session.clipboardEnabled() {
			return
		}
		session.mu.Lock()
		session.remote, session.hasText = text, true
		session.remoteTextVersion = generation
		session.mu.Unlock()
		session.wake()
	})
	client.OnClipboardFiles(func(files rdpcore.ClipboardFiles, err error, generation uint64) {
		if !session.clipboardEnabled() {
			return
		}
		session.mu.Lock()
		session.remoteFiles = desktop.ReceivedFiles{
			Paths: files.Paths, Files: files.Files, Folders: files.Folders,
			Bytes: files.Bytes, Skipped: files.Skipped, Err: err,
		}
		session.hasFiles = true
		session.remoteFilesVersion = generation
		session.mu.Unlock()
		session.wake()
	})
	client.OnClipboardFilesProgress(session.onFilesProgress)
	client.OnClipboardFileList(session.onFileList)

	// A reconnection, and a server redirection (GNOME Remote Desktop's remote
	// login hands the session to the user session's daemon), connects again
	// without Open: the window ends there too, the library's heartbeat
	// watches the open connection.
	client.OnReconnected(transport.connected)

	// Cancelling the context must end a handshake that is waiting on the network.
	stop := context.AfterFunc(ctx, func() { client.Close() })
	err = client.Connect()
	cancelled := !stop()
	if err == nil {
		transport.connected()
	}
	if err == nil && cancelled {
		err = ctx.Err()
	}
	if err != nil {
		client.Close()
		if ctx.Err() != nil {
			err = ctx.Err()
		}
		return nil, translate(err)
	}
	// Standard RDP Security is requested explicitly, so a connected session
	// that asked for it has only RC4 under an unauthenticated server key.
	session.info = desktop.Info{Protocol: "RDP", Name: host, Encrypted: !opts.StandardSecurity}
	return session, nil
}

// sessionTransport opens the connections of a session and bounds each of
// its handshakes. The first shares one window with the password prompt. A
// connection the library makes later on its own (a reconnection, a server
// redirection) gets a window of its own, by which time the first one would
// be running out. Once a session is up its deadline is lifted: from then on
// the library's heartbeat watches the link.
type sessionTransport struct {
	dial    desktop.Dialer
	address string

	mu       sync.Mutex
	current  net.Conn
	deadline time.Time // when the handshake in flight must be done; zero once the window ended
	opened   bool      // the first handshake is over
}

func newSessionTransport(dial desktop.Dialer, address string) *sessionTransport {
	return &sessionTransport{dial: dial, address: address, deadline: time.Now().Add(handshakeTimeout)}
}

func (t *sessionTransport) dialConn(ctx context.Context, network, address string) (net.Conn, error) {
	// A session's selected transport is scoped to its original endpoint.
	if address != t.address {
		return nil, fmt.Errorf("rdp: the selected transport cannot connect to the redirect target %q", address)
	}
	conn, err := t.dial(ctx, network, address)
	if err != nil {
		return nil, err
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	deadline := t.deadline
	if t.opened {
		deadline = time.Now().Add(handshakeTimeout)
	}
	conn.SetDeadline(deadline)
	t.current, t.deadline = conn, deadline
	return conn, nil
}

// suspend lifts the window while the user answers a question; the returned
// function restarts the window from then.
func (t *sessionTransport) suspend() (resume func()) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.current != nil {
		t.current.SetDeadline(time.Time{})
	}
	return func() {
		t.mu.Lock()
		defer t.mu.Unlock()
		t.deadline = time.Now().Add(handshakeTimeout)
		if t.current != nil {
			t.current.SetDeadline(t.deadline)
		}
	}
}

// connected ends the window of the handshake in flight.
func (t *sessionTransport) connected() {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.opened = true
	if t.current != nil {
		t.current.SetDeadline(time.Time{})
	}
}

// close shuts the connection the library dialed last: when the library ends
// a connection on its own account it leaves the socket open.
func (t *sessionTransport) close() {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.current != nil {
		t.current.Close()
	}
}

// clampSize holds a requested desktop to what the server's display channel
// accepts: an even width, and sides between minSize and maxSize.
func clampSize(width, height int) (int, int) {
	return min(max(width, minSize), maxSize) &^ 1, min(max(height, minSize), maxSize)
}

// ValidSize reports whether a width x height desktop is one a caller may ask
// for: each side within what the display channel accepts. Session rounds an
// odd width down.
func ValidSize(width, height int) bool {
	return width >= minSize && width <= maxSize && height >= minSize && height <= maxSize
}

// scaleLevels are the interface scales Windows offers, in percent.
var scaleLevels = [...]uint32{100, 125, 150, 175, 200, 225, 250, 300, 350, 400, 450, 500}

// scalePercent is the Windows scale level nearest to scale (a device pixel per
// logical pixel), 100 for zero or a scale below it.
func scalePercent(scale float32) uint32 {
	wanted := float64(scale) * 100
	nearest := scaleLevels[0]
	for _, level := range scaleLevels[1:] {
		if math.Abs(float64(level)-wanted) < math.Abs(float64(nearest)-wanted) {
			nearest = level
		}
	}
	return nearest
}

var _ desktop.Resizer = (*Session)(nil)

// CanResize reports whether the server has opened its display control channel.
func (session *Session) CanResize() bool { return session.client.CanResize() }

// Resize asks the server for a width x height desktop drawn at scale, keeping
// the session. The frame follows when the server has made the new desktop.
func (session *Session) Resize(width, height int, scale float32) error {
	width, height = clampSize(width, height)
	return session.client.ResizeDisplay(width, height, scalePercent(scale))
}

// translate turns the library's authentication failure into this package's.
func translate(err error) error {
	if errors.Is(err, rdpcore.ErrAuthFailed) {
		return fmt.Errorf("%w: %v", ErrAuthFailed, err)
	}
	return err
}

func (session *Session) wake() {
	if session.opts.Notify != nil {
		session.opts.Notify()
	}
}

// finish records why the connection ended, once, and closes Done.
func (session *Session) finish(err error) {
	session.mu.Lock()
	select {
	case <-session.done:
		session.mu.Unlock()
		return
	default:
	}
	if session.closed {
		err = nil
	}
	session.err = err
	session.pointerKind = desktop.PointerSystem
	session.pointerShape = desktop.PointerShape{}
	session.pointerVersion++
	close(session.done)
	session.mu.Unlock()
	session.closeTransport()
	session.wake()
}

// maxDirty is how many changed rectangles are kept before they collapse into
// their bounding box, as desktop.Frame does.
const maxDirty = 16

// rectBandRows is how many rows Present reads out of the framebuffer at a time.
// It is the size of the scratch buffer, not of the picture.
const rectBandRows = 64

// syncSize follows the library's screen size: a resize marks the whole picture
// changed, because the remote repaints it.
func (session *Session) syncSize() {
	w, h := session.client.FramebufferDims()
	if w <= 0 || h <= 0 {
		return
	}
	session.pictureMu.Lock()
	if session.width == w && session.height == h {
		session.pictureMu.Unlock()
		return
	}
	session.width, session.height = w, h
	session.signalPictureChange()
	session.surfaceFilter.reset()
	session.sized = true
	session.dirty = append(session.dirty[:0], desktop.Rect{X: 0, Y: 0, Width: w, Height: h})
	session.pictureMu.Unlock()
	session.wake()
}

// markDirty records a changed rectangle. Beyond maxDirty of them they collapse
// into their bounding box, so a flood of small updates costs one larger read.
func (session *Session) markDirty(x, y, width, height int) {
	if width <= 0 || height <= 0 {
		return
	}
	session.pictureMu.Lock()
	session.signalPictureChange()
	damage := desktop.Rect{X: x, Y: y, Width: width, Height: height}
	if session.levels.UsesSurfaceClean() && session.width > 0 && session.height > 0 {
		session.surfaceFilter.damage(damage, session.width, session.height)
	} else if len(session.dirty) >= maxDirty {
		union := damage
		for _, other := range session.dirty {
			union = union.Union(other)
		}
		session.dirty = append(session.dirty[:0], union)
	} else {
		session.dirty = append(session.dirty, damage)
	}
	wake := !session.surfaceFilter.working || !session.levels.UsesSurfaceClean()
	session.pictureMu.Unlock()
	if wake {
		session.wake()
	}
}

// onBitmap is called on the receive goroutine after the library drew into its
// framebuffer: only the changed rectangle is recorded, and Present reads it.
func (session *Session) onBitmap(update *rdpcore.BitmapUpdate) {
	session.syncSize()
	session.markDirty(update.X, update.Y, update.Width, update.Height)
}

// onStrided is a picture update of the graphics pipeline. The library has
// already drawn it into its framebuffer (WriteRectStridedTopDown), so the data
// handed here is not converted again.
func (session *Session) onStrided(x, y, width, height int, data []byte, stride int) {
	session.syncSize()
	session.markDirty(x, y, width, height)
}

func (session *Session) Info() desktop.Info { return session.info }
func (session *Session) Size() (width, height int) {
	session.pictureMu.Lock()
	defer session.pictureMu.Unlock()
	return session.width, session.height
}

// Present brings dst up to date from the library's framebuffer. The spatial
// filter prepares its picture outside the display and receive loops.
func (session *Session) Present(dst desktop.Presenter) bool {
	session.pictureMu.Lock()
	if session.levels.UsesSurfaceClean() {
		return session.presentFiltered(dst, session.client.ReadRectBGRA)
	}
	if session.width <= 0 || session.height <= 0 || (!session.sized && len(session.dirty) == 0) {
		session.pictureMu.Unlock()
		return false
	}
	width, height, sized, levels := session.width, session.height, session.sized, session.levels
	session.presentRects = append(session.presentRects[:0], session.dirty...)
	session.dirty = session.dirty[:0]
	session.sized = false
	session.pictureMu.Unlock()

	if sized {
		dst.Resize(width, height)
	}
	emit := dst.Update
	if levels != desktop.DisplayLevelsFull {
		emit = func(x, y, w, h int, pix []byte, stride int) {
			levels.ApplyBGRA(pix, w, h, stride)
			dst.Update(x, y, w, h, pix, stride)
		}
	}
	for _, rect := range session.presentRects {
		need := rect.Width * rectBandRows * 4
		if cap(session.buffer) < need {
			session.buffer = make([]byte, need)
		}
		session.client.ReadRectBGRA(session.buffer[:need], rect.X, rect.Y, rect.Width, rect.Height, rectBandRows, emit)
	}
	return true
}
func (session *Session) Done() <-chan struct{} { return session.done }

func (session *Session) Err() error {
	session.mu.Lock()
	defer session.mu.Unlock()
	return session.err
}

func (session *Session) Close() error {
	session.mu.Lock()
	session.closed = true
	session.pointerKind = desktop.PointerSystem
	session.pointerShape = desktop.PointerShape{}
	session.pointerVersion++
	session.mu.Unlock()
	session.releaseScratchBuffers()
	err := session.client.Close()
	// The library reports an ending it did not cause through OnDisconnect;
	// closing is the caller's own ending and has no report.
	session.finish(nil)
	return err
}

// SetActive suppresses the server's picture while nobody sees it, and asks for a
// full repaint when someone does.
func (session *Session) SetActive(active bool) {
	if !active {
		session.releaseScratchBuffers()
	}
	_ = session.client.SetOutputSuppressed(!active)
}

// releaseScratchBuffers 释放帧传输和界面净色滤波的中间像素切片，待会话恢复可见时按需重新分配。
func (session *Session) releaseScratchBuffers() {
	session.pictureMu.Lock()
	session.buffer = nil
	session.surfaceFilter.releaseBuffers()
	session.pictureMu.Unlock()
}

func (session *Session) RemoteClipboard() (string, bool) {
	session.mu.Lock()
	defer session.mu.Unlock()
	text, ok := session.remote, session.hasText
	session.remote, session.hasText = "", false
	return text, ok
}

// ClipboardAnnouncement returns the format list announced since the previous
// call. Reading it does not read the clipboard: the caller confirms first, then
// asks for the text or the files.
func (session *Session) ClipboardAnnouncement() (hasText, hasFiles bool, version uint64, ok bool) {
	session.mu.Lock()
	defer session.mu.Unlock()
	if !session.hasAnnouncement {
		return false, false, 0, false
	}
	announcement := session.announcement
	session.hasAnnouncement = false
	return announcement.hasText, announcement.hasFiles, announcement.version, true
}

func (session *Session) RemoteClipboardWithGeneration() (string, uint64, bool) {
	session.mu.Lock()
	defer session.mu.Unlock()
	text, ok := session.remote, session.hasText
	version := session.remoteTextVersion
	session.remote, session.hasText = "", false
	session.remoteTextVersion = 0
	return text, version, ok
}

func (session *Session) RemoteFilesWithGeneration() (desktop.ReceivedFiles, uint64, bool) {
	session.mu.Lock()
	defer session.mu.Unlock()
	files, ok := session.remoteFiles, session.hasFiles
	version := session.remoteFilesVersion
	session.remoteFiles, session.hasFiles = desktop.ReceivedFiles{}, false
	session.remoteFilesVersion = 0
	return files, version, ok
}

func (session *Session) RemoteFileListWithGeneration() (desktop.ClipboardFileList, uint64, bool) {
	session.mu.Lock()
	defer session.mu.Unlock()
	list, ok := session.remoteFileList, session.hasFileList
	version := session.remoteListVersion
	session.remoteFileList, session.hasFileList = desktop.ClipboardFileList{}, false
	session.remoteListVersion = 0
	return list, version, ok
}

// PullRemoteClipboardText requests the text of the announcement called version.
// It is called only after the user allowed the transfer. The protocol layer
// validates the generation against the clipboard it still holds, so a replaced
// announcement refuses to be read.
func (session *Session) PullRemoteClipboardText(version uint64) error {
	if !session.clipboardEnabled() {
		return desktop.ErrClipboardOff
	}
	return session.client.RequestClipboardFor(version)
}

// PullRemoteClipboardFiles requests the files of the announcement called
// version; deferred asks only for the file list, to be read on demand or
// downloaded. The protocol layer validates the generation the same way.
func (session *Session) PullRemoteClipboardFiles(deferred bool, version uint64) error {
	if !session.clipboardEnabled() {
		return desktop.ErrClipboardOff
	}
	return session.client.RequestClipboardFilesFor(deferred, version)
}

// DownloadRemoteClipboardFiles reads the on-demand list called version, which
// was read for the announcement generation, into a staging directory instead of
// promising it. Its files arrive through RemoteFiles tagged with that same
// generation, so the transfer they belong to stays identifiable.
func (session *Session) DownloadRemoteClipboardFiles(version, generation uint64) error {
	if !session.clipboardEnabled() {
		return desktop.ErrClipboardOff
	}
	return session.client.DownloadClipboardFilesFor(version, generation)
}

// RemoteFiles returns the files the server's clipboard delivered since the
// previous call (see desktop.FileReceiver).
func (session *Session) RemoteFiles() (desktop.ReceivedFiles, bool) {
	session.mu.Lock()
	defer session.mu.Unlock()
	files, ok := session.remoteFiles, session.hasFiles
	session.remoteFiles, session.hasFiles = desktop.ReceivedFiles{}, false
	return files, ok
}

// onFileList records the server's file list read on demand, or why none
// arrived, for the workbench to promise it to the local clipboard.
func (session *Session) onFileList(files []rdpcore.ClipboardFile, version uint64, generation uint64, err error) {
	list := desktop.ClipboardFileList{Version: version, Generation: generation, Err: err}
	for _, file := range files {
		size := int64(-1)
		if file.HasSize {
			size = int64(min(file.Size, math.MaxInt64))
		}
		list.Files = append(list.Files, desktop.FileListing{Name: file.Name, Size: size, Dir: file.Dir})
	}
	session.mu.Lock()
	session.remoteFileList, session.hasFileList = list, true
	session.remoteListVersion = generation
	session.mu.Unlock()
	session.wake()
}

// RemoteFileList returns the server's file list delivered since the previous
// call (see desktop.FileLister).
func (session *Session) RemoteFileList() (desktop.ClipboardFileList, bool) {
	session.mu.Lock()
	defer session.mu.Unlock()
	list, ok := session.remoteFileList, session.hasFileList
	session.remoteFileList, session.hasFileList = desktop.ClipboardFileList{}, false
	return list, ok
}

// ReadRemoteFile reads part of a file of that list from the server (see
// desktop.FileLister).
func (session *Session) ReadRemoteFile(version uint64, index int, offset int64, length int) ([]byte, error) {
	return session.client.ReadClipboardFile(version, index, offset, length)
}

// ReleaseRemoteFileList lets the server's clipboard data go once the local
// clipboard no longer holds the promises made from it.
func (session *Session) ReleaseRemoteFileList(version uint64) {
	session.client.ReleaseClipboardFileList(version)
}

// DownloadRemoteFileList reads the list delivered on demand into a staging
// directory instead, for a caller that cannot promise it. generation is the
// remote clipboard generation the list was read for: the download carries it,
// so its files stay attributable to that transfer.
func (session *Session) DownloadRemoteFileList(version, generation uint64) error {
	return session.client.DownloadClipboardFilesFor(version, generation)
}

// ReceivingFiles reports the server's files being saved now (see
// desktop.FileReceiver).
func (session *Session) ReceivingFiles() (desktop.FileProgress, bool) {
	session.mu.Lock()
	defer session.mu.Unlock()
	return session.receiving, session.isReceiving
}

// CancelReceivingFiles stops saving the server's files.
func (session *Session) CancelReceivingFiles() { session.client.CancelClipboardFiles() }

// onFilesProgress records how far the server's files have been read. It runs
// on the download's goroutine once per chunk, and wakes the window only when
// what the progress card draws moves: a new file, or another hundredth of the
// whole (another MiB when the whole is not known).
func (session *Session) onFilesProgress(progress rdpcore.ClipboardFilesProgress) {
	next := desktop.FileProgress{Name: strings.ReplaceAll(progress.Name, `\`, "/"), Done: int64(min(progress.Done, math.MaxInt64)), Size: -1}
	step := next.Done >> 20
	if progress.HasTotal {
		next.Size = int64(min(progress.Total, math.MaxInt64))
		step = 0
		if next.Size > 0 {
			step = int64(float64(next.Done) / float64(next.Size) * 100)
		}
	}
	session.mu.Lock()
	changed := progress.Active != session.isReceiving || next.Name != session.receiving.Name || step != session.receivingStep
	session.receiving, session.isReceiving, session.receivingStep = next, progress.Active, step
	if !progress.Active {
		session.receiving = desktop.FileProgress{}
	}
	session.mu.Unlock()
	if changed {
		session.wake()
	}
}

// Bells: RDP has no bell the client hears.
func (session *Session) Bells() int { return 0 }

func (session *Session) clipboardEnabled() bool {
	session.mu.Lock()
	defer session.mu.Unlock()
	return session.opts.Clipboard
}

// SetClipboardSharing 实时开启或关闭当前 RDP 会话的剪贴板共享，无需断开重连。
func (session *Session) SetClipboardSharing(enabled bool) {
	session.mu.Lock()
	session.opts.Clipboard = enabled
	if !enabled {
		session.remote, session.hasText = "", false
		session.announcement, session.hasAnnouncement = clipboardAnnouncement{}, false
		session.remoteFiles, session.hasFiles = desktop.ReceivedFiles{}, false
		session.remoteTextVersion, session.remoteFilesVersion, session.remoteListVersion = 0, 0, 0
	}
	session.mu.Unlock()
	session.client.SetClipboardEnabled(enabled)
}

// ClipboardReady 返回底层剪贴板重定向通道是否已完成握手且未被远端策略拒绝。
func (session *Session) ClipboardReady() bool {
	return session.clipboardEnabled() && session.client.ClipboardReady()
}

// SyncClipboardText 推送本地剪贴板文本并同步等待服务端确认格式列表。
func (session *Session) SyncClipboardText(text string, timeout time.Duration) error {
	if !session.clipboardEnabled() {
		return desktop.ErrClipboardOff
	}
	err := session.client.SetClipboardSync(text, timeout)
	switch {
	case err == nil:
		return nil
	case errors.Is(err, rdpcore.ErrClipboardOff):
		return desktop.ErrClipboardOff
	case errors.Is(err, rdpcore.ErrClipboardNotReady):
		return desktop.ErrClipboardNotReady
	default:
		return err
	}
}

func (session *Session) SetClipboard(text string) error {
	if !session.clipboardEnabled() {
		return nil
	}
	return session.client.SetClipboard(text)
}

// SetClipboardImage offers a picture from this computer's clipboard as what the
// remote clipboard holds, replacing its text (see desktop.ImageClipboard).
func (session *Session) SetClipboardImage(png []byte) error {
	if !session.clipboardEnabled() {
		return nil
	}
	return session.client.SetClipboardImage(png)
}

// SetClipboardImageSync 与 SetClipboardImage 相同地宣告图片，并同步等待服务端确认
// 格式列表（见 desktop.ImageClipboardSync）。
func (session *Session) SetClipboardImageSync(png []byte, timeout time.Duration) error {
	if !session.clipboardEnabled() {
		return desktop.ErrClipboardOff
	}
	return translateClipboardError(session.client.SetClipboardImageSync(png, timeout))
}

// translateClipboardError 把剪贴板通道的错误翻译成本包的错误值。
func translateClipboardError(err error) error {
	if err == nil {
		return nil
	}
	switch {
	case errors.Is(err, rdpcore.ErrClipboardOff):
		return desktop.ErrClipboardOff
	case errors.Is(err, rdpcore.ErrClipboardNotReady):
		return desktop.ErrClipboardNotReady
	case errors.Is(err, rdpcore.ErrClipboardFilesUnsupported):
		return desktop.ErrFilesUnsupported
	case errors.Is(err, rdpcore.ErrNothingToOffer):
		return desktop.ErrNothingToOffer
	case errors.Is(err, rdpcore.ErrTooManyFiles):
		return desktop.ErrTooManyFiles
	case errors.Is(err, rdpcore.ErrFileNameTooLong):
		return desktop.ErrPathTooLong
	}
	return err
}

// SetClipboardFiles offers files of this computer to the server's clipboard, as a
// clipboard file transfer (see desktop.FileClipboard).
func (session *Session) SetClipboardFiles(paths []string) (desktop.FileOffer, error) {
	return session.offerClipboardFiles(paths, func(paths []string) (rdpcore.ClipboardFileOffer, error) {
		return session.client.SetClipboardFiles(paths)
	})
}

// SetClipboardFilesSync 与 SetClipboardFiles 相同地宣告文件，并同步等待服务端确认
// 格式列表（见 desktop.FileClipboardSync）。
func (session *Session) SetClipboardFilesSync(paths []string, timeout time.Duration) (desktop.FileOffer, error) {
	return session.offerClipboardFiles(paths, func(paths []string) (rdpcore.ClipboardFileOffer, error) {
		return session.client.SetClipboardFilesSync(paths, timeout)
	})
}

// offerClipboardFiles 是 SetClipboardFiles 与 SetClipboardFilesSync 的公共路径。
func (session *Session) offerClipboardFiles(paths []string, offer func([]string) (rdpcore.ClipboardFileOffer, error)) (desktop.FileOffer, error) {
	if !session.clipboardEnabled() {
		return desktop.FileOffer{}, desktop.ErrClipboardOff
	}
	got, err := offer(paths)
	result := desktop.FileOffer{Files: got.Files, Folders: got.Folders, Bytes: got.Bytes, Skipped: got.Skipped, FirstSkipped: got.FirstSkipped}
	switch {
	case err == nil:
		return result, nil
	case errors.Is(err, rdpcore.ErrClipboardFilesUnsupported):
		return result, desktop.ErrFilesUnsupported
	case errors.Is(err, rdpcore.ErrClipboardOff):
		return result, desktop.ErrClipboardOff
	case errors.Is(err, rdpcore.ErrClipboardNotReady):
		return result, desktop.ErrClipboardNotReady
	case errors.Is(err, rdpcore.ErrNothingToOffer):
		return result, desktop.ErrNothingToOffer
	case errors.Is(err, rdpcore.ErrTooManyFiles):
		return result, desktop.ErrTooManyFiles
	case errors.Is(err, rdpcore.ErrFileNameTooLong):
		return result, desktop.ErrPathTooLong
	}
	return result, err
}

// onPointer records what the server last said about its pointer. It runs on
// the connection's read goroutine.
func (session *Session) onPointer(update *rdpcore.PointerUpdate) {
	var kind desktop.PointerKind
	var shape desktop.PointerShape
	switch update.Type {
	case rdpcore.PointerNull:
		kind = desktop.PointerHidden
	case rdpcore.PointerDefault:
		kind = desktop.PointerSystem
	case rdpcore.PointerShape:
		if cached := session.shapeFrom(update); cached.Width > 0 {
			kind = desktop.PointerBitmap
			shape = cached
		} else {
			kind = desktop.PointerHidden // a shape that failed to decode hides
		}
	case rdpcore.PointerCached:
		// The client hands a cached shape on as a PointerShape; a cached index it has
		// no shape for names nothing, and the pointer stays as it was.
		return
	default:
		return
	}
	session.mu.Lock()
	session.pointerKind, session.pointerShape = kind, shape
	session.pointerVersion++
	session.mu.Unlock()
	session.wake()
}

// shapeFrom copies an update into a desktop shape, RGBA to BGRA as the
// presenter takes it, keeping the pixels the remote's pointer inverts.
func (session *Session) shapeFrom(update *rdpcore.PointerUpdate) desktop.PointerShape {
	shape := desktop.PointerShape{
		Width:  int(update.Width),
		Height: int(update.Height),
		HotX:   int(update.HotSpotX),
		HotY:   int(update.HotSpotY),
		BGRA:   make([]byte, len(update.Data)),
	}
	for index := 0; index+3 < len(update.Data); index += 4 {
		shape.BGRA[index] = update.Data[index+2]
		shape.BGRA[index+1] = update.Data[index+1]
		shape.BGRA[index+2] = update.Data[index]
		shape.BGRA[index+3] = update.Data[index+3]
	}
	if len(update.Invert) > 0 {
		shape.Invert = make([]bool, len(update.Invert))
		copy(shape.Invert, update.Invert)
	}
	return shape
}

// PointerShape implements desktop.PointerSource.
func (session *Session) PointerShape() (desktop.PointerKind, desktop.PointerShape, int) {
	session.mu.Lock()
	defer session.mu.Unlock()
	return session.pointerKind, session.pointerShape, session.pointerVersion
}

// RDP pointer event flags.
const (
	ptrMove   = 0x0800
	ptrDown   = 0x8000
	ptrLeft   = 0x1000
	ptrRight  = 0x2000
	ptrMiddle = 0x4000
)

var buttonFlags = [...]struct {
	button desktop.Buttons
	flag   uint16
}{{desktop.ButtonLeft, ptrLeft}, {desktop.ButtonRight, ptrRight}, {desktop.ButtonMiddle, ptrMiddle}}

// SendPointer sends a move, and a press or release for each button whose state
// changed since the last event.
func (session *Session) SendPointer(x, y int, buttons desktop.Buttons) error {
	x, y = clampCoordinate(x), clampCoordinate(y)
	session.mu.Lock()
	changed := session.buttons ^ buttons
	session.buttons = buttons
	session.mu.Unlock()
	if changed == 0 {
		return session.client.SendMouse(x, y, ptrMove)
	}
	for _, entry := range buttonFlags {
		if changed&entry.button == 0 {
			continue
		}
		flags := entry.flag
		if buttons&entry.button != 0 {
			flags |= ptrDown
		}
		if err := session.client.SendMouse(x, y, flags); err != nil {
			return err
		}
	}
	return nil
}

func clampCoordinate(value int) int { return max(0, min(value, 0xFFFF)) }

// maxNotches bounds what one wheel gesture sends.
const maxNotches = 10

func (session *Session) SendWheel(x, y int, wheel desktop.Wheel, _ desktop.Buttons) error {
	x, y = clampCoordinate(x), clampCoordinate(y)
	if wheel.Y != 0 {
		// A positive RDP rotation is away from the user, up; Wheel.Y is down.
		if err := session.client.SendMouseWheel(x, y, -max(-maxNotches, min(wheel.Y, maxNotches)), false); err != nil {
			return err
		}
	}
	if wheel.X != 0 {
		return session.client.SendMouseWheel(x, y, max(-maxNotches, min(wheel.X, maxNotches)), true)
	}
	return nil
}

// SendKey sends a key as a scancode. A character that has no key on a US
// keyboard is sent as a Unicode event instead. The server does not repeat a key
// it sees held, so a repeat of a key that is still down is sent again as such.
func (session *Session) SendKey(event desktop.KeyEvent) error {
	if event.Rune == 0 {
		code := keyCode(event.Key)
		if code == 0 {
			return nil
		}
		if event.Key == desktop.KeyShift {
			session.mu.Lock()
			session.shift = event.Down
			session.mu.Unlock()
		}
		return session.client.SendKeyboard(code, event.Down, event.Repeat)
	}
	if code, ok := runeCode(event.Rune); ok {
		session.mu.Lock()
		shift := session.shift
		session.mu.Unlock()
		// "!" arrives with Shift held when typed on a US keyboard; typed any other
		// way (a layout where it is unshifted) Shift is not, and is added.
		addShift := code.shift && !shift
		if addShift && event.Down {
			if err := session.client.SendKeyboard(0x2A, true, event.Repeat); err != nil {
				return err
			}
		}
		err := session.client.SendKeyboard(code.code, event.Down, event.Repeat)
		if addShift && !event.Down {
			if releaseErr := session.client.SendKeyboard(0x2A, false, false); err == nil {
				err = releaseErr
			}
		}
		return err
	}
	return session.typeRune(event.Rune, event.Down, event.Repeat)
}

// typeRune sends one character as Unicode events (a surrogate pair above the
// Basic Multilingual Plane), a press or a release.
func (session *Session) typeRune(r rune, down, repeat bool) error {
	if r < 0x20 || r == 0x7f || r > 0x10ffff {
		return nil
	}
	high, low := utf16.EncodeRune(r)
	if high == 0xFFFD && low == 0xFFFD { // in the BMP
		return session.client.SendUnicode(uint16(r), down, repeat)
	}
	if err := session.client.SendUnicode(uint16(high), down, repeat); err != nil {
		return err
	}
	return session.client.SendUnicode(uint16(low), down, repeat)
}

// tapScancode 使用物理键盘扫描码输入单个 ASCII 可打印字符，用于未声明支持 INPUT_FLAG_UNICODE 的受限服务端或登录框。
func (session *Session) tapScancode(code scancode) error {
	session.mu.Lock()
	shift := session.shift
	session.mu.Unlock()
	addShift := code.shift && !shift
	if addShift {
		if err := session.client.SendKeyboard(0x2A, true, false); err != nil {
			return err
		}
	}
	err := session.client.SendKeyboard(code.code, true, false)
	if err == nil {
		err = session.client.SendKeyboard(code.code, false, false)
	}
	if addShift {
		if releaseErr := session.client.SendKeyboard(0x2A, false, false); err == nil {
			err = releaseErr
		}
	}
	return err
}

// SupportsUnicodeInput 返回底层 RDP 连接是否协商支持 TS_UNICODE_KEYBOARD_EVENT（可直接注入字符并绕过远端输入法组词）。
func (session *Session) SupportsUnicodeInput() bool {
	return session != nil && session.client != nil && session.client.SupportsUnicodeInput()
}

// SendText 发送整段文本输入；在支持 Unicode 输入的服务端优先走 TS_UNICODE_KEYBOARD_EVENT 绕过输入法，并在切换到物理功能键前留出排空窗口以兼容嵌套 mstsc 转发。
func (session *Session) SendText(text string) error {
	if utf8.RuneCountInString(text) > maxTyped {
		return fmt.Errorf("rdp: text is too long to type (maximum %d characters)", maxTyped)
	}
	unicodeSupported := session.SupportsUnicodeInput()
	runes := []rune(text)
	sentUnicode := false
	scancodeBurst := 0
	for i := 0; i < len(runes); i++ {
		r := runes[i]
		if r == '\r' {
			if i+1 < len(runes) && runes[i+1] == '\n' {
				continue
			}
			r = '\n'
		}
		if r == '\n' || r == '\t' {
			if sentUnicode {
				// 嵌套 mstsc 双跳转发下，先给前序 VK_PACKET Unicode 字符留出合成上屏窗口再发物理 Enter/Tab 扫描码，防止乱序吞尾字。
				time.Sleep(15 * time.Millisecond)
				sentUnicode = false
			}
			scancodeBurst = 0
			key := desktop.KeyEnter
			if r == '\t' {
				key = desktop.KeyTab
			}
			if err := session.client.SendKeyboard(keyCode(key), true, false); err != nil {
				return err
			}
			if err := session.client.SendKeyboard(keyCode(key), false, false); err != nil {
				return err
			}
			continue
		}
		// 当服务端（如受限 RDP 代理或 Winlogon）未声明支持 INPUT_FLAG_UNICODE 时，ASCII 字符优先回退使用物理扫描码发送
		if !unicodeSupported {
			if code, ok := runeCode(r); ok {
				if scancodeBurst > 0 && scancodeBurst%8 == 0 {
					time.Sleep(4 * time.Millisecond)
				}
				if err := session.tapScancode(code); err != nil {
					return err
				}
				scancodeBurst++
				continue
			}
		}
		if err := session.typeRune(r, true, false); err != nil {
			return err
		}
		if err := session.typeRune(r, false, false); err != nil {
			return err
		}
		sentUnicode = true
	}
	return nil
}
