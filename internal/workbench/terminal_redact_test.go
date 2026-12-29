package workbench

import (
	"strings"
	"testing"
	"time"
)

func TestTerminalExportsRedactSplitEchoAndCredentials(t *testing.T) {
	text := "\x1b]133;A;pshell=markerValue\aecho ordinary\r\n" +
		"export TOKEN=envValue\r\n" +
		"curl -u user:curlValue example.org\r\n" +
		"https://user:urlValue@example.org\r\n" +
		"Authorization: Bearer headerValue\r\n" +
		"Password: promptValue\r\n" +
		"[sudo] password for me:\r\n" +
		"replyValue\r\n" +
		"export TO\x1b[31mKEN=colorValue\x1b[0m\r\n" +
		"pwd\r\n"
	session := Session{Title: "TOKEN=titleValue", term: newTerminal(24, 30)}
	session.term.screen.Write([]byte(text))
	rec := &session.term.recording
	rec.start(0)
	for i, b := range []byte(text) {
		rec.append(time.Duration(i)*time.Millisecond, terminalRecordingOutput, []byte{b})
	}
	rec.events = append(rec.events, terminalRecordingEvent{direction: terminalRecordingInput, data: []byte("hiddenValue")})
	cast := encodeAsciicast(rec, session.Title)
	file, err := decodeRecordingFile(cast)
	if err != nil {
		t.Fatal(err)
	}
	var output strings.Builder
	for _, event := range file.events {
		if event.direction != terminalRecordingOutput {
			t.Fatal("exported keystrokes")
		}
		output.Write(event.data)
	}
	for _, got := range []string{string(appendConnectionLog(nil, &session)), output.String()} {
		if strings.Contains(got, "Value") || !strings.Contains(got, "***") || !strings.Contains(got, "echo ordinary") || !strings.Contains(got, "pwd") {
			t.Fatalf("unexpected export %q", got)
		}
	}
	if strings.Contains(string(cast), "Value") {
		t.Fatal("secret in cast metadata or events")
	}
	if !strings.Contains(session.term.screen.Text(), "envValue") {
		t.Fatal("redaction modified the live terminal")
	}
}
