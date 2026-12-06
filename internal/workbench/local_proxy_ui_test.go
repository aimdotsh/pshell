// Modified for pshell in 2026 under the Apache License, Version 2.0.

package workbench

import (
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
	if strings.Index(config, "motty-proxy.conf") > strings.Index(config, "pshell-proxy.conf") {
		t.Fatal("the legacy drop-in is removed after the new one is written")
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
