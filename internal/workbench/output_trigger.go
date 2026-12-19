package workbench

import (
	"bytes"
	"pshell/internal/term"
	"regexp"
	"time"
)

type outputTrigger struct {
	host       string
	expression *regexp.Regexp
}

type outputWatch struct {
	filter sshLogText
	line   []byte
	next   time.Duration
}

func (state *State) compileOutputRules() {
	ui := &state.highlighting
	ui.triggers = nil
	for i := range state.sessions {
		if t := state.sessions[i].term; t != nil {
			t.outputWatch = outputWatch{}
		}
	}
	for _, r := range ui.rules {
		if !r.Notify {
			continue
		}
		pattern := r.Pattern
		if !r.Regex {
			pattern = regexp.QuoteMeta(pattern)
		}
		if !r.CaseSensitive {
			pattern = "(?i)" + pattern
		}
		if rx, err := regexp.Compile(pattern); err == nil && !rx.MatchString("") {
			ui.triggers = append(ui.triggers, outputTrigger{r.HostID, rx})
		}
	}
}

// Only inspect output. Never interpolate a terminal string into an action,
// command, or desktop notification. Bound the retained partial line per tab.
func (state *State) observeOutputRules(s *Session, data []byte) {
	if len(state.highlighting.triggers) == 0 {
		return
	}
	w := &s.term.outputWatch
	if state.notifyOff || state.appAccessBlocked() || s.term.screen.Modes().AltScreen {
		*w = outputWatch{}
		return
	}
	now := state.now()
	lines := w.filter.append(w.line, data)
	for {
		line, tail, more := bytes.Cut(lines, []byte{'\n'})
		if len(line) > 0 && now >= w.next {
			for _, r := range state.highlighting.triggers {
				if (r.host == "" || r.host == s.host.CatalogID) && r.expression.Match(line) {
					state.terminalNotification(s.ID, term.Notification{Body: state.noteText("Terminal output matched a highlight rule.", "终端输出匹配了高亮规则。")})
					w.next = now + 10*time.Second
					break
				}
			}
		}
		if !more {
			if len(line) > 4096 {
				line = line[len(line)-4096:]
			}
			w.line = append(w.line[:0], line...)
			return
		}
		lines = tail
	}
}
