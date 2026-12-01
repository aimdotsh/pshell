// Copyright 2026 pshell contributors
// SPDX-License-Identifier: Apache-2.0

package workbench

import (
	"bufio"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

const sshLogChunk = 32 << 10

var errSSHLogBacklog = errors.New("disk writer fell behind terminal output")

// sshOutputLog has one producer (the terminal's window thread) and a bounded
// disk writer. A slow disk can stop this log without blocking the SSH session.
type sshOutputLog struct {
	chunks  chan []byte
	done    chan struct{}
	closed  bool
	ended   time.Time
	stopErr error
}

func (log *sshOutputLog) append(p []byte, at time.Time) {
	if log == nil || log.closed {
		return
	}
	for len(p) > 0 {
		select {
		case <-log.done:
			return
		default:
		}
		n := min(len(p), sshLogChunk)
		select {
		case log.chunks <- slices.Clone(p[:n]):
			p = p[n:]
		default:
			log.finish(at, errSSHLogBacklog)
			return
		}
	}
}

func (log *sshOutputLog) finish(at time.Time, err error) {
	if log.closed {
		return
	}
	log.closed, log.ended, log.stopErr = true, at, err
	close(log.chunks)
}

func (log *sshOutputLog) active() bool {
	if log == nil || log.closed {
		return false
	}
	select {
	case <-log.done:
		return false
	default:
		return true
	}
}

func (log *sshOutputLog) write(directory, title string, started time.Time) (err error) {
	if err := ensureSSHLogFolder(directory); err != nil {
		return err
	}
	runes := []rune(title)
	name := strings.TrimSuffix(exportFileName(string(runes[:min(len(runes), 40)]), "ssh", "log", started), ".log")
	file, err := os.CreateTemp(directory, name+"-*.log")
	if err != nil {
		return err
	}
	if err := restrictToOwner(file.Name()); err != nil {
		_ = file.Close()
		_ = os.Remove(file.Name())
		return err
	}
	defer func() { err = errors.Join(err, file.Close()) }()
	buffer := bufio.NewWriterSize(file, 64<<10)
	if _, err := fmt.Fprintf(buffer, "[SSH terminal opened %s · %q]\n", started.Format(time.RFC3339), title); err != nil {
		return err
	}
	flush := time.NewTicker(250 * time.Millisecond)
	defer flush.Stop()
	var filter sshLogText
	var text []byte
	for {
		select {
		case chunk, ok := <-log.chunks:
			if !ok {
				if _, err := buffer.Write(filter.finish(text[:0])); err != nil {
					return err
				}
				if log.stopErr != nil {
					_, err = fmt.Fprintf(buffer, "\n[SSH log incomplete · %s]\n", log.stopErr)
				} else {
					_, err = fmt.Fprintf(buffer, "\n[SSH terminal closed %s]\n", log.ended.Format(time.RFC3339))
				}
				return errors.Join(log.stopErr, err, buffer.Flush())
			}
			text = filter.append(text[:0], chunk)
			if _, err := buffer.Write(text); err != nil {
				return err
			}
		case <-flush.C:
			if err := buffer.Flush(); err != nil {
				return err
			}
		}
	}
}

func ensureSSHLogFolder(directory string) error {
	if err := os.Mkdir(directory, 0o700); err != nil && !errors.Is(err, os.ErrExist) {
		return err
	}
	info, err := os.Lstat(directory)
	if err != nil {
		return err
	}
	if !info.IsDir() {
		return fmt.Errorf("%s must be a local directory", directory)
	}
	return nil
}

func (state *State) sshLogFolder() string {
	return filepath.Join(filepath.Dir(state.options.StatePath), "ssh-logs")
}

func (state *State) openSSHLogFolder() {
	dir := state.sshLogFolder()
	err := ensureSSHLogFolder(dir)
	if err == nil {
		err = state.options.OpenFolder(dir)
	}
	if err != nil {
		state.showActionError(state.messages.SessionLogs.OpenSSHLogFolder, err.Error())
	}
}

func (state *State) startSSHOutputLog(session *Session) {
	if !state.hasSSHLogShell(session) || session.term.sshLog.active() {
		return
	}
	log := &sshOutputLog{chunks: make(chan []byte, 64), done: make(chan struct{})}
	session.term.sshLog = log
	dir, title, started, invalidate := state.sshLogFolder(), session.Title, state.wallNow(), state.options.Invalidate
	go func() {
		err := log.write(dir, title, started)
		close(log.done)
		if err != nil {
			state.aiPostWithInvalidator(func(s *State) {
				s.showActionError(s.messages.SessionLogs.AutoSSHLog, fmt.Sprintf(s.messages.SessionLogs.SSHLogWriteFailedFmt, err))
			}, invalidate)
		}
	}()
}

func (state *State) hasSSHLogShell(session *Session) bool {
	return state.options.StatePath != "" && session != nil && !session.isLocal() &&
		session.dialedProtocol == protocolSSH && session.dialedTerminal == terminalSSH &&
		session.term != nil && session.term.shell != nil
}

func (state *State) canToggleSSHLog(session *Session) bool {
	if !state.hasSSHLogShell(session) || state.closed || state.appAccessBlocked() {
		return false
	}
	select {
	case <-session.term.shell.Done():
		return false
	default:
		return true
	}
}

func (state *State) sshLogMenuLabel(session *Session) string {
	if session != nil && session.term != nil && session.term.sshLog.active() {
		return state.messages.SessionLogs.StopSSHLog
	}
	return state.messages.SessionLogs.StartSSHLog
}

func (state *State) toggleSSHOutputLog(session *Session) bool {
	if !state.canToggleSSHLog(session) {
		return false
	}
	if session.term.sshLog.active() {
		state.finishSSHOutputLog(session.term)
	} else {
		state.startSSHOutputLog(session)
	}
	state.syncMenuBar()
	return true
}

func (state *State) finishSSHOutputLog(t *terminal) {
	if t == nil || t.sshLog == nil {
		return
	}
	t.sshLog.finish(state.wallNow(), nil)
	state.stoppingSSHLogs = slices.DeleteFunc(state.stoppingSSHLogs, func(log *sshOutputLog) bool {
		select {
		case <-log.done:
			return true
		default:
			return false
		}
	})
	state.stoppingSSHLogs = append(state.stoppingSSHLogs, t.sshLog)
	t.sshLog = nil
}

// drainSSHOutputLog collects the last visible output before a user-driven
// close or redial discards the shell.
func (state *State) drainSSHOutputLog(session *Session) {
	if t := session.term; t != nil && t.sshLog != nil {
		state.closeDisconnectedShell(session)
		state.finishSSHOutputLog(t)
	}
}
