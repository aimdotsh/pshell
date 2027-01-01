package workbench

import (
	"bytes"
	"regexp"
	"strings"

	"pshell/internal/ai/agent"
	"pshell/internal/cmdhistory"
)

// Prompt integration embeds its session token in OSC 133 and 777.
var exportPromptToken = regexp.MustCompile("\x1b\\](?:133;[ABCD](?:;[0-9]+)?;pshell=|777;pshell-(?:input|home);|7777;pshell-ready;)([^;\x07\x1b\r\n]+)")

// Ignore formatting when checking a command, including colors inserted in
// the middle of an assignment. Mask the original bytes, never the live screen.
var exportCSI = regexp.MustCompile("\x1b\\[[0-?]*[ -/]*[@-~]")

// redactTerminalText keeps byte offsets so a cast can retain event timing
// even when the shell echoes one character per event.
func redactTerminalText(data []byte) {
	// Keep control sequences intact for playback without exporting the token.
	for _, m := range exportPromptToken.FindAllSubmatchIndex(data, -1) {
		maskTerminalBytes(data[m[2]:m[3]])
	}
	reply := false
	privateKey := false
	for len(data) > 0 {
		line, rest, _ := bytes.Cut(data, []byte{'\n'})
		data = rest
		if len(line) == 0 {
			continue
		}
		plain := string(line)
		if bytes.Contains(line, []byte("\x1b[")) {
			plain = exportCSI.ReplaceAllString(plain, "")
		}
		trimmed := strings.TrimSpace(plain)
		if strings.Contains(plain, "-----BEGIN ") && strings.Contains(plain, "PRIVATE KEY") {
			privateKey = true
		}
		delimiter := strings.LastIndexAny(plain, ":：>")
		prompt := delimiter >= 0 && cmdhistory.PasswordPrompt(plain[:delimiter])
		sensitive := reply || prompt || privateKey || cmdhistory.Secret(plain) || agent.Redact(plain) != plain
		if trimmed != "" {
			reply = prompt && (strings.HasSuffix(trimmed, ":") || strings.HasSuffix(trimmed, "：") || strings.HasSuffix(trimmed, ">"))
		}
		if strings.Contains(plain, "-----END ") && strings.Contains(plain, "PRIVATE KEY") {
			privateKey = false
		}
		if sensitive {
			maskTerminalBytes(line)
		}
	}
}

func maskTerminalBytes(line []byte) {
	for i, b := range line {
		if b != '\r' {
			line[i] = '*'
		}
	}
}

func exportTitle(title string) string {
	data := []byte(title)
	redactTerminalText(data)
	return string(data)
}
