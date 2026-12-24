//go:build darwin || windows || linux

// Modified for pshell in 2026 under the Apache License, Version 2.0.

package main

import (
	"errors"
	"io"
	"log"
	"math"
	"os"
	"path/filepath"
	"runtime"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/app/singleinstance"
	"github.com/vivaui/viva/gfx"
	"pshell/assets"
	"pshell/internal/buildinfo"
	"pshell/internal/datadir"
	"pshell/internal/diag"
	"pshell/internal/selfupdate"
	"pshell/internal/vault"
	"pshell/internal/workbench"
)

// tray is the application's status-area presence: an icon, and the menu that
// lists every session. It is nil on a desktop that has no status area, and the
// windows then close as they always did.
type tray struct {
	list *workbench.Tray
	item *app.StatusItem
	icon app.WindowIcon
}

// recentLog keeps what the program logged, for the diagnostics report.
var recentLog = diag.NewLog(400, 64<<10)

// terminalSymbolFontFamily is the family of the icon font this process
// registered, or "" when the platform could not take it. Every terminal face
// puts it last, for the private-use glyphs no installed font draws.
var terminalSymbolFontFamily string

func main() {
	// AppKit requires the process's main thread for NSApplication, windows and
	// status items. Pin the main goroutine before any setup that can yield; by
	// the time app.RunApplication locks later, the scheduler may already have
	// moved main to another OS thread.
	runtime.LockOSThread()
	log.SetOutput(io.MultiWriter(os.Stderr, recentLog))
	// OpenSSH runs SSH_ASKPASS as a child of ssh-add or ssh-sk-helper. Such a
	// launch carries this marker and must answer the prompt, not claim the
	// single instance and open a window.
	if os.Getenv("PSHELL_FIDO_ASKPASS") == "1" {
		os.Exit(runFidoAskpass(os.Args[1:]))
	}
	if len(os.Args) > 1 && os.Args[1] == "mcp-bridge" {
		os.Exit(runMCPBridge(os.Args[2:]))
	}
	if len(os.Args) > 1 && os.Args[1] == "mcp-serve" {
		os.Exit(runMCPServe(os.Args[2:]))
	}
	if len(os.Args) > 1 && os.Args[1] == selfupdate.Command {
		os.Exit(runApplyUpdate(os.Args[2:]))
	}
	if len(os.Args) > 1 && os.Args[1] == selfupdate.DebCommand {
		os.Exit(runInstallDeb(os.Args[2:]))
	}
	args, background := launchArguments(os.Args[1:])
	location := datadir.Current()
	// Claim the running copy first, then move a profile an earlier version left
	// in the default place. The claim serializes the move: a second copy hands
	// over and exits instead of moving a directory this one is using. A move
	// that fails ends the run rather than open the earlier profile for writing.
	primary, claim, err := startupEntry(func() (bool, *singleinstance.Instance, error) {
		if os.Getenv("VIVA_HEADLESS") != "" {
			if err := headlessClaim(location.Dir); err != nil {
				return false, nil, err
			}
			return true, nil, nil
		}
		return claimLaunch(location.Dir, handoffArguments(args, background), func(more []string) {
			windows.launch(more)
		})
	}, migrateLegacyDataDirectory)
	if err != nil {
		fatal(err)
	} else if !primary {
		explainSecondaryLaunch(os.Stderr)
		return
	} else if claim != nil {
		defer claim.Close()
	}
	if len(args) > 0 {
		windows.launch(args)
	}
	var hub *workbench.AIHub
	var closeProfileClaim func()
	defer func() {
		if closeProfileClaim != nil {
			closeProfileClaim()
		}
	}()
	defer stopLogging()
	var unregisterFont func()
	defer func() {
		if unregisterFont != nil {
			unregisterFont()
		}
	}()
	// Security-key agents started for a connection are stopped on quit; a
	// connection normally does this itself, but a quit can outrun one.
	defer workbench.ShutdownSecurityKeyAgents()
	err = app.RunApplication(func(application *app.Application) error {
		// A terminal prints icons from the Nerd Fonts private-use area, and no
		// system font is known to draw them: user prompts and file tools would
		// otherwise show boxes on a machine without a Nerd Font installed. The
		// font is icon-only and every terminal face puts it behind the chosen
		// one. Best effort: without it the terminal is what it was.
		if family, unregister, fontErr := app.RegisterFont(assets.SymbolsNerdFontMono); fontErr != nil {
			log.Printf("pshell: icon font: %v", fontErr)
		} else {
			terminalSymbolFontFamily = family
			// The picker can return from setup before the workbench is open.
			unregisterFont = unregister
		}
		application.OnQuitRequest(windows.quitWithDocuments)
		// OS handoffs queue until the selected profile has a workbench window.
		application.OnOpenURL(func(url string) { windows.launch([]string{url}) })
		application.OnOpenFile(func(path string) { windows.launch([]string{path}) })
		open := func(profile workbench.LocalProfile, hidden bool) error {
			selected := location
			if profile.Name != "" {
				primary, claim, err := claimLaunch(profile.Dir, nil, func(more []string) { windows.launch(more) })
				if err != nil {
					return err
				}
				if !primary {
					return errors.New("this profile is already open")
				}
				closeProfileClaim = claim.Close
				selected.Dir = profile.Dir
			}
			datadir.UseProfile(selected)
			startLogging()
			hub = workbench.NewAIHub(aiDatabasePath(selected.Dir))
			if err := startWorkbench(application, hub, len(args) == 0, hidden); err != nil {
				hub.Close()
				hub = nil
				stopLogging()
				recentLog = diag.NewLog(400, 64<<10)
				log.SetOutput(io.MultiWriter(os.Stderr, recentLog))
				datadir.UseProfile(location)
				if closeProfileClaim != nil {
					closeProfileClaim()
					closeProfileClaim = nil
				}
				return err
			}
			return nil
		}

		root := location.Dir
		if root == "" {
			var err error
			root, err = defaultDataDir()
			if err != nil {
				return err
			}
		}
		root, err := filepath.Abs(root)
		if err != nil {
			return err
		}
		if os.Getenv("VIVA_HEADLESS") != "" || workbench.IsManagedProfile(root) ||
			(background && !workbench.HasAdditionalProfiles(root)) {
			err = open(workbench.LocalProfile{Dir: root}, background)
		} else {
			err = workbench.OpenLocalProfilePicker(application, root, preferredLanguages(), func(profile workbench.LocalProfile) error {
				return open(profile, false)
			})
		}
		reportStarted(err)
		return err
	})
	if hub != nil {
		hub.Close()
	}
	// fatal exits without running deferred functions; stop the agents here as
	// well so a failed shutdown does not leave one running.
	workbench.ShutdownSecurityKeyAgents()
	if err != nil {
		fatal(err)
	}
	log.Print("pshell: exiting normally")
}

// startWorkbench loads only the selected profile. Starting its external agent
// and restoring additional windows both wait for cold-start unlock.
func startWorkbench(application *app.Application, hub *workbench.AIHub, restore, background bool) error {
	status := newTray(application)
	path := stateDatabasePath()
	trayIcon := !workbench.TrayIconHidden(path)
	locked := workbench.ProfilePasswordRequired(filepath.Dir(path))
	windowGroup.SetTransferProgress(func(_ int, fraction float32) {
		application.SetProgress(fraction)
	})

	var openWindowAt func(int) error
	ready := func() {
		if err := hub.Reconfigure(); err != nil {
			log.Printf("pshell: external agent access: %v", err)
		}
		if !restore || background {
			return
		}
		count, err := workbench.RestoreWindowCount(path)
		if err != nil {
			log.Printf("pshell: windows of the last run: %v", err)
			return
		}
		for id := 2; id <= count; id++ {
			if err := openWindowAt(id); err != nil {
				log.Printf("pshell: restore window %d: %v", id, err)
			}
		}
	}
	openWindowAt = func(id int) error {
		windowIDs = max(windowIDs, id)
		first := id == 1
		place := placement{windowID: id, rememberFrame: first}
		if first && locked {
			place.afterUnlock = ready
		}
		return openWorkbenchWindow(application, status, hub, func() error {
			return openWindowAt(nextWindowID())
		}, first && background, place)
	}

	if background && trayIcon {
		status.show(application)
	}
	if err := openWindowAt(1); err != nil {
		status.hide()
		return err
	}
	if !locked {
		ready()
	}
	if buildinfo.DockBadge != "" {
		application.SetDockBadge(buildinfo.DockBadge)
	}
	if trayIcon {
		status.show(application)
	}
	return nil
}

func mainWindowTitle() string { return buildinfo.ProductName }

// newTray makes the status-area list without an icon: the icon is added once
// the first window is up, because making it delays the window (see show).
func newTray(application *app.Application) *tray {
	return &tray{list: workbench.NewTray(func() { windows.quitWithDocuments(application.Quit) }), icon: workbench.AppIcon()}
}

// show puts the icon in the status area. Without one, a desktop with no
// StatusNotifier host, the application simply has no tray. It is safe to call
// more than once.
func (status *tray) show(application *app.Application) {
	if status == nil || status.item != nil {
		return
	}
	// The icon is named from the start: the shell shows this text as soon as the
	// pointer rests on it, which can be before the first window wake updates it.
	tooltip, _ := status.list.Tooltip()
	item, err := application.AddStatusItem(app.StatusItemConfig{
		Icon:    status.icon.StatusIcon(64),
		Tooltip: tooltip,
		// The system's menu, built when it opens. Where a desktop reports a
		// primary press as an activation instead (a Linux tray), it brings the
		// window back.
		Menu: status.list.Menu,
		OnClick: func(click app.StatusClick) {
			if click.Button == gfx.PointerButtonPrimary {
				status.list.ShowWindow()
			}
		},
	})
	if err != nil {
		if !errors.Is(err, app.ErrNoStatusArea) {
			log.Printf("pshell: no status icon: %v", err)
		}
		return
	}
	status.item = item
}

// hasStatusArea reports whether the application is in the status area, which is
// what lets it keep running when its last window closes.
func (status *tray) hasStatusArea() bool { return status != nil && status.item != nil }

func (status *tray) setIcon(icon app.WindowIcon) {
	if status == nil {
		return
	}
	if len(status.icon.RGBA) > 0 && len(icon.RGBA) > 0 && &status.icon.RGBA[0] == &icon.RGBA[0] {
		return
	}
	status.icon = icon
	if status.item != nil {
		if err := status.item.SetIcon(icon.StatusIcon(64)); err != nil {
			log.Printf("pshell: update tray icon: %v", err)
		}
	}
}

// setVisible applies the General settings' choice of a status-area icon. It
// runs on the event-loop thread, from the settings click.
func (status *tray) setVisible(application *app.Application, visible bool) {
	if visible {
		status.show(application)
		return
	}
	status.hide()
}

// hide takes the icon out of the status area, bringing back any window hiding
// there first so none is left unreachable. Without an icon the application
// cannot stay behind a closed window, so closing one quits as usual.
func (status *tray) hide() {
	if status == nil || status.item == nil {
		return
	}
	status.list.ShowHidden()
	status.item.Remove()
	status.item = nil
}

// keystore is where the saved-passwords vault of the data directory keeps its
// key: the system's own store, which is nil here, except in a portable copy.
// That one travels between computers and must leave nothing behind on them, so
// its key is a file next to the vault, which goes where the data goes.
func keystore() vault.Keystore { return keystoreFor(datadir.Current().Dir) }

func keystoreFor(dir string) vault.Keystore {
	if location := datadir.Current(); location.Portable && dir == location.Dir {
		return vault.FileKeystore{Path: filepath.Join(dir, "vault.key")}
	}
	return nil
}

// languageVariable names the environment variable that stands in for the
// system's language ("en", "zh-CN"), so a script or a test run gets the same
// texts on every computer. A language the user chose in Settings still wins.
const languageVariable = "PSHELL_LANG"

// preferredLanguages is the language list the application starts from.
func preferredLanguages() []string {
	if tag := os.Getenv(languageVariable); tag != "" {
		return []string{tag}
	}
	return app.PreferredLanguages()
}

// knownHostsPath is where the known-hosts file lives for a data directory; the
// state file sits next to it. Empty means the platform's usual place.
func knownHostsPath(dir string) string {
	if dir == "" {
		return ""
	}
	return filepath.Join(dir, "known_hosts")
}

// stateDatabasePath is the configuration store, which sits beside known_hosts in
// the data directory. It is opened by the windows and, at start, read once by
// the launcher to see how many windows the last run left.
func stateDatabasePath() string {
	dir := datadir.Current().Dir
	if dir == "" {
		// An empty directory means the platform's usual place, which is what the
		// windows resolve the store to as well: an empty path here would read no
		// window records at all and open a single window every time.
		var err error
		if dir, err = defaultDataDir(); err != nil {
			return ""
		}
	}
	return filepath.Join(dir, "config.db")
}

// aiDatabasePath is the assistant's database for a data directory; empty means
// the platform's usual place (next to the known-hosts file).
func aiDatabasePath(dir string) string {
	if dir == "" {
		return ""
	}
	return filepath.Join(dir, "ai.db")
}

// refresh brings the icon's tooltip up to date with the sessions that are open.
// It runs on the event-loop thread.
func (status *tray) refresh() {
	if !status.hasStatusArea() {
		return
	}
	if text, changed := status.list.Tooltip(); changed {
		status.item.SetTooltip(text)
	}
}

// windowGroup is every workbench window, so that a tab can move between them.
var windowGroup = workbench.NewGroup()

// placement says how a window is opened when it is not the usual new window: a
// torn-off tab opens one where the pointer let go, empty but for the tab.
type placement struct {
	origin *gfx.Point
	adopt  func(*workbench.State)
	blank  bool
	// windowID is which window of this run it is. Zero takes the next number,
	// which is what a torn-off window and the New Window command want; a window
	// restored at start is given the number its record is filed under.
	windowID int
	// rememberFrame makes this window keep its own place and size. Every window
	// opened at start does; a torn-off one belongs to one session and does not.
	rememberFrame bool
	afterUnlock   func()
}

// windowIDs numbers the windows of this run. The first is 1, and each window
// keeps its tabs and its place under that number, so two windows never write
// each other's. Windows are made on the event-loop thread, so a plain counter
// is enough.
var windowIDs int

// nextWindowID is the number for a window that was not given one.
func nextWindowID() int {
	windowIDs++
	return windowIDs
}

// placementWindowID is the number a window opens under. A placement without
// one takes the next number, so a torn-off window never shares the first
// window's number: its saved record and the tray entries named after it would
// collide with that window's own.
func placementWindowID(place placement) int {
	if place.windowID != 0 {
		return place.windowID
	}
	return nextWindowID()
}

func openWorkbenchWindow(application *app.Application, status *tray, hub *workbench.AIHub, newWindow func() error, background bool, place placement) error {
	importSource, sourceErr := developmentImportSource(datadir.Current().Dir)
	if sourceErr != nil {
		return sourceErr
	}
	windowID := placementWindowID(place)
	// Connection goroutines wake the window through this; it costs nothing
	// until a connection reports progress.
	var invalidator app.Invalidator
	invalidate := invalidator.Invalidate
	var state *workbench.State
	var mainWindow *app.Window
	// The close button and Command+W end up here. With a tray, a window that
	// has sessions hides (the connections go on, and the icon brings the window
	// back), and so does the last window, so that closing it leaves the
	// application in the status area instead of quitting it. Any other window
	// with nothing in it just closes, and so does every window when the user
	// chose in Settings that closing quits.
	requestClose := func(allow func()) {
		if state.ClosingSSHLogs() {
			return
		}
		// A window that closes or hides while it holds the keep-windows question
		// dismisses it first; otherwise the question's guard would outlive it and
		// swallow every later quit.
		windows.cancelKeepWindows(state)
		if status.hasStatusArea() && state.StaysInTray() && (state.WantsToStay() || status.list.WindowCount() <= 1) {
			log.Print("pshell: window hidden to the status area; the program keeps running")
			mainWindow.Hide()
			// A window that disappears into the status area is otherwise
			// indistinguishable from one that ended the program, so the first
			// time this happens the user is told the sessions are still there.
			state.NoteHiddenToTray()
			return
		}
		closeWindow := func() { state.FlushSSHLogs(allow) }
		if (status == nil && windows.count() == 1) || (status != nil && status.list.WindowCount() == 1) {
			// The last window ends the program just as the quit command does,
			// so it makes the same decision about keeping the windows.
			closeWindow = func() { windows.closeLastWindow(state, allow) }
		}
		if state.ConfirmClose(closeWindow) {
			invalidate()
			return
		}
		closeWindow()
	}
	state = workbench.New(workbench.Options{
		DevelopmentSource:    importSource,
		TerminalTransparency: app.Supports(app.CapabilityTransparentWindow),
		Invalidate:           invalidate, Invalidator: &invalidator, NewWindow: newWindow,
		Post:              application.Post,
		PostAfter:         application.PostAfter,
		SetMenuBar:        application.SetMenuBar,
		OpenContentWindow: application.OpenContentWindow,
		Group:             windowGroup, Blank: place.blank, Log: recentLog,
		LogDir: logDirectory(), PreviousCrash: crashNoticeFor(place),
		WindowID:            windowID,
		RememberWindowFrame: place.rememberFrame,
		TearOff: func(origin gfx.Point, adopt func(*workbench.State)) error {
			return openWorkbenchWindow(application, status, hub, newWindow, false, placement{origin: &origin, adopt: adopt, blank: true})
		},
		OpenDragPreview: func(size gfx.Size, origin gfx.Point, paint func(*gfx.Canvas, gfx.Size)) (workbench.DragPreview, error) {
			preview, err := application.OpenDragPreview(app.DragPreviewConfig{
				Width: int(math.Ceil(float64(size.Width))), Height: int(math.Ceil(float64(size.Height))), Origin: origin, Paint: paint,
			})
			if err != nil {
				return nil, err
			}
			return preview, nil
		},
		CloseWindow:        func() { requestClose(func() { mainWindow.Close() }) },
		KnownHostsPath:     knownHostsPath(datadir.Current().Dir),
		Keystore:           keystore(),
		PreferredLanguages: preferredLanguages,
		TerminalSymbolFont: terminalSymbolFontFamily,
		Raise:              func() { mainWindow.Show() },
		StartAtLogin:       loginStart(),
		StatusArea:         status.hasStatusArea,
		SetAppIcon: func(icon app.WindowIcon) {
			windowIcon := desktopWindowIcon(icon)
			if mainWindow != nil {
				if err := mainWindow.SetIcon(windowIcon); err != nil {
					log.Printf("pshell: update window icon: %v", err)
				}
			}
			status.setIcon(icon)
		},
		SetTrayIcon:     func(visible bool) { status.setVisible(application, visible) },
		Updater:         updater(),
		ProfileUnlocked: place.afterUnlock,
		Quit:            func() { windows.quitWithDocuments(application.Quit) },
		AISettingsChanged: func() {
			if err := hub.Reconfigure(); err != nil {
				log.Printf("pshell: external agent access: %v", err)
			}
		},
		// 离线加固：应用不注入更新源回调，启动时不会发起任何在线更新检查
		CheckUpdate: nil,
	})
	if place.adopt != nil {
		place.adopt(state)
	}
	// Local shells need no native window or network callback to start. Prepare
	// them before the first paint so the initial frame can publish terminal text
	// input; remote sessions remain deferred until the window is ready to wake.
	state.PrepareInitialLocalSessions()
	width, height := 1400, 900
	origin := place.origin
	maximized := false
	if place.rememberFrame {
		if frame, ok := state.RestoredWindowFrame(); ok {
			width, height = int(frame.Width), int(frame.Height)
			origin = &gfx.Point{X: frame.X, Y: frame.Y}
		}
		maximized = state.RestoredWindowMaximized()
	}
	window := state.WindowColor()
	width = max(width, workbench.MinimumWindowWidth)
	height = max(height, workbench.MinimumWindowHeight)
	var canvas gfx.Canvas
	state.Paint(&canvas, gfx.Size{Width: float32(width), Height: float32(height)})

	var nativeInput app.TextInput
	resolveInput := func(context app.TextInputContext) *app.TextInput {
		if state.ProfileLocked() {
			if editor := state.EditorFor(context.ID); editor != nil {
				nativeInput = app.TextInput{Editor: editor, NavigationKeys: context.NavigationKeys}
				return &nativeInput
			}
			return nil
		}
		if context.Terminal {
			return state.TerminalInput(context)
		}
		if input := state.SFTPInput(context); input != nil {
			return input
		}
		if input := state.SFTPTabInput(context); input != nil {
			return input
		}
		if input := state.RemoteToolsInput(context); input != nil {
			return input
		}
		if input := state.TerminalFindInput(context); input != nil {
			return input
		}
		if input := state.TerminalWordInput(context); input != nil {
			return input
		}
		// The assistant's message box is multi-line and takes Enter itself.
		if input := state.AIPanelInput(context); input != nil {
			return input
		}
		if input := state.NotesInput(context); input != nil {
			return input
		}
		editor := state.EditorFor(context.ID)
		if editor == nil {
			return nil
		}
		// Bounds, font size and color come from the field the component painted.
		nativeInput = app.TextInput{Editor: editor, NavigationKeys: context.NavigationKeys}
		return &nativeInput
	}

	var err error
	title := mainWindowTitle()
	if name := state.ProfileName(); name != "" {
		title += " · " + name
	}
	config := app.Config{
		Title:          title,
		Class:          desktopWindowClass(),
		Icon:           desktopWindowIcon(state.WindowIcon()),
		Tree:           workbench.Tree(),
		Width:          width,
		Height:         height,
		MinWidth:       workbench.MinimumWindowWidth,
		MinHeight:      workbench.MinimumWindowHeight,
		Origin:         origin,
		Maximized:      maximized,
		WindowMode:     app.WindowCustomTitlebar,
		TitlebarHeight: workbench.TitlebarHeight,
		WindowControls: state.WindowControlsStyle,
		TextInput:      resolveInput,
		Invalidator:    &invalidator,
		OnWake: func() {
			state.Wake()
			status.refresh()
		},
		OnCloseRequest: requestClose,
		ClearColor: app.Color{
			Red:   float64(window.Red),
			Green: float64(window.Green),
			Blue:  float64(window.Blue),
			Alpha: float64(window.Alpha),
		},
		Paint:         state.Paint,
		OnPointer:     state.Pointer,
		OnKey:         state.Key,
		OnShortcut:    state.Shortcut,
		OnFileDrop:    state.FileDrop,
		OnScroll:      state.Scroll,
		OnResize:      state.Resize,
		OnFrameChange: state.NoteWindowFrame,
		OnMinimize:    state.SetWindowMinimized,
		OnMaximize:    state.SetWindowMaximized,
		OnFullscreen:  state.SetWindowFullscreen,
		OnClosed: func() {
			log.Print("pshell: window closed")
			// A system close (Alt+F4) can land here without the close request
			// above, so release the question this window was holding before it
			// leaves the set.
			windows.cancelKeepWindows(state)
			windows.remove(state)
			hub.Remove(state)
			quitting := windows.isQuitting()
			remaining := windows.count()
			keepRecord := keepWindowRecordOnClose(quitting, windows.keepsWindowsOnQuit(), remaining, state.DiscardsWindowsOnExit())
			state.Close()
			if !keepRecord {
				state.DropWindowRecord()
			}
			if status != nil {
				status.list.Remove(state)
				status.refresh()
			}
		},
	}
	config.WindowBorderColor = state.WindowBorderColor
	// The workbench page routes the shell's own elements and the application
	// handlers keep the events it leaves; the workbench's Paint stays its own.
	config = state.WindowConfig(config)
	bindRDPCapsLock(&config, state, &canvas)
	mainWindow, err = application.OpenWindow(config, &canvas)
	if err == nil {
		// A macOS bundle keeps its packaged icon when it opens. Restore the
		// user's choice explicitly once its native window exists.
		if runtime.GOOS == "darwin" {
			if iconErr := mainWindow.SetIcon(state.WindowIcon()); iconErr != nil {
				log.Printf("pshell: restore Dock icon: %v", iconErr)
			}
		}
		state.SyncMenuBar()
		state.SetWindow(mainWindow.Frame, func() bool { return !mainWindow.Hidden() && !mainWindow.Closed() })
		state.SetShortcutCapture(mainWindow.CaptureSystemShortcuts)
		state.SetFullscreenControl(mainWindow.SetFullscreen)
		hub.Add(state, mainWindow.Show)
		windows.add(state)
		// The desktop sessions forward the local clipboard; watching it means
		// a change reaches them without the pointer moving first. It hangs on
		// the window's messages, so it starts once the window exists; where
		// the platform cannot watch, the pointer path in the workbench remains.
		if watchErr := app.OnClipboardChange(windowGroup.ClipboardChanged); watchErr != nil && !errors.Is(watchErr, app.ErrUnsupported) {
			log.Print("pshell: the clipboard cannot be watched: ", watchErr)
		}
		if background && status.hasStatusArea() {
			// Started at login: sit in the status area until the user wants it.
			mainWindow.Hide()
		}
		if status != nil {
			status.list.Add(state, mainWindow)
			// The icon can be up before this window exists (a start at login), so
			// its tooltip is named now instead of at the next wake.
			status.refresh()
		}
		// Wake once now that connections can reach the window: this is when
		// restored tabs are connected (see workbench.State.Wake).
		invalidator.Invalidate()
	} else {
		state.Close()
	}
	return err
}

// updater replaces the program with a newer release, or is nil when there is
// nowhere to keep downloads.
func updater() workbench.Updater {
	// 离线安全定制版彻底关闭客户端自更新替换机制
	return nil
}
