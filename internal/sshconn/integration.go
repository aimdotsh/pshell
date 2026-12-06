// Modified for pshell in 2026 under the Apache License, Version 2.0.

package sshconn

import (
	"context"
	"errors"
	"path"
	"strings"

	"pshell/internal/shellkind"
)

const shellIntegrationProbe = `printf '\036pshell-shell:%s\037\n' "$SHELL"`

// shellProbe asks the login shell what it is: its path for the integration
// script, and the family for callers that type commands into it. It runs on a
// command session opened after the interactive shell, never before it.
const shellProbe = shellIntegrationProbe + `
echo "pshell-shell:$PSVersionTable$FISH_VERSION"`

// ProbeShell learns the server's login shell over a command session. It must be
// called only after the interactive shell session is open: on the first session
// of a connection it would consume the login message (ADR 0025). A gateway whose
// banner does not name a full server is not asked at all, and a refusal is
// reported to the connection the way every optional probe is.
func (conn *Conn) ProbeShell(ctx context.Context) (path string, kind shellkind.Kind) {
	if conn.config.InteractiveOnly || !standardImplementation(conn.Status().ServerVersion) {
		return "", shellkind.Unknown
	}
	probes := conn.probeState()
	probes.begin()
	data, err := conn.RunCommand(ctx, shellProbe, 4096)
	probes.end(probeFailure(ctx, conn.ctx, err))
	if err != nil {
		return "", shellkind.Unknown
	}
	kind = shellkind.ParseProbe(string(data))
	_, value, ok := strings.Cut(string(data), "\x1epshell-shell:")
	if !ok {
		return "", kind
	}
	shell, _, ok := strings.Cut(value, "\x1f")
	if !ok {
		return "", kind
	}
	return shell, kind
}

// IntegrationArgs is how a shell of this machine starts with directory and
// prompt reporting: run them with sh. The result is nil for a shell that is not
// a recognized absolute Bash or Zsh path, which then starts as itself.
func IntegrationArgs(shell, token string) []string {
	script := integrationScript(shell, token)
	if script == "" {
		return nil
	}
	return []string{"-c", script, "sh", shell}
}

// IntegrationReadyMarker ends an injected integration script. It is a private
// OSC string: the terminal drops it while the script's echo is hidden, and
// nothing else interprets it.
func IntegrationReadyMarker(token string) []byte {
	return []byte("\x1b]7777;pshell-ready;" + token + "\x07")
}

// integrationSuffix binds an OSC 133 report to the shell this connection
// started. The terminal parser accepts a report only with this suffix.
const integrationSuffix = ";pshell="

// IntegrationCommandStartMarker reports the start of a command line, as the
// injected Bash and Zsh integration scripts print it. The token binds the
// report to the shell this connection started, so a program cannot fake it.
func IntegrationCommandStartMarker(token string) []byte {
	return []byte("\x1b]133;C" + integrationSuffix + token + "\x07")
}

// UploadIntegration writes the shell integration to a private temporary file
// on the server and returns the short line that activates it in the running
// shell. The file goes over a command session, not the pty: a terminal's
// canonical input buffer is a few kilobytes, and a script typed into it would
// be truncated. The activation line is small enough for the pty and is history
// guarded:
//
//   - Bash turns history off before sourcing the file, restores it afterwards
//     and removes the one line Bash recorded before the guard ran.
//   - Zsh pushes an anonymous history list and pops it after the file.
//
// The file starts the shell in directory when it names an existing absolute
// path, and removes itself in the activation line.
func (conn *Conn) UploadIntegration(ctx context.Context, shellPath, token, directory string) (string, error) {
	name := path.Base(shellPath)
	if !validIntegrationToken(token) || (name != "bash" && name != "zsh") {
		return "", errors.New("sshconn: shell does not support integration")
	}
	start := ""
	if validStartDirectory(directory) {
		start = "cd -- " + shellQuote(directory) + " 2>/dev/null\n"
	}
	var body string
	if name == "bash" {
		body = "_pshell_runtime=$(mktemp -d \"${TMPDIR:-/tmp}/pshell-inject.XXXXXXXX\") || _pshell_runtime=\n" +
			start + bashHooks(directoryReportFunction, false) + "\n" + firstPromptEraseBash + "\n"
	} else {
		body = start + zshIntegration(directoryReportFunction) + "\n" + firstPromptEraseZsh + "\n"
	}
	body = strings.ReplaceAll(body, "__PSHELL_INPUT_TOKEN__", token)
	body = strings.ReplaceAll(body, "__PSHELL_SUFFIX__", integrationSuffix+token)
	// One command: create a private directory, print its path, and write the
	// script from stdin. The path is the only output.
	upload := `d=$(mktemp -d "${TMPDIR:-/tmp}/pshell-shell.XXXXXXXX") || exit 1; chmod 700 "$d"; printf '%s\n' "$d"; umask 077; cat > "$d/init"`
	probes := conn.probeState()
	probes.begin()
	output, err := conn.RunCommandInput(ctx, upload, []byte(body), 4096)
	probes.end(probeFailure(ctx, conn.ctx, err))
	if err != nil {
		return "", err
	}
	dir := strings.TrimSpace(string(output))
	if !validStartDirectory(dir) {
		return "", errors.New("sshconn: integration upload returned no directory")
	}
	return integrationActivation(name, token, dir+"/init", dir), nil
}

// integrationEchoTag starts the activation line, after its leading space. The
// terminal matches it when the line's echo arrives only after its hidden window
// has closed (a link that delivered the line past the window's deadline), so
// the echo is still recognized as ours and not shown.
const integrationEchoTag = ": pshell-"

// IntegrationEchoTag identifies the activation line's echo: the same token
// binds it to this shell, as the ready marker does. A shell echoes the tag as
// ordinary text, so it survives whatever the line editor draws around it.
func IntegrationEchoTag(token string) []byte { return []byte(integrationEchoTag + token) }

// integrationActivation is the short, history-guarded line written into the
// running shell. The ready marker is on the last line that is still under the
// history guard, so restoring history can never record it.
func integrationActivation(name, token, file, dir string) string {
	ready := "printf '\\033]7777;pshell-ready;" + token + "\\007'"
	// One line, read while history is off: sourcing, cleanup, dropping the one
	// guard line the shell recorded, restoring the user's history, and the ready
	// marker. Bash may prompt between physical lines, so keeping the install on
	// one line leaves at most one prompt before the marker.
	install := ". " + shellQuote(file) + "; rm -rf -- " + shellQuote(dir)
	// The tag is a no-op command whose only purpose is the echo above; it runs
	// before the history guard, under the same first line.
	tag := integrationEchoTag + token + "; "
	switch name {
	case "bash":
		// The first line turns history off; the shell records it before it
		// runs. The last entry is deleted only when it is that line, so a shell
		// that never recorded it (HISTCONTROL=ignorespace) keeps its history.
		prune := `_pshell_hist=$(HISTTIMEFORMAT= history 1); case $_pshell_hist in *"_pshell_hist_on="*) history -d "$(printf '%s\n' "$_pshell_hist" | awk '{print $1}')" 2>/dev/null ;; esac; set -o history; unset _pshell_hist`
		return " " + tag + "_pshell_hist_on=; if [[ -o history ]]; then _pshell_hist_on=1; set +o history; fi\n" +
			install + "; if [[ -n ${_pshell_hist_on-} ]]; then " + prune + "; fi; unset _pshell_hist_on; " + ready + "\n"
	case "zsh":
		// The leading space lets a shell with HIST_IGNORE_SPACE keep the one
		// line it records out of its history; Zsh offers no entry deletion.
		return " " + tag + "fc -p 2>/dev/null\n" + install + "; [[ -n ${ZSH_VERSION-} ]] && " + ready + "; fc -P 2>/dev/null\n"
	}
	return ""
}

// Only recognized Unix shells opt into the startup shim. The probe and shim
// never write commands to an already running interactive program.
func integrationCommand(shell string, tokens ...string) string {
	return integrationCommandIn(shell, "", tokens...)
}

// integrationCommandIn is integrationCommand for a shell that starts in
// directory. The path is the script's second argument, quoted like the shell's,
// never part of the script: it cannot be taken for code. A directory that is not
// absolute or holds control characters, or one the server no longer has, leaves
// the shell where it starts anyway.
func integrationCommandIn(shell, directory string, tokens ...string) string {
	script := integrationScript(shell, tokens...)
	if script == "" {
		return ""
	}
	command := "sh -c " + shellQuote(script) + " sh " + shellQuote(shell)
	if validStartDirectory(directory) {
		command += " " + shellQuote(directory)
	}
	return command
}

func shellQuote(value string) string { return "'" + strings.ReplaceAll(value, "'", "'\\''") + "'" }

func validStartDirectory(directory string) bool {
	return strings.HasPrefix(directory, "/") && len(directory) <= 4096 &&
		strings.IndexFunc(directory, func(r rune) bool { return r < 0x20 || r == 0x7f }) < 0
}

// integrationScript is the sh program that starts shell, taken as its first
// argument, with reporting; empty when the shell or token is not accepted.
func integrationScript(shell string, tokens ...string) string {
	return integrationScriptWith(shell, false, tokens...)
}

// integrationScriptWith is integrationScript, optionally taking the DEBUG-trap
// path for command-start reports that only Bash before 4.4 needs, so that it can
// be tested on a current Bash.
func integrationScriptWith(shell string, forceTrap bool, tokens ...string) string {
	suffix := ""
	if len(tokens) > 0 && tokens[0] != "" {
		if !validIntegrationToken(tokens[0]) {
			return ""
		}
		suffix = integrationSuffix + tokens[0]
	}
	if !strings.HasPrefix(shell, "/") || strings.IndexFunc(shell, func(r rune) bool { return r < 0x20 || r == 0x7f }) >= 0 {
		return ""
	}
	name := path.Base(shell)
	if name != "bash" && name != "zsh" {
		return ""
	}
	return startScript(name, directoryReportFunction, suffix, forceTrap)
}

func validIntegrationToken(token string) bool {
	return len(token) <= 128 && strings.IndexFunc(token, func(r rune) bool {
		return !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '-' || r == '_')
	}) < 0
}

// startScript starts the shell in $1 ("bash" or "zsh") with a private startup
// that sources the user's own files and then reports through report.
func startScript(name, report, suffix string, forceTrap bool) string {
	script := `if [ -n "${2-}" ]; then cd -- "$2" 2>/dev/null; fi
_pshell_umask=$(umask)
umask 077
_pshell_dir=$(mktemp -d "${TMPDIR:-/tmp}/pshell-shell.XXXXXXXX") || { umask "$_pshell_umask"; exec "$1" -l; }
trap 'rm -rf -- "$_pshell_dir"' 0
trap 'exit 129' HUP
trap 'exit 143' TERM
`
	if name == "bash" {
		script += "cat > \"$_pshell_dir/bashrc\" <<'PSHELL_BASH'\n" + bashIntegration(report, forceTrap) + "\nPSHELL_BASH\n" +
			`umask "$_pshell_umask"
PSHELL_SHELL_DIR=$_pshell_dir "$1" --rcfile "$_pshell_dir/bashrc" -i
`
	} else {
		script += `cat > "$_pshell_dir/.zshenv" <<'PSHELL_ENV'
_pshell_runtime=$ZDOTDIR
_pshell_user_zdotdir=$PSHELL_USER_ZDOTDIR
_pshell_user_zdotdir_set=$PSHELL_USER_ZDOTDIR_SET
unset PSHELL_USER_ZDOTDIR PSHELL_USER_ZDOTDIR_SET
ZDOTDIR=$_pshell_user_zdotdir
[[ -r "$ZDOTDIR/.zshenv" ]] && source "$ZDOTDIR/.zshenv"
_pshell_user_zdotdir=${ZDOTDIR-$HOME}
ZDOTDIR=$_pshell_runtime
PSHELL_ENV
for _pshell_file in .zprofile .zshrc .zlogin; do
cat > "$_pshell_dir/$_pshell_file" <<'PSHELL_START'
ZDOTDIR=$_pshell_user_zdotdir
# /etc/zshrc can derive HISTFILE from the private ZDOTDIR. Repair that default
# before the user's startup files choose their own history path.
if [[ ${HISTFILE-} == "$_pshell_runtime/.zsh_history" ]]; then
    HISTFILE=$ZDOTDIR/.zsh_history
fi
PSHELL_START
printf '[[ -r "$ZDOTDIR/%s" ]] && source "$ZDOTDIR/%s"\n' "$_pshell_file" "$_pshell_file" >> "$_pshell_dir/$_pshell_file"
if [ "$_pshell_file" != .zlogin ]; then
cat >> "$_pshell_dir/$_pshell_file" <<'PSHELL_NEXT'
_pshell_user_zdotdir=${ZDOTDIR-$HOME}
ZDOTDIR=$_pshell_runtime
PSHELL_NEXT
fi
done
cat >> "$_pshell_dir/.zlogin" <<'PSHELL_ZSH'
` + zshIntegration(report) + `
` + firstPromptSPOffZsh + `
if [[ -z $_pshell_user_zdotdir_set && $ZDOTDIR == $HOME ]]; then unset ZDOTDIR; fi
rm -rf -- "$_pshell_runtime"
unset _pshell_runtime _pshell_user_zdotdir _pshell_user_zdotdir_set
PSHELL_ZSH
umask "$_pshell_umask"
PSHELL_USER_ZDOTDIR=${ZDOTDIR-$HOME} PSHELL_USER_ZDOTDIR_SET=${ZDOTDIR+x} ZDOTDIR=$_pshell_dir "$1" -l
`
	}
	script += "_pshell_status=$?\nexit \"$_pshell_status\"\n"
	script = strings.ReplaceAll(script, "__PSHELL_INPUT_TOKEN__", strings.TrimPrefix(suffix, integrationSuffix))
	return strings.ReplaceAll(script, "__PSHELL_SUFFIX__", suffix)
}

// WSLIntegrationScript is the sh program a WSL distribution runs to start its
// user's login shell with folder and prompt reporting. The folder it reports
// is the Windows path of the shell's folder, which wslpath makes of the Linux
// one, so a Windows program can open it: Windows Terminal's OSC 9;9, with the
// prompt markers bound to token. Before starting the shell it changes into the
// folder named by the environment variable startDirectory, a Linux path or a
// Windows one, when there is one and it exists. The result is empty for a
// token or variable name that is not accepted.
func WSLIntegrationScript(token, startDirectory string) string {
	if token == "" || !validIntegrationToken(token) || !validVariableName(startDirectory) {
		return ""
	}
	suffix := integrationSuffix + token
	return `_pshell_cd=${` + startDirectory + `-}
unset ` + startDirectory + `
if [ -n "$_pshell_cd" ]; then
    case $_pshell_cd in
        /*) ;;
        *) _pshell_cd=$(wslpath -u "$_pshell_cd" 2>/dev/null) ;;
    esac
    if [ -n "$_pshell_cd" ]; then cd -- "$_pshell_cd" 2>/dev/null; fi
fi
unset _pshell_cd
_pshell_shell=$(getent passwd "$(id -u)" 2>/dev/null | cut -d: -f7)
[ -x "$_pshell_shell" ] || _pshell_shell=${SHELL-}
[ -x "$_pshell_shell" ] || _pshell_shell=/bin/sh
set -- "$_pshell_shell"
case ${_pshell_shell##*/} in
bash)
` + startScript("bash", wslReportFunction, suffix, false) + `;;
zsh)
` + startScript("zsh", wslReportFunction, suffix, false) + `;;
*)
    exec "$_pshell_shell" -l
    ;;
esac
`
}

func validVariableName(name string) bool {
	if name == "" || len(name) > 64 {
		return false
	}
	for i := 0; i < len(name); i++ {
		c := name[i]
		if !(c >= 'A' && c <= 'Z' || c == '_' || i > 0 && c >= '0' && c <= '9') {
			return false
		}
	}
	return true
}

// wslReportFunction reports where the prompt is as a Windows path. wslpath is a
// process, so it runs only when the folder has changed. A path with a control
// character is not reported at all: it could end the report early and have the
// rest read as terminal output.
const wslReportFunction = `__pshell_report() {
    local _pshell_status=$?
    __pshell_input_report
    if [[ $PWD != "${_pshell_wsl_pwd-}" ]]; then
        _pshell_wsl_pwd=$PWD
        _pshell_wsl_dir=$(wslpath -w "$PWD" 2>/dev/null)
        case $_pshell_wsl_dir in
            *[[:cntrl:]]*) _pshell_wsl_dir= ;;
        esac
    fi
    if [[ ${_pshell_wsl_home_source-} != "$HOME" ]]; then
        _pshell_wsl_home_source=$HOME
        _pshell_wsl_home=$(wslpath -w "$HOME" 2>/dev/null)
    fi
    printf '\033]133;A__PSHELL_SUFFIX__\007'
    __pshell_home_report "${_pshell_wsl_home-}"
    if [[ -n ${_pshell_wsl_dir-} ]]; then
        printf '\033]9;9;%s\007' "$_pshell_wsl_dir"
    fi
    case $PS1 in
        *"$_pshell_prompt_marker") ;;
        *) PS1=$PS1$_pshell_prompt_marker ;;
    esac
    return "$_pshell_status"
}`

// Share the byte encoder between cwd and token-bound home metadata, including
// Windows paths produced by wslpath. Neither value is evaluated as shell code.
const homeReportFunction = `__pshell_encode_path() {
    local LC_ALL=C _pshell_char _pshell_hex _pshell_i
    for ((_pshell_i=0; _pshell_i<${#1}; _pshell_i++)); do
        _pshell_char=${1:_pshell_i:1}
        case $_pshell_char in
            [a-zA-Z0-9/._~-]) _pshell_path=$_pshell_path$_pshell_char ;;
            *) printf -v _pshell_hex '%%%02X' "'$_pshell_char"; _pshell_path=$_pshell_path%${_pshell_hex: -2} ;;
        esac
    done
}
__pshell_home_report() {
    [[ -n '__PSHELL_INPUT_TOKEN__' ]] || return 0
    local _pshell_path=
    __pshell_encode_path "$1"
    printf '\033]777;pshell-home;__PSHELL_INPUT_TOKEN__;%s\007' "$_pshell_path"
}
`

// firstPromptEraseBash and firstPromptEraseZsh arm the one-shot prefix the
// report function puts in front of the first prompt after injection. The
// terminal hides the activation line's echo, so the screen never saw the
// newline that ended that command line: without the prefix the redrawn prompt
// would land after the first one, and a terminal that erases the line itself
// would paint a frame with it empty (issue #960). The value is PS1 syntax, so
// it differs per shell; the report function applies it in the prompt's own
// write, which makes the replacement atomic, and drops it again before the
// next prompt.
//
// That drop cannot assume the prefix is still first in PS1: an activation
// (conda, virtualenv) between the two prompts prepends the environment name
// in front of it, and a front-only removal would never match, so the clear
// would stay in PS1 and wipe the environment name off every later prompt
// (issue #1121). The report function therefore removes the first occurrence
// anywhere in PS1.
//
// A virtualenv does more than move the clear: it snapshots PS1 and restores
// that snapshot on deactivate, so a copy of the clear can come back long after
// the first prompt. The injected clear is therefore tagged with an inert OSC
// sequence and dropped on every prompt, not just the one after injection. The
// tag keeps a sequence the user had of their own from being mistaken for the
// injected one.
//
// Zsh additionally has to keep PROMPT_SP off for that prompt. With it on, zsh
// marks the partial line the hidden activation line left by writing a row of
// spaces from the cursor; the cursor is still after the first prompt, so the
// spaces wrap and the redrawn prompt lands on the next row, leaving the old
// one behind. The option is put back before the prompt after it.
const (
	firstPromptEraseBash = `_pshell_first_prompt_erase='\[\e]7777;pshell-first-prompt\a\r\e[2K\]'; _pshell_first_prompt=1`
	firstPromptEraseZsh  = `_pshell_first_prompt_erase=$'%{\e]7777;pshell-first-prompt\a\r\033[2K%}'; _pshell_first_prompt=1; ` + firstPromptSPOffZsh
)

// firstPromptSPOffZsh keeps PROMPT_SP off for the next prompt only; the
// __pshell_prompt_sp precmd hook puts the user's setting back after it. A shell
// the integration starts itself prints that prompt on a fresh line, so the mark
// has nothing to protect, and it is not safe to print: it is a row of spaces
// sized by the width the shell started with, and a terminal that is narrower by
// the time they arrive (the pane is still being laid out) wraps them and leaves
// a stray reverse-video % above the prompt.
const firstPromptSPOffZsh = `_pshell_prompt_sp_was=; [[ -o prompt_sp ]] && _pshell_prompt_sp_was=1; unsetopt prompt_sp; _pshell_prompt_sp_hold=1`

// Encode bytes, not characters: file URI reserved characters and non-ASCII
// paths must round-trip through the terminal parser without shell evaluation.
const directoryReportFunction = `__pshell_report() {
    local _pshell_status=$?
    __pshell_input_report
    local _pshell_path=
    __pshell_encode_path "$PWD"
    printf '\033]133;A__PSHELL_SUFFIX__\007'
    __pshell_home_report "$HOME"
    printf '\033]7;file://%s%s\007' "${HOSTNAME:-${HOST:-}}" "$_pshell_path"
    if [[ -n ${_pshell_first_prompt-} ]]; then
        PS1=$_pshell_first_prompt_erase$PS1
        unset _pshell_first_prompt
    elif [[ -n ${_pshell_first_prompt_erase-} ]]; then
        PS1=${PS1/"$_pshell_first_prompt_erase"/}
    fi
    case $PS1 in
        *"$_pshell_prompt_marker") ;;
        *) PS1=$PS1$_pshell_prompt_marker ;;
    esac
    return "$_pshell_status"
}`

func bashIntegration(report string, forceTrap bool) string {
	return bashIntegrationHead + bashHooks(report, forceTrap)
}

// bashHooks is the part of the integration that installs the reporting into the
// current shell, without starting or sourcing anything. The startup wrapper
// puts it in a private rcfile; an SSH shell receives it by injection after it
// is already running (ADR 0025).
func bashHooks(report string, forceTrap bool) string {
	force := "0"
	if forceTrap {
		force = "1"
	}
	return inputEnvironmentFunction + homeReportFunction + commandFinishedFunction + report + strings.ReplaceAll(bashIntegrationTail, "__PSHELL_FORCE__", force)
}

const bashIntegrationHead = `_pshell_runtime=$PSHELL_SHELL_DIR
unset PSHELL_SHELL_DIR
# A login shell reads /etc/profile and the first of these login profiles, and
# ~/.bashrc only when that profile sources it. Sourcing ~/.bashrc here as well
# would run the user's interactive startup twice.
[[ -r /etc/profile ]] && source /etc/profile
for _pshell_profile in "$HOME/.bash_profile" "$HOME/.bash_login" "$HOME/.profile"; do
    if [[ -r $_pshell_profile ]]; then source "$_pshell_profile"; break; fi
done
`

// Run before user prompt hooks, which may replace the command's exit status.
// Return that status unchanged so the user's first hook still sees it.
const commandFinishedFunction = `__pshell_command_finished() {
    local _pshell_status=$?
    printf '\033]133;D;%s__PSHELL_SUFFIX__\007' "$_pshell_status"
    return "$_pshell_status"
}
`

const bashIntegrationTail = `
_pshell_prompt_marker='\[\e]133;B__PSHELL_SUFFIX__\a\]'
# An exported PROMPT_COMMAND survives su/sudo into a shell that has none of
# these functions. Gate each injected entry on a non-exported flag so an
# inherited value expands to nothing there (no "command not found", $? and the
# user's own entries untouched) while this shell expands it to the real hook.
_pshell_active=1
# set -a (allexport) exports every assignment, including this flag; with it
# exported, su's shell would inherit the gate switched on and the wrapped
# entries would run again. Keep it local whatever the profile asked for.
export -n _pshell_active
# A site audit hook can make PROMPT_COMMAND readonly, and assigning to it then
# fails whatever the profile asked for. The reports move into PS1's own command
# substitution, which Bash expands for every prompt: it runs in a subshell, so it
# can print the reports but keep no state between prompts. Command-start reports
# need that state on Bash before 4.4, so only the prompt and folder are reported
# there; PS0 still reports command starts where it exists.
_pshell_pc_flags=$(declare -p PROMPT_COMMAND 2>/dev/null)
_pshell_pc_flags=${_pshell_pc_flags#declare -}
_pshell_pc_flags=${_pshell_pc_flags%% *}
_pshell_ps1_flags=$(declare -p PS1 2>/dev/null)
_pshell_ps1_flags=${_pshell_ps1_flags#declare -}
_pshell_ps1_flags=${_pshell_ps1_flags%% *}
if [[ $_pshell_pc_flags == *r* ]]; then
    if [[ $_pshell_ps1_flags != *r* ]]; then
        shopt -s promptvars
        PS1='\[$(__pshell_command_finished; __pshell_report)\]'$PS1$_pshell_prompt_marker
    fi
else
    case $(declare -p PROMPT_COMMAND 2>/dev/null) in
        'declare -a '*) PROMPT_COMMAND=('${_pshell_active:+__pshell_command_finished}' "${PROMPT_COMMAND[@]}" '${_pshell_active:+__pshell_report}') ;;
        *) PROMPT_COMMAND='${_pshell_active:+__pshell_command_finished}'$'\n'${PROMPT_COMMAND:+$PROMPT_COMMAND$'\n'}'${_pshell_active:+__pshell_report}' ;;
    esac
fi
if (( __PSHELL_FORCE__ == 0 && (BASH_VERSINFO[0] > 4 || (BASH_VERSINFO[0] == 4 && BASH_VERSINFO[1] >= 4)) )); then
    PS0=$'\e]133;C__PSHELL_SUFFIX__\a'${PS0-}
    printf '\033]133;C__PSHELL_SUFFIX__\007'
elif [[ $_pshell_pc_flags != *r* ]]; then
    # No PS0 before Bash 4.4: report the start of a command line from a DEBUG
    # trap, which runs before every simple command. PROMPT_COMMAND ends by
    # arming it, and the first command after that reports once and disarms.
    # An empty Enter reruns PROMPT_COMMAND, whose first entry disarms again so
    # that its own commands never count. An array PROMPT_COMMAND (Bash 5.1+) is
    # not taken here; those versions have PS0.
    case $(declare -p PROMPT_COMMAND 2>/dev/null) in
        'declare -a '*) ;;
        *)
            __pshell_disarm() { local _pshell_status=$?; _pshell_armed=0; return "$_pshell_status"; }
            __pshell_arm() { _pshell_armed=1; }
            __pshell_debug() {
                [[ ${_pshell_armed-} == 1 && $BASH_COMMAND != *__pshell_disarm* && -z ${COMP_POINT-} ]] || return 0
                _pshell_armed=0
                printf '\033]133;C__PSHELL_SUFFIX__\007'
            }
            _pshell_armed=0
            PROMPT_COMMAND='${_pshell_active:+__pshell_disarm}'$'\n'${PROMPT_COMMAND:+$PROMPT_COMMAND$'\n'}'${_pshell_active:+__pshell_arm}'
            # Keep the user's own DEBUG trap and run it first, so that it sees
            # the same $?, $_ and BASH_COMMAND as without us. trap -p is read
            # through a file because a command substitution is a subshell.
            trap -p DEBUG > "$_pshell_runtime/debug-trap"
            _pshell_trap=$(<"$_pshell_runtime/debug-trap")
            __pshell_unquote() { eval "set -- ${1#trap -- }"; _pshell_trap=$1; }
            if [[ -n $_pshell_trap ]]; then
                __pshell_unquote "$_pshell_trap"
                trap -- "$_pshell_trap"$'\n''__pshell_debug' DEBUG
            else
                trap -- '__pshell_debug' DEBUG
            fi
            unset -f __pshell_unquote
            unset _pshell_trap
            printf '\033]133;C__PSHELL_SUFFIX__\007'
            ;;
    esac
fi
rm -rf -- "$_pshell_runtime"
unset _pshell_runtime _pshell_profile _pshell_pc_flags _pshell_ps1_flags`

func zshIntegration(report string) string {
	return inputEnvironmentFunction + homeReportFunction + commandFinishedFunction + report + zshIntegrationTail
}

const zshIntegrationTail = `
_pshell_prompt_marker=$'%{\e]133;B__PSHELL_SUFFIX__\a%}'
typeset -ga precmd_functions
if (( $+functions[precmd] )); then
    # Copy the hook with its function flags, under a name the wrapper can call:
    # assigning the body alone loses flags and changes the $0 a hook sees.
    functions -c precmd __pshell_user_precmd
    precmd() { __pshell_command_finished; __pshell_user_precmd; }
else
    precmd() { __pshell_command_finished; return 0; }
fi
precmd_functions+=(__pshell_report)
# The injection hides the activation line, so the first prompt is drawn with
# the cursor still after the first one. PROMPT_SP would mark that partial line
# with a full row of spaces, which wraps from there and leaves the old prompt
# on its own row, so it stays off for that one prompt and the user's setting
# comes back before the prompt after it.
__pshell_prompt_sp() {
    if [[ -n ${_pshell_prompt_sp_hold-} ]]; then
        unset _pshell_prompt_sp_hold
        _pshell_prompt_sp_restore=1
    elif [[ -n ${_pshell_prompt_sp_restore-} ]]; then
        unset _pshell_prompt_sp_restore
        [[ -n ${_pshell_prompt_sp_was-} ]] && setopt PROMPT_SP
        unset _pshell_prompt_sp_was
    fi
}
precmd_functions+=(__pshell_prompt_sp)
__pshell_command_start() { printf '\033]133;C__PSHELL_SUFFIX__\007'; }
typeset -ga preexec_functions
preexec_functions=(__pshell_command_start "${preexec_functions[@]}")
__pshell_command_start`
