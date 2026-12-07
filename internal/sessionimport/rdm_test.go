package sessionimport

import (
	"strings"
	"testing"
)

// Fixed cipher text produced by RDM's own obfuscation for the fixtures below
// ("rdm-ssh-pass-471" and "rdm-rdp-pass-471"). Keeping them verbatim means the
// test fails if the key derivation or the cipher changes.
const (
	rdmSSHCipherFixture = "GH5qLF8zn8TY5BesREyzAZEdad42+ERn"
	rdmRDPCipherFixture = "ufWDIxu2RE0DCk2Z+mUi7c59DNt0JJz+"
)

func TestParseRDMReadsSSHShellRDPAndGroups(t *testing.T) {
	export := `{
		"Connections": [
			{"ConnectionType": 25, "Name": "Clients"},
			{"ConnectionType": "SSHShell", "Name": "Web", "Group": "Clients\\Acme",
			 "Terminal": {"Host": "web.example.test", "HostPort": 2222, "Username": "deploy", "SafePassword": "` + rdmSSHCipherFixture + `"}},
			{"ConnectionType": 1, "Name": "Windows", "Group": "Clients\\Acme", "Url": "win.example.test",
			 "RDP": {"UserName": "alice", "Domain": "CORP", "Port": 3390, "SafePassword": "` + rdmRDPCipherFixture + `"}},
			{"ConnectionType": 77, "Name": "Keyed", "Group": "Servers",
			 "Terminal": {"Host": "key.example.test", "Username": "root", "PrivateKeyFile": "C:\\keys\\id_rsa", "SafePassword": "not-a-login-password"}},
			{"ConnectionType": 2, "Name": "FTP", "Url": "ftp.example.test"},
			{"ConnectionType": "root", "Name": "Root"}
		]
	}`
	path := write(t, t.TempDir(), "rdm.json", []byte(export))
	result, err := ParseRDM(path)
	if err != nil {
		t.Fatal(err)
	}
	if result.Skipped != 1 {
		t.Fatalf("skipped = %d, want only the FTP entry", result.Skipped)
	}
	if result.Keys != 1 {
		t.Fatalf("keys = %d, want the key-configured SSH entry", result.Keys)
	}
	if result.PlainSecrets != 2 {
		t.Fatalf("plain secrets = %d, want SSH and RDP", result.PlainSecrets)
	}
	if len(result.Entries) != 3 {
		t.Fatalf("entries = %+v", result.Entries)
	}
	web := result.Entries[0]
	if web.Name != "Web" || web.Group != "Clients/Acme" || web.Protocol != SSH || web.Host != "web.example.test" ||
		web.Port != 2222 || web.User != "deploy" || web.Password != "rdm-ssh-pass-471" || web.Source != "rdm.json" {
		t.Fatalf("SSH entry = %+v", web)
	}
	windows := result.Entries[1]
	if windows.Name != "Windows" || windows.Group != "Clients/Acme" || windows.Protocol != RDP ||
		windows.Host != "win.example.test" || windows.Port != 3390 || windows.User != `CORP\alice` || windows.Password != "rdm-rdp-pass-471" {
		t.Fatalf("RDP entry = %+v", windows)
	}
	keyed := result.Entries[2]
	if keyed.Name != "Keyed" || keyed.Group != "Servers" || keyed.Password != "" {
		t.Fatalf("key-configured SSH entry leaked a password: %+v", keyed)
	}
}

func TestParseRDMAcceptsBareListAndDefaultsRDPPort(t *testing.T) {
	export := bom + `[
		{"ConnectionType": 1, "Name": "Desk", "Group": "Lab", "Url": "desk.example.test", "RDP": {"UserName": "admin"}},
		{"ConnectionType": 77, "Name": "Pi", "Group": "Lab", "Terminal": {"Host": "pi.local", "Username": "me", "SafePassword": "GH5qLF8zn8TY5BesREyzAZEdad42+ERn"}}
	]`
	path := write(t, t.TempDir(), "list.json", []byte(export))
	result, err := ParseRDM(path)
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Entries) != 2 {
		t.Fatalf("entries = %+v", result.Entries)
	}
	if desk := result.Entries[0]; desk.Protocol != RDP || desk.Port != 3389 || desk.Group != "Lab" || desk.User != "admin" || desk.Password != "" {
		t.Fatalf("RDP entry = %+v", desk)
	}
	if pi := result.Entries[1]; pi.Protocol != SSH || pi.Host != "pi.local" || pi.Group != "Lab" ||
		pi.Port != 0 || pi.Password != "rdm-ssh-pass-471" {
		t.Fatalf("SSH entry = %+v", pi)
	}
}

func TestParseRDMDropsUnreadablePasswordWithAWarning(t *testing.T) {
	export := `[{"ConnectionType": 77, "Name": "Legacy", "Terminal": {"Host": "legacy.example.test", "Username": "root", "SafePassword": "!!not-base64!!"}}]`
	result, err := ParseRDM(write(t, t.TempDir(), "legacy.json", []byte(export)))
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Entries) != 1 || result.Entries[0].Password != "" {
		t.Fatalf("entry = %+v", result.Entries)
	}
	if len(result.Warnings) != 1 || !strings.Contains(result.Warnings[0], "cannot be read") {
		t.Fatalf("warnings = %v", result.Warnings)
	}
}

func TestParseRDMRejectsFilesThatAreNotExports(t *testing.T) {
	dir := t.TempDir()
	for name, body := range map[string]string{
		"object.json": `{"Nope": []}`,
		"text.json":   "hello",
	} {
		if _, err := ParseRDM(write(t, dir, name, []byte(body))); err == nil {
			t.Fatalf("%s was accepted", name)
		}
	}
}

func TestParseRDMThroughParseWithOptions(t *testing.T) {
	export := `[{"ConnectionType": 77, "Name": "Pi", "Terminal": {"Host": "pi.local", "Username": "me"}}]`
	path := write(t, t.TempDir(), "pi.json", []byte(export))
	result, err := ParseWithOptions(RDM, []string{path}, ParseOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Entries) != 1 || result.Entries[0].Host != "pi.local" {
		t.Fatalf("result = %+v", result)
	}
}
