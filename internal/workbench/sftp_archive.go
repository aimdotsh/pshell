// Modified for pshell in 2026 under the Apache License, Version 2.0.

package workbench

import (
	"context"
	"errors"
	"fmt"
	"path"
	"strings"

	"github.com/vivaui/viva/components"
	"github.com/vivaui/viva/text"
	"pshell/internal/sftpclient"
	"pshell/internal/sshconn"
)

const (
	archiveMissingTool = "PSHELL_ARCHIVE_MISSING_TOOL:"
	archiveExists      = "PSHELL_ARCHIVE_DESTINATION_EXISTS"
	archiveTarCommand  = "COPYFILE_DISABLE=1 tar"
)

type archiveResult struct {
	sequence                         uint64
	directory, source, label, target string
	compress                         bool
	output                           []byte
	err                              error
}

func (state *State) pumpSFTPArchive(session *Session, view *sftpView) {
	if view.archiveResults == nil {
		return
	}
	select {
	case result := <-view.archiveResults:
		view.archiveResults = nil
		state.finishSFTPArchive(session.ID, view, result.sequence, result.directory, result.source, result.label, result.target, result.compress, result.output, result.err)
	default:
	}
}

func archiveToolCheck(tool string) string {
	return "if ! command -v " + shellQuote(tool) + " >/dev/null 2>&1; then printf '%s\\n' " +
		shellQuote(archiveMissingTool+tool) + "; exit 127; fi; "
}

func archiveDestinationCheck(destination string) string {
	quoted := shellQuote(destination)
	return "if [ -e " + quoted + " ] || [ -L " + quoted + " ]; then printf '%s\\n' " +
		shellQuote(archiveExists) + "; exit 17; fi; "
}

// Non-interactive SSH sessions often start in the C locale. Info-ZIP may
// otherwise discard Unicode characters while converting archive member names.
func archiveUTF8Locale() string {
	return "if command -v locale >/dev/null 2>&1; then " +
		"for archive_locale in C.UTF-8 C.utf8 en_US.UTF-8 en_US.utf8; do " +
		"case \"$(LC_ALL=\"$archive_locale\" locale charmap 2>/dev/null)\" in " +
		"UTF-8|UTF8) export LC_ALL=\"$archive_locale\"; break;; esac; done; fi; "
}

// maxArchiveCommandBytes bounds the command that carries a selection to the
// server. The command travels as one argument of the remote shell, and Linux
// caps a single argument at 128 KiB; the bound here leaves room for the rest
// of the command. A selection that does not fit is refused with a message
// instead of being sent and lost.
const maxArchiveCommandBytes = 64 * 1024

// sftpArchiveCommand is how an archive reaches the server: the command, and
// the member list it reads from its standard input when the connection can
// carry one.
type sftpArchiveCommand struct {
	command string
	input   []byte
}

// errArchiveTooLarge reports a selection that cannot travel in one command.
var errArchiveTooLarge = errors.New("the selection is too large to archive in one command")

// compressCommand packs one source into destination. It keeps the single-item
// form for callers that compress one file or folder.
func compressCommand(source, destination string) string {
	return compressCommandFor([]string{source}, destination)
}

// compressMemberNames are the archive members a selection packs: the base
// names of its sources, each an explicit relative literal path (`./name`).
// A bare name could collide with an archive tool's argument syntax (Info-ZIP
// reads a lone dash from standard input), so the path prefix keeps every
// member a path and never an option.
func compressMemberNames(sources []string) []string {
	names := make([]string, 0, len(sources))
	seen := make(map[string]bool, len(sources))
	for _, source := range sources {
		name := path.Base(source)
		if name == "" || name == "." || name == "/" || seen[name] {
			continue
		}
		seen[name] = true
		names = append(names, "./"+name)
	}
	return names
}

// memberNamesHaveBackslash reports whether a member name carries a backslash.
// Such names must use the inline argument form. BSD tar does not implement the
// GNU-only --no-unquote option, while an inline shell-quoted argument is literal
// on both tar implementations.
func memberNamesHaveBackslash(names []string) bool {
	for _, name := range names {
		if strings.ContainsRune(name, '\\') {
			return true
		}
	}
	return false
}

// archiveTarCommandFor adds GNU tar's backslash protection only when the
// selected names need it. BSD tar does not understand --no-unquote, so the
// option is detected on the remote host instead of being sent unconditionally.
func archiveTarCommandFor(names []string) string {
	if !memberNamesHaveBackslash(names) {
		return archiveTarCommand
	}
	return "pshell_tar_options=''; if tar --no-unquote --version >/dev/null 2>&1; then pshell_tar_options='--no-unquote'; fi; " +
		archiveTarCommand + " $pshell_tar_options"
}

// compressCommandFor packs every source into one archive on the server. The
// sources must share a parent directory, which is how a file panel's selection
// is laid out; their base names become the archive's top-level members. The
// staging directory beside the final archive publishes the result atomically
// without replacing an existing file, directory or dangling symlink.
//
// ZIP is told not to expand wildcards itself, so a member named `a*b` is
// packed as the file it is, and to fail when an input is missing or
// unreadable, so a partial archive is never published; tar fails on its own
// and the staging trap keeps a partial archive from being linked into place.
func compressCommandFor(sources []string, destination string) string {
	names := compressMemberNames(sources)
	if len(names) == 0 {
		return ""
	}
	arguments := strings.Join(quotedMemberNames(names), " ")
	lower := strings.ToLower(destination)
	var tools, pack, payload string
	switch {
	case strings.HasSuffix(lower, ".zip"):
		tools, payload = archiveToolCheck("zip")+archiveUTF8Locale(), "archive.zip"
		pack = "zip -q -r -nw -MM \"$stage/" + payload + "\" -- " + arguments
	case strings.HasSuffix(lower, ".tar.gz"), strings.HasSuffix(lower, ".tgz"):
		tools, payload = archiveToolCheck("tar")+archiveToolCheck("gzip"), "archive.tar.gz"
		pack = archiveTarCommandFor(names) + " -czf \"$stage/" + payload + "\" -- " + arguments
	default:
		return ""
	}
	return compressCommandWith(destination, path.Dir(sources[0]), tools, payload, pack)
}

// compressArchivePlan is how a selection reaches the server. When the
// connection can carry input, the member list travels on the command's
// standard input (tar's -T -, ZIP's -@), so the command stays the same size
// however many items were selected and no name has to be escaped for the
// shell. Otherwise the list is quoted into the command, which is then
// bounded: a selection that does not fit is refused before anything is sent.
func compressArchivePlan(sources []string, destination string, listOnInput bool) (sftpArchiveCommand, error) {
	names := compressMemberNames(sources)
	if len(names) == 0 {
		return sftpArchiveCommand{}, errors.New("the selection has nothing to archive")
	}
	lower := strings.ToLower(destination)
	var tools, pack, payload string
	switch {
	case strings.HasSuffix(lower, ".zip"):
		tools, payload = archiveToolCheck("zip")+archiveUTF8Locale(), "archive.zip"
		if listOnInput {
			pack = "zip -q -r -nw -MM \"$stage/" + payload + "\" -@"
		} else {
			pack = "zip -q -r -nw -MM \"$stage/" + payload + "\" -- " + strings.Join(quotedMemberNames(names), " ")
		}
	case strings.HasSuffix(lower, ".tar.gz"), strings.HasSuffix(lower, ".tgz"):
		tools, payload = archiveToolCheck("tar")+archiveToolCheck("gzip"), "archive.tar.gz"
		// GNU tar unquotes backslashes in -T input. Use inline arguments for
		// ordinary names and add GNU tar's option conditionally for a literal
		// backslash name. BSD tar rejects that GNU-only option.
		if listOnInput && !memberNamesHaveBackslash(names) {
			pack = archiveTarCommandFor(names) + " -czf \"$stage/" + payload + "\" -T -"
		} else {
			pack = archiveTarCommandFor(names) + " -czf \"$stage/" + payload + "\" -- " + strings.Join(quotedMemberNames(names), " ")
		}
	default:
		return sftpArchiveCommand{}, errors.New("the archive name must end in .tar.gz, .tgz or .zip")
	}
	command := compressCommandWith(destination, path.Dir(sources[0]), tools, payload, pack)
	plan := sftpArchiveCommand{command: command}
	if listOnInput {
		plan.input = []byte(strings.Join(names, "\n") + "\n")
		return plan, nil
	}
	if len(command) > maxArchiveCommandBytes {
		return sftpArchiveCommand{}, fmt.Errorf("%w: %d bytes", errArchiveTooLarge, len(command))
	}
	return plan, nil
}

// quotedMemberNames are the member names a shell-safe command carries.
func quotedMemberNames(names []string) []string {
	quoted := make([]string, 0, len(names))
	for _, name := range names {
		quoted = append(quoted, shellQuote(name))
	}
	return quoted
}

// compressCommandWith is the whole server-side command: the tool checks, the
// staging directory, the pack, and the atomic publish.
func compressCommandWith(destination, directory, tools, payload, pack string) string {
	parent := path.Dir(destination)
	return "( " + tools + archiveToolCheck("mktemp") + archiveToolCheck("ln") +
		archiveDestinationCheck(destination) + "stage=$(mktemp -d -- " +
		shellQuote(path.Join(parent, ".pshell-compress.XXXXXXXX")) + ") || exit; " +
		"trap 'rm -rf -- \"$stage\"' 0; " +
		"cd -- " + shellQuote(directory) + " || exit; " + pack + " || exit; " +
		"if ! ln -- \"$stage/" + payload + "\" " + shellQuote(destination) + "; then " +
		archiveDestinationCheck(destination) + "exit 1; fi ) 2>&1"
}

// archiveToolRejectsOptions reports whether a failed archive tool said it did
// not understand an option, which is how an older Info-ZIP refuses the flags
// this command needs.
func archiveToolRejectsOptions(output string) bool {
	lower := strings.ToLower(output)
	for _, phrase := range []string{"invalid option", "unrecognized option", "unknown option", "illegal option", "no such option", "invalid command arguments"} {
		if strings.Contains(lower, phrase) {
			return true
		}
	}
	return false
}

// compressibleSFTPEntries reports whether the selected server entries can be
// packed into a single archive: at least one item, none of them a symbolic
// link, and a POSIX server that provides tar or zip.
func compressibleSFTPEntries(system sshconn.RemoteSystem, entries []sftpclient.Entry) bool {
	if system == sshconn.SystemWindows || len(entries) == 0 {
		return false
	}
	for _, entry := range entries {
		if entry.IsLink() {
			return false
		}
	}
	return true
}

func (state *State) canCompressSFTP(session *Session, view *sftpView) bool {
	if view.local {
		return false
	}
	return compressibleSFTPEntries(session.host.System, selectedSFTPEntries(view))
}

// compressSelectionLabel names the items an archive dialog or status line is
// about, without growing without bound on a large selection.
func compressSelectionLabel(entries []sftpclient.Entry) string {
	const shown = 3
	names := make([]string, 0, min(len(entries), shown))
	for index := 0; index < len(entries) && index < shown; index++ {
		names = append(names, entries[index].Name)
	}
	label := strings.Join(names, ", ")
	if len(entries) > shown {
		label += " …"
	}
	return label
}

// compressArchiveName is the default archive name: the item's own name for a
// single selection, or the folder's name when several items are packed together.
func compressArchiveName(directory string, entries []sftpclient.Entry) string {
	if len(entries) == 1 {
		return entries[0].Name + ".tar.gz"
	}
	base := path.Base(directory)
	if base == "" || base == "." || base == "/" {
		base = "archive"
	}
	return base + ".tar.gz"
}

func (state *State) openSFTPCompressDialog(view *sftpView) {
	session, ok := state.sftpSession(view)
	if !ok || !state.canCompressSFTP(session, view) {
		return
	}
	entries := selectedSFTPEntries(view)
	view.dialogEditor, view.dialogEditor2 = text.Editor{}, text.Editor{}
	view.dialogEntries, view.dialogEntry = entries, entries[0]
	view.archiveDirectory = view.path
	view.dialogError = ""
	view.dialogEditor.Insert(compressArchiveName(view.path, entries))
	view.dialog = sftpDialogCompress
}

func (state *State) submitSFTPCompress(view *sftpView) bool {
	session, ok := state.sftpSession(view)
	if !ok || session.conn == nil {
		return false
	}
	name := strings.TrimSpace(view.dialogEditor.String())
	directory := view.archiveDirectory
	if directory == "" {
		directory = view.path
	}
	entries := view.dialogEntries
	if len(entries) == 0 && view.dialogEntry.Name != "" {
		entries = []sftpclient.Entry{view.dialogEntry}
	}
	if len(entries) == 0 {
		return false
	}
	sources := make([]string, len(entries))
	for index := range entries {
		sources[index] = path.Join(directory, entries[index].Name)
	}
	if name == "" || strings.ContainsAny(name, "/\\\x00\r\n") {
		view.dialogError = state.messages.Tools.CompressErrorName
		return false
	}
	plan, err := compressArchivePlan(sources, path.Join(directory, name), state.compressCarriesInput(view, session, entries))
	if err != nil {
		if errors.Is(err, errArchiveTooLarge) {
			view.dialogError = state.messages.Tools.CompressErrorTooLarge
			return false
		}
		view.dialogError = state.messages.Tools.CompressErrorName
		return false
	}
	state.startSFTPArchive(session, view, directory, entries[0].Name, name, compressSelectionLabel(entries), plan, true)
	return true
}

// compressCarriesInput reports whether the member list may travel on the
// command's standard input. The probe is the connection the command will run
// on, not the session's own. A name with a newline would end a line of the
// list, and a backslash would be un-escaped by GNU tar's -T, so those names
// take the quoted inline path instead.
func (state *State) compressCarriesInput(view *sftpView, session *Session, entries []sftpclient.Entry) bool {
	connection := view.fileConnection(session)
	if _, ok := connection.(commandInputRunner); !ok {
		return false
	}
	for _, entry := range entries {
		if strings.ContainsAny(entry.Name, "\n\r\\") {
			return false
		}
	}
	return true
}

func (state *State) startSFTPArchive(session *Session, view *sftpView, directory, source, target, label string, plan sftpArchiveCommand, compress bool) {
	state.closeSFTPDialog(view)
	view.busy, view.extracting = true, true
	view.operation = sftpclient.OperationList
	view.errorText, view.refreshStatus = "", ""
	view.status = fmt.Sprintf(state.messages.Tools.ExtractRunningFmt, label)
	if compress {
		view.status = fmt.Sprintf(state.messages.Tools.CompressRunningFmt, label)
	}
	view.archiveSequence++
	sequence, connection := view.archiveSequence, view.fileConnection(session)
	results, notify := make(chan archiveResult, 1), state.notifyForView(session, view)
	view.archiveResults = results
	ctx, cancel := context.WithTimeout(context.Background(), extractTimeout)
	view.cancelExtract = cancel
	go func() {
		defer cancel()
		output, err := runArchiveCommand(ctx, connection, plan)
		results <- archiveResult{sequence: sequence, directory: directory, source: source, label: label, target: target, compress: compress, output: output, err: err}
		notify()
	}()
}

// commandInputRunner is a connection that can carry a command's input.
type commandInputRunner interface {
	RunCommandInput(context.Context, string, []byte, int) ([]byte, error)
}

// runArchiveCommand runs the archive command. A member list travels on the
// command's standard input when the connection can carry one; otherwise the
// list is already part of the command.
func runArchiveCommand(ctx context.Context, connection Connection, plan sftpArchiveCommand) ([]byte, error) {
	if len(plan.input) > 0 {
		if runner, ok := connection.(commandInputRunner); ok {
			return runner.RunCommandInput(ctx, plan.command, plan.input, maxExtractOutput)
		}
	}
	return connection.RunCommand(ctx, plan.command, maxExtractOutput)
}

func (state *State) finishSFTPArchive(sessionID uint32, view *sftpView, sequence uint64, directory, source, label, target string, compress bool, output []byte, err error) {
	session, ok := state.sftpSession(view)
	if !ok || session.ID != sessionID || session.files != view || !view.extracting || view.archiveSequence != sequence {
		return
	}
	m := state.messages.Tools
	view.extracting, view.busy, view.cancelExtract = false, false, nil
	view.errorText = ""
	// A multi-item compression has no single source path; name the selection
	// instead of inventing a path from the first item.
	location := path.Join(directory, source)
	if label != "" && label != source {
		location = label
	}
	if err != nil {
		view.setItemCountStatus(state.messages.SFTPItemsFmt, len(view.active().rows))
		title, format := m.ExtractFailedTitle, m.ExtractFailedFmt
		if compress {
			title, format = m.CompressFailedTitle, m.CompressFailedFmt
		}
		if errors.Is(err, context.Canceled) {
			state.fileOpenNotice(view.detached, state.messages.SFTPCanceled, fmt.Sprintf(m.ArchiveCanceledFmt, location), components.ToastInfo)
			return
		}
		reason := strings.TrimSpace(string(output))
		switch {
		case compress && archiveToolRejectsOptions(reason):
			// An archive tool that does not know the options this command
			// needs (an old Info-ZIP, say) never starts the archive. Name what
			// it needs and offer the other format instead of its raw refusal.
			tool, alternative := "tar", ".zip"
			if strings.HasSuffix(strings.ToLower(target), ".zip") {
				tool, alternative = "zip", ".tar.gz"
			}
			reason = fmt.Sprintf(m.ArchiveToolCapabilityFmt, tool, alternative)
		case strings.Contains(reason, archiveMissingTool):
			_, tool, _ := strings.Cut(reason, archiveMissingTool)
			tool, _, _ = strings.Cut(tool, "\n")
			reason = fmt.Sprintf(m.ArchiveToolMissingFmt, strings.TrimSpace(tool))
		case strings.Contains(reason, archiveExists):
			reason = fmt.Sprintf(m.ArchiveDestinationExistsFmt, path.Join(directory, target))
		case reason == "":
			reason = err.Error()
		}
		state.fileOpenPathReason(view.detached, title, format, location, firstLines(reason, 3), components.ToastError)
		return
	}
	view.forgetListings()
	view.refreshStatus = fmt.Sprintf(m.ExtractDoneFmt, label, target)
	if compress {
		view.refreshStatus = fmt.Sprintf(m.CompressDoneFmt, label, target)
	}
	if view.path == directory {
		state.listSFTP(view, directory)
	} else {
		view.status = view.refreshStatus
		view.refreshStatus = ""
	}
}
