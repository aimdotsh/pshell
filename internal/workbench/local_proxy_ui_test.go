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

func TestDockerProxyCommandsNameTheCurrentDropInAndCleanTheLegacyOne(t *testing.T) {
	config := localProxyDockerConfigCommand(7897)
	for _, want := range []string{
		"rm -f /etc/systemd/system/docker.service.d/motty-proxy.conf",
		"pshell-proxy.conf",
		"HTTP_PROXY=http://127.0.0.1:7897",
		"HTTPS_PROXY=http://127.0.0.1:7897",
	} {
		if !strings.Contains(config, want) {
			t.Fatalf("config command lacks %q:\n%s", want, config)
		}
	}
	if strings.Index(config, "motty-proxy.conf") < strings.Index(config, "pshell-proxy.conf") {
		t.Fatal("the legacy drop-in is removed before the new one is written")
	}
	if strings.Index(config, "systemctl restart") < strings.Index(config, "rm -f /etc/systemd/system/docker.service.d/motty-proxy.conf") {
		t.Fatal("Docker is restarted before the legacy drop-in is removed")
	}

	restore := localProxyDockerRestoreCommand()
	for _, want := range []string{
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

// TestDockerProxyCommandKeepsTheLegacyDropInWhenTheWriteFails runs the command
// the user copies with a sudo stand-in, so the ordering and the failed-write
// branch are exercised instead of only their text.
func TestDockerProxyCommandKeepsTheLegacyDropInWhenTheWriteFails(t *testing.T) {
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
	newFile := filepath.Join(root, "pshell-proxy.conf")
	oldFile := filepath.Join(root, "motty-proxy.conf")
	sudo := `#!/bin/sh
command_name=$1
shift
printf '%s\n' "$command_name" >>"$PSHELL_STUB_OPERATIONS"
case "$command_name" in
mkdir)
	exit 0
	;;
tee)
	if [ "${PSHELL_STUB_FAIL_TEE:-0}" = 1 ]; then
		cat >/dev/null
		exit 1
	fi
	cat >"$PSHELL_STUB_NEW_FILE"
	;;
rm)
	for argument in "$@"; do
		case "$argument" in
		-*) ;;
		*)
			name=${argument##*/}
			rm -f "$PSHELL_STUB_ROOT/$name"
			;;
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
	environment := func(failTee bool) []string {
		extra := map[string]string{
			"PATH":                   bin + string(os.PathListSeparator) + os.Getenv("PATH"),
			"PSHELL_STUB_OPERATIONS": operations,
			"PSHELL_STUB_NEW_FILE":   newFile,
			"PSHELL_STUB_ROOT":       root,
			"PSHELL_STUB_FAIL_TEE":   "0",
		}
		if failTee {
			extra["PSHELL_STUB_FAIL_TEE"] = "1"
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
	run := func(failTee bool) {
		t.Helper()
		if err := os.WriteFile(operations, nil, 0o600); err != nil {
			t.Fatal(err)
		}
		command := exec.Command(shell, "-c", localProxyDockerConfigCommand(7897))
		command.Env = environment(failTee)
		if output, err := command.CombinedOutput(); err != nil {
			t.Fatalf("running the proxy command: %v: %s", err, output)
		}
	}

	t.Run("successful write", func(t *testing.T) {
		if err := os.WriteFile(oldFile, []byte("legacy\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		run(false)
		written, err := os.ReadFile(newFile)
		if err != nil {
			t.Fatalf("the new drop-in was not written: %v", err)
		}
		if !strings.Contains(string(written), "HTTP_PROXY=http://127.0.0.1:7897") ||
			!strings.Contains(string(written), "HTTPS_PROXY=http://127.0.0.1:7897") {
			t.Fatalf("the new drop-in lacks the proxy environment:\n%s", written)
		}
		if _, err := os.Stat(oldFile); !os.IsNotExist(err) {
			t.Fatalf("the legacy drop-in remains after a successful write: %v", err)
		}
		recorded, err := os.ReadFile(operations)
		if err != nil {
			t.Fatal(err)
		}
		order := string(recorded)
		if strings.Index(order, "tee") > strings.Index(order, "rm") {
			t.Fatalf("the legacy drop-in was removed before the new one was written:\n%s", order)
		}
		if strings.Count(order, "systemctl") != 2 {
			t.Fatalf("Docker was not reloaded and restarted exactly once:\n%s", order)
		}
		if strings.Index(order, "systemctl") < strings.Index(order, "rm") {
			t.Fatalf("Docker was restarted before the legacy drop-in was removed:\n%s", order)
		}
	})

	t.Run("failed write", func(t *testing.T) {
		if err := os.Remove(newFile); err != nil && !os.IsNotExist(err) {
			t.Fatal(err)
		}
		if err := os.WriteFile(oldFile, []byte("legacy\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		run(true)
		if _, err := os.Stat(oldFile); err != nil {
			t.Fatalf("a failed write removed the legacy drop-in: %v", err)
		}
		if _, err := os.Stat(newFile); !os.IsNotExist(err) {
			t.Fatalf("a failed write still produced the new drop-in: %v", err)
		}
		recorded, err := os.ReadFile(operations)
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(string(recorded), "rm") || strings.Contains(string(recorded), "systemctl") {
			t.Fatalf("a failed write still cleaned up or restarted Docker:\n%s", recorded)
		}
	})
}
