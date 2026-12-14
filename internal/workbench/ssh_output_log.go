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
	"unicode"
)

const sshLogChunk = 32 << 10

var errSSHLogBacklog = errors.New("disk writer fell behind terminal output")

// sshOutputLog has one producer (the terminal's window thread) and a bounded
// disk writer. A slow disk can stop this log without blocking the SSH session.
type sshOutputLog struct {
	directory       string
	escapePrefix    string
	chunks          chan []byte
	done            chan struct{}
	closed          bool
	manual, stopped bool
	ended           time.Time
	stopErr         error
	writeErr        error // published by closing done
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

func (log *sshOutputLog) write(title, fileName string, started time.Time, createDirectory bool) (err error) {
	file, err := openSSHLogFile(log.directory, title, fileName, started, createDirectory)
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
	startMessage := "SSH terminal opened"
	if log.manual {
		startMessage = "SSH log started"
	}
	if _, err := fmt.Fprintf(buffer, "[%s %s · %q]\n", startMessage, started.Format(time.RFC3339), title); err != nil {
		return err
	}
	flush := time.NewTicker(250 * time.Millisecond)
	defer flush.Stop()
	var filter sshLogText
	filter.append(nil, []byte(log.escapePrefix))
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
				} else if log.stopped {
					_, err = fmt.Fprintf(buffer, "\n[SSH log stopped %s]\n", log.ended.Format(time.RFC3339))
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

func validSSHLogDir(directory string) bool {
	return directory == "" || filepath.IsAbs(directory) && strings.IndexFunc(directory, unicode.IsControl) < 0
}

func validSSHLogName(name string) bool {
	return name == "" || len(name) <= 160 && filepath.IsLocal(name) && !strings.HasSuffix(name, ".") &&
		!strings.ContainsAny(name, "<>:\"/\\|?*") && strings.IndexFunc(name, unicode.IsControl) < 0
}

func openSSHLogFile(directory, title, name string, started time.Time, createDirectory bool) (*os.File, error) {
	if directory == "" || !createDirectory && !validSSHLogDir(directory) {
		return nil, fmt.Errorf("invalid SSH log directory %q", directory)
	}
	if !validSSHLogName(name) {
		return nil, fmt.Errorf("invalid SSH log file name %q", name)
	}
	if err := checkSSHLogFolder(directory, createDirectory); err != nil {
		return nil, err
	}
	if name != "" {
		extension := filepath.Ext(name)
		if !strings.EqualFold(extension, ".log") {
			extension = ".log"
			name += extension
		}
		file, err := os.OpenFile(filepath.Join(directory, name), os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
		if !errors.Is(err, os.ErrExist) {
			return file, err
		}
		return os.CreateTemp(directory, strings.TrimSuffix(name, extension)+"-*"+extension)
	}
	runes := []rune(title)
	name = exportFileName(string(runes[:min(len(runes), 40)]), "ssh", "log", started)
	return os.CreateTemp(directory, strings.TrimSuffix(name, ".log")+"-*.log")
}

func checkSSHLogFolder(directory string, create bool) error {
	if create {
		if err := os.Mkdir(directory, 0o700); err != nil && !errors.Is(err, os.ErrExist) {
			return err
		}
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
	state.openSSHLogDirectory(state.sshLogFolder(), true)
}

func (state *State) openSSHLogDirectory(dir string, create bool) {
	err := checkSSHLogFolder(dir, create)
	if err == nil {
		err = state.options.OpenFolder(dir)
	}
	if err != nil {
		state.showActionError(state.messages.SessionLogs.OpenSSHLogFolder, err.Error())
	}
}

func (state *State) sshSessionLogDirectory(session *Session) string {
	if session.host.SSHLogDir != "" {
		return session.host.SSHLogDir
	}
	return state.sshLogFolder()
}

func (state *State) openSSHSessionLogFolder(session *Session) bool {
	if !state.canToggleSSHLog(session) {
		return false
	}
	directory := state.sshSessionLogDirectory(session)
	if log := session.term.sshLog; log != nil && log.active() {
		directory = log.directory
	}
	useDefault := directory == state.sshLogFolder()
	if !useDefault && !validSSHLogDir(directory) {
		state.showActionError(state.messages.SessionLogs.OpenSSHLogFolder, state.messages.SessionLogs.SSHLogInvalidDir)
		return true
	}
	state.openSSHLogDirectory(directory, useDefault)
	return true
}

func (state *State) startSSHOutputLog(session *Session, manual bool) {
	if state.ClosingSSHLogs() || !state.hasSSHLogShell(session) || session.term.sshLog.active() {
		return
	}
	directory := state.sshSessionLogDirectory(session)
	log := &sshOutputLog{directory: directory, chunks: make(chan []byte, 64), done: make(chan struct{}), manual: manual}
	if manual {
		log.escapePrefix = session.term.screen.PendingEscapePrefix()
	}
	session.term.sshLog = log
	fileName, title, started, invalidate := session.host.SSHLogName, session.Title, state.wallNow(), state.options.Invalidate
	createDirectory := session.host.SSHLogDir == "" || directory == state.sshLogFolder()
	go func() {
		err := log.write(title, fileName, started, createDirectory)
		log.writeErr = err
		close(log.done)
		if err != nil {
			state.aiPostWithInvalidator(func(s *State) {
				s.showActionError(s.messages.SessionLogs.StartSSHLog, fmt.Sprintf(s.messages.SessionLogs.SSHLogWriteFailedFmt, err))
			}, invalidate)
		}
	}()
}

func (state *State) hasSSHLogShell(session *Session) bool {
	return state.options.StatePath != "" && session != nil && !session.host.NoSSHLog && !session.isLocal() &&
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
		session.term.sshLog.stopped = true
		state.finishSSHOutputLog(session.term)
	} else {
		state.startSSHOutputLog(session, true)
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
