// Modified for pshell in 2026 under the Apache License, Version 2.0.

package workbench

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestDockerProxyCommandInstallsBeforeItCleansAndRestarts(t *testing.T) {
	command := localProxyDockerConfigCommand(7897)
	for _, want := range []string{
		"pshell-proxy.conf.tmp",
		"mv /etc/systemd/system/docker.service.d/pshell-proxy.conf.tmp /etc/systemd/system/docker.service.d/pshell-proxy.conf",
		"rm -f /etc/systemd/system/docker.service.d/motty-proxy.conf",
		"HTTP_PROXY=http://127.0.0.1:7897",
		"HTTPS_PROXY=http://127.0.0.1:7897",
	} {
		if !strings.Contains(command, want) {
			t.Fatalf("config command lacks %q:\n%s", want, command)
		}
	}
	write := strings.Index(command, "pshell-proxy.conf.tmp")
	install := strings.Index(command, "mv /etc/systemd/system/docker.service.d/pshell-proxy.conf.tmp")
	clean := strings.Index(command, "rm -f /etc/systemd/system/docker.service.d/motty-proxy.conf")
	restart := strings.Index(command, "systemctl restart docker")
	if write < 0 || install < 0 || clean < 0 || restart < 0 || !(write < install && install < clean && clean < restart) {
		t.Fatalf("order write=%d install=%d clean=%d restart=%d:\n%s", write, install, clean, restart, command)
	}

	restore := localProxyDockerRestoreCommand()
	for _, want := range []string{
		"rm -f /etc/systemd/system/docker.service.d/pshell-proxy.conf.tmp",
		"rm -f /etc/systemd/system/docker.service.d/motty-proxy.conf",
		"rm -f /etc/systemd/system/docker.service.d/pshell-proxy.conf",
	} {
		if !strings.Contains(restore, want) {
			t.Fatalf("restore command lacks %q:\n%s", want, restore)
		}
	}
	if localProxyDockerConfigCommand(0) != "" {
		t.Fatal("port 0 produced a config command")
	}
}

// TestDockerProxyCommandLeavesTheInstalledDropInIntact runs the command the user
// copies with a sudo stand-in, so a partial write is exercised rather than only
// its text.
func TestDockerProxyCommandLeavesTheInstalledDropInIntact(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the copied command is a POSIX shell script, which a Windows test cannot run")
	}
	shell, err := exec.LookPath("sh")
	if err != nil {
		t.Skip("sh is unavailable")
	}
	root := t.TempDir()
	bin := filepath.Join(root, "bin")
	if err := os.Mkdir(bin, 0o755); err != nil {
		t.Fatal(err)
	}
	operations := filepath.Join(root, "operations.log")
	sudo := `#!/bin/sh
command_name=$1
shift
printf '%s\n' "$command_name" >>"$PSHELL_STUB_OPERATIONS"
mapped() { printf '%s/%s' "$PSHELL_STUB_ROOT" "${1##*/}"; }
case "$command_name" in
mkdir)
	exit 0
	;;
tee)
	destination=$(mapped "$1")
	if [ "${PSHELL_STUB_PARTIAL_WRITE:-0}" = 1 ]; then
		content=$(cat)
		printf '%s\n' "$content" | head -n 1 >"$destination"
		exit 1
	fi
	cat >"$destination"
	;;
mv)
	source=$(mapped "$1")
	target=$(mapped "$2")
	mv "$source" "$target"
	;;
rm)
	for argument in "$@"; do
		case "$argument" in
		-*) ;;
		*) rm -f "$(mapped "$argument")" ;;
		esac
	done
	;;
systemctl)
	;;
*)
	exit 1
	;;
esac
`
	if err := os.WriteFile(filepath.Join(bin, "sudo"), []byte(sudo), 0o755); err != nil {
		t.Fatal(err)
	}
	environment := func(partialWrite bool) []string {
		extra := map[string]string{
			"PATH":                      bin + string(os.PathListSeparator) + os.Getenv("PATH"),
			"PSHELL_STUB_OPERATIONS":    operations,
			"PSHELL_STUB_ROOT":          root,
			"PSHELL_STUB_PARTIAL_WRITE": "0",
		}
		if partialWrite {
			extra["PSHELL_STUB_PARTIAL_WRITE"] = "1"
		}
		env := make([]string, 0, len(os.Environ())+len(extra))
		for _, entry := range os.Environ() {
			key, _, _ := strings.Cut(entry, "=")
			if _, replaced := extra[key]; replaced {
				continue
			}
			env = append(env, entry)
		}
		for key, value := range extra {
			env = append(env, key+"="+value)
		}
		return env
	}
	installed := filepath.Join(root, "pshell-proxy.conf")
	legacy := filepath.Join(root, "motty-proxy.conf")
	temporary := filepath.Join(root, "pshell-proxy.conf.tmp")
	reset := func(t *testing.T) {
		t.Helper()
		for _, path := range []string{operations, temporary} {
			if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
				t.Fatal(err)
			}
		}
		if err := os.WriteFile(installed, []byte("previous\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(legacy, []byte("legacy\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	run := func(t *testing.T, partialWrite bool) (string, error) {
		t.Helper()
		command := exec.Command(shell, "-c", localProxyDockerConfigCommand(7897))
		command.Env = environment(partialWrite)
		output, err := command.CombinedOutput()
		recorded, readErr := os.ReadFile(operations)
		if readErr != nil {
			t.Fatalf("the command ran without a sudo stand-in: %v\n%s", readErr, output)
		}
		return string(recorded), err
	}

	t.Run("successful install", func(t *testing.T) {
		reset(t)
		recorded, err := run(t, false)
		if err != nil {
			t.Fatalf("the command failed: %v\n%s", err, recorded)
		}
		content, err := os.ReadFile(installed)
		if err != nil {
			t.Fatalf("the drop-in was not installed: %v", err)
		}
		if !strings.Contains(string(content), "HTTP_PROXY=http://127.0.0.1:7897") ||
			!strings.Contains(string(content), "HTTPS_PROXY=http://127.0.0.1:7897") {
			t.Fatalf("the installed drop-in lacks the proxy environment:\n%s", content)
		}
		if _, err := os.Stat(legacy); !os.IsNotExist(err) {
			t.Fatalf("the legacy drop-in remains: %v", err)
		}
		if _, err := os.Stat(temporary); !os.IsNotExist(err) {
			t.Fatalf("the temporary file remains: %v", err)
		}
		teeAt := strings.Index(recorded, "tee")
		installAt := strings.Index(recorded, "mv")
		cleanAt := strings.Index(recorded, "rm")
		if teeAt < 0 || installAt < 0 || cleanAt < 0 || !(teeAt < installAt && installAt < cleanAt) {
			t.Fatalf("operations out of order:\n%s", recorded)
		}
		if strings.Count(recorded, "systemctl") != 2 {
			t.Fatalf("Docker was not reloaded and restarted once:\n%s", recorded)
		}
		if strings.Index(recorded, "systemctl") < cleanAt {
			t.Fatalf("Docker was restarted before the legacy drop-in was removed:\n%s", recorded)
		}
	})

	t.Run("a partial write keeps the installed drop-in", func(t *testing.T) {
		reset(t)
		recorded, err := run(t, true)
		if err == nil {
			t.Fatalf("a failed write returned success:\n%s", recorded)
		}
		content, err := os.ReadFile(installed)
		if err != nil {
			t.Fatal(err)
		}
		if string(content) != "previous\n" {
			t.Fatalf("a failed write damaged the installed drop-in: %q", content)
		}
		if _, err := os.Stat(legacy); err != nil {
			t.Fatalf("a failed write removed the legacy drop-in: %v", err)
		}
		if _, err := os.Stat(temporary); !os.IsNotExist(err) {
			t.Fatalf("a failed write left the temporary file: %v", err)
		}
		if strings.Contains(recorded, "mv") || strings.Contains(recorded, "systemctl") {
			t.Fatalf("a failed write installed the file or restarted Docker:\n%s", recorded)
		}
	})
}
