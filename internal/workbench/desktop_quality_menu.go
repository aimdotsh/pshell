// Modified for pshell in 2026 under the Apache License, Version 2.0.

package workbench

import (
	"github.com/vivaui/viva/ui"

	"pshell/internal/desktop"
)

// The quality menu of a remote desktop's bar: the same choices as the host
// editor's Quality and bandwidth section, for the session that is open. They
// are saved with the host, so the next connection starts the same way. A VNC
// session takes them at once; RDP fixes them in its handshake, so a change asks
// to connect again, as the tab's menu does.

// setDesktopQuality changes the quality choices of a session's host, saves them
// and gives them to the session: VNC applies them to the running connection,
// anything else asks to reconnect. The resolution menu changes a host the same
// way.
func (state *State) setDesktopQuality(session *Session, change func(*Host)) {
	previous := session.host
	host := previous
	change(&host)
	reconnectUnchanged := host.ColorDepth == previous.ColorDepth && host.PreferredEncoding == previous.PreferredEncoding &&
		host.desktopEffects() == previous.desktopEffects() &&
		host.DesktopWidth == previous.DesktopWidth && host.DesktopHeight == previous.DesktopHeight
	if reconnectUnchanged && host.DisplayLevels == previous.DisplayLevels && host.Clipboard == previous.Clipboard {
		return
	}
	if index := state.hostIndex(session.HostID); index >= 0 {
		state.replaceHost(index, state.hosts[index], hostWithQuality(state.hosts[index], host))
		state.save()
	} else {
		session.host = host
	}
	session.reusePolicy = reusePolicyFor(session.host)
	if session.desk != nil {
		if session.host.Clipboard != previous.Clipboard {
			// The switch changes what the session may share: a transfer asked
			// under the old setting is revoked, and what the remote was holding
			// for this side is let go.
			session.desk.clipboardVersion++
			// A session's grant belongs to the sharing state it was given
			// under: turning the switch off (or on again) revokes it, while the
			// host's saved grant is unaffected.
			session.desk.clipboardSessionAllowed = false
			state.removeDesktopClipboardSession(session.ID, desktopClipboardDiscard)
			session.desk.clipboard = session.host.Clipboard
			// A paste chord pressed for a supply of the old sharing state is
			// revoked with it.
			session.desk.pasteTakenOverKey = ""
			session.desk.files.revokePaste()
			if !session.host.Clipboard {
				session.desk.sentClip = ""
				session.desk.sentImage = imageDigest{}
				state.releaseRemoteFileState(session.desk)
			}
			if clipper, ok := session.desk.session.(desktop.ClipboardAdjuster); ok {
				clipper.SetClipboardSharing(session.host.Clipboard)
			}
			if session.host.Clipboard && session.desk.active {
				state.syncClipboard(session.desk)
			}
		}
		if adjuster, ok := session.desk.session.(desktop.LevelsAdjuster); ok {
			adjuster.SetDisplayLevels(session.host.DisplayLevels)
		}
		// 若仅修改了客户端本地显示色阶范围或共享剪贴板开关，实时生效且不触发重连提示
		if reconnectUnchanged {
			return
		}
		if adjuster, ok := session.desk.session.(desktop.QualityAdjuster); ok {
			if err := adjuster.SetQuality(session.host.ColorDepth, session.host.PreferredEncoding); err != nil {
				state.showActionFailure(state.messages.Desktop.Quality, err, err.Error())
			}
			return
		}
	} else if reconnectUnchanged {
		return
	}
	if state.canReconnectLive(session) {
		state.askSessionLink(session, false)
	}
}

func hostWithQuality(saved, chosen Host) Host {
	saved.ColorDepth, saved.PreferredEncoding, saved.Effects = chosen.ColorDepth, chosen.PreferredEncoding, chosen.Effects
	saved.DisplayLevels = chosen.DisplayLevels
	saved.Clipboard = chosen.Clipboard
	saved.DesktopWidth, saved.DesktopHeight = chosen.DesktopWidth, chosen.DesktopHeight
	return saved
}

// declareDesktopQualityMenu declares the menu under the bar's quality button.
func (state *State) declareDesktopQualityMenu(c ui.C, session *Session, view *desktopView, anchor ui.Box) {
	if !view.qualityMenu {
		return
	}
	m := state.messages.Desktop
	host := session.host
	rdp := host.Protocol == protocolRDP
	depths := vncColorDepths[:]
	if rdp {
		depths = rdpColorDepths[:]
	}
	ui.PopupLayer(c, dialogLayer)
	ui.Menu(c, anchor, &view.qualityMenu, func(menu *ui.MenuItems) {
		menu.WidthRange(284, 284)
		if menu.Item(m.ShareClipboard).Checked(host.Clipboard).Clicked() {
			enabled := !host.Clipboard
			c.After(func() { state.setDesktopQuality(session, func(host *Host) { host.Clipboard = enabled }) })
		}
		menu.Separator()
		menu.Label(m.DisplayLevelsField)
		for _, levels := range displayLevelsOptions {
			if menu.Item(state.displayLevelsLabel(levels)).Chosen(host.DisplayLevels == levels).Clicked() {
				chosen := levels
				c.After(func() { state.setDesktopQuality(session, func(host *Host) { host.DisplayLevels = chosen }) })
			}
		}
		menu.Separator()
		if rdp {
			menu.Label(m.QualityReconnectNote)
		}
		menu.Label(m.ColorDepthField)
		for _, depth := range depths {
			if menu.Item(state.colorDepthLabel(depth)).Chosen(colorDepthOrDefault(host.ColorDepth) == depth).Clicked() {
				chosen := savedColorDepth(depth, depths[1:])
				c.After(func() { state.setDesktopQuality(session, func(host *Host) { host.ColorDepth = chosen }) })
			}
		}
		menu.Separator()
		if !rdp {
			menu.Label(m.EncodingPreferenceField)
			for _, encoding := range vncEncodings {
				if menu.Item(state.desktopEncodingLabel(encoding)).Chosen(host.PreferredEncoding == encoding).Clicked() {
					c.After(func() { state.setDesktopQuality(session, func(host *Host) { host.PreferredEncoding = encoding }) })
				}
			}
			return
		}
		menu.Label(m.QualityHeading)
		effects := host.desktopEffects()
		for index, effect := range effectChoices(m, &effects) {
			if menu.Item(effect.label).Checked(*effect.setting).Clicked() {
				c.After(func() {
					state.setDesktopQuality(session, func(host *Host) {
						next := host.desktopEffects()
						flipped := effectChoices(m, &next)[index].setting
						*flipped = !*flipped
						if next == desktop.DefaultEffects() {
							host.Effects = nil
						} else {
							host.Effects = &next
						}
					})
				})
			}
		}
	})
}
