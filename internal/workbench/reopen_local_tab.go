package workbench

import (
	"slices"

	"pshell/internal/diag"
)

const closedLocalTabLimit = 10

// Keep only launch metadata. Never retain a Session, Host, terminal-reported
// title (which may contain a command), or startup script.
type closedLocalTab struct {
	directory, shell, title string
	custom                  bool
}

func (state *State) rememberLocalTab(session *Session) {
	if session.HostID != localHostID || session.containerCommand != "" {
		return
	}
	tab := closedLocalTab{shell: session.host.localShell, title: session.Title, custom: session.customTitle}
	if conn, ok := session.conn.(*localConn); ok && conn.shell != "" {
		tab.shell = conn.shell
	}
	if diag.ContainsCredentials(tab.shell) {
		return
	}
	if diag.ContainsCredentials(tab.title) {
		tab.title, tab.custom = state.messages.LocalTerminalTitle, false
	}
	if validLocalDirectory(session.localDirectory) && !diag.ContainsCredentials(session.localDirectory) {
		tab.directory = session.localDirectory
	}
	if len(state.closedLocalTabs) == closedLocalTabLimit {
		state.closedLocalTabs = slices.Delete(state.closedLocalTabs, 0, 1)
	}
	state.closedLocalTabs = append(state.closedLocalTabs, tab)
}

func (state *State) reopenLocalTab() *Session {
	n := len(state.closedLocalTabs)
	if n == 0 {
		return nil
	}
	tab := state.closedLocalTabs[n-1]
	host := localHost(tab.title)
	host.localShell = tab.shell
	// Always open a new tab. An empty directory means home, even when the
	// active terminal would normally supply a folder for a new shell.
	state.pendingWorkspace, state.pendingPane, state.pendingDirectory = 0, 0, tab.directory
	session := state.createHostSession(host, host.Address)
	if session == nil {
		return nil
	}
	state.closedLocalTabs = slices.Delete(state.closedLocalTabs, n-1, n)
	if conn, ok := session.conn.(*localConn); ok && tab.directory != "" && conn.dir == "" {
		session.localDirectory = ""
		state.save()
		state.showActionWarning(state.messages.ReopenLocalTab, state.messages.ReopenLocalFallback)
	}
	if tab.custom {
		state.applyTabRename(state.deck.ActiveWorkspace(), tab.title)
	}
	return session
}
