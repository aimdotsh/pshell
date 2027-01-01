// Adapted from Motty 0.5.18 internal/workbench/connection_timings.go (Apache-2.0).
// Modified for pshell's tab menu and headless dialog tests.
package workbench

import (
	"strings"
	"testing"
	"time"

	"pshell/internal/sshconn"
)

type timedTestConnection struct{ Connection }

func (timedTestConnection) ConnectionTimings() []sshconn.ConnectTiming {
	return []sshconn.ConnectTiming{{Stage: sshconn.ConnectAuthentication, Elapsed: 123 * time.Millisecond, State: sshconn.TimingCompleted}}
}

func TestTabConnectionTimings(t *testing.T) {
	state := newTestState(t, testOptions(t))
	openHost(state)
	session := &state.sessions[0]
	session.conn = timedTestConnection{session.conn}
	rightClickTab(state, hitTabList.At(int(state.deck.ActiveWorkspace())))
	clickPageMenuRow(t, state, state.language.ConnectionTimings().Title)
	_, texts := paintedTexts(state)
	body := strings.Join(texts, " ")
	if state.modal != modalConnectionTimings || !strings.Contains(body, "123ms") || !strings.Contains(body, state.language.ConnectionTimings().Authentication) {
		t.Fatalf("missing authentication timing: %v", texts)
	}
}
