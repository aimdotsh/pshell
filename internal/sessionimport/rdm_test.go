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

// rdmSSHPlainFixture is the login password the SSH cipher fixture decodes to.
const rdmSSHPlainFixture = "rdm-ssh-pass-471"

func TestParseRDMSkipsEntriesWithUnusablePortsAndKeepsTheRest(t *testing.T) {
	export := `[
		{"ConnectionType": 77, "Name": "Bad Text", "Terminal": {"Host": "a.example.test", "HostPort": "22b", "Username": "ops"}},
		{"ConnectionType": 1, "Name": "Bad Negative", "Url": "b.example.test", "RDP": {"Port": -1}},
		{"ConnectionType": 77, "Name": "Bad Range", "Terminal": {"Host": "c.example.test", "HostPort": 70000}},
		{"ConnectionType": 1, "Name": "Default Desk", "Url": "desk.example.test"},
		{"ConnectionType": 77, "Name": "No Port", "Terminal": {"Host": "d.example.test", "Username": "ops"}}
	]`
	result, err := ParseRDM(write(t, t.TempDir(), "ports.json", []byte(export)))
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Entries) != 2 {
		t.Fatalf("entries = %+v", result.Entries)
	}
	if desk := result.Entries[0]; desk.Name != "Default Desk" || desk.Port != 3389 || desk.Protocol != RDP {
		t.Fatalf("RDP entry = %+v", desk)
	}
	if nop := result.Entries[1]; nop.Name != "No Port" || nop.Port != 0 || nop.Protocol != SSH {
		t.Fatalf("SSH entry = %+v", nop)
	}
	joined := strings.Join(result.Warnings, "\n")
	if len(result.Warnings) != 3 || !strings.Contains(joined, "not usable") {
		t.Fatalf("warnings = %v", result.Warnings)
	}
	for _, damaged := range []string{"22b", "-1", "70000"} {
		if strings.Contains(joined, damaged) {
			t.Fatalf("a warning echoes the damaged port %q: %v", damaged, result.Warnings)
		}
	}
}

func TestParseRDMKeepsUnreadablePasswordFieldsToTheirOwnEntries(t *testing.T) {
	export := `[
		{"ConnectionType": 77, "Name": "Broken SSH", "Terminal": {"Host": "a.example.test", "Username": "ops", "SafePassword": {"what": "not text"}}},
		{"ConnectionType": 1, "Name": "Broken RDP", "Url": "b.example.test", "RDP": {"UserName": "admin", "SafePassword": [1, 2]}},
		{"ConnectionType": 77, "Name": "Good SSH", "Terminal": {"Host": "c.example.test", "Username": "ops", "SafePassword": "` + rdmSSHCipherFixture + `"}}
	]`
	result, err := ParseRDM(write(t, t.TempDir(), "broken.json", []byte(export)))
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Entries) != 3 {
		t.Fatalf("entries = %+v", result.Entries)
	}
	byName := map[string]Entry{}
	for _, entry := range result.Entries {
		byName[entry.Name] = entry
	}
	if broken := byName["Broken SSH"]; broken.Host != "a.example.test" || broken.Password != "" {
		t.Fatalf("SSH entry = %+v", broken)
	}
	if broken := byName["Broken RDP"]; broken.Protocol != RDP || broken.User != "admin" || broken.Password != "" {
		t.Fatalf("RDP entry = %+v", broken)
	}
	if good := byName["Good SSH"]; good.Password != rdmSSHPlainFixture {
		t.Fatalf("SSH entry = %+v", good)
	}
	if result.PlainSecrets != 1 {
		t.Fatalf("plain secrets = %d", result.PlainSecrets)
	}
	joined := strings.Join(result.Warnings, "\n")
	if !strings.Contains(joined, "2 saved passwords") {
		t.Fatalf("warnings = %v", result.Warnings)
	}
	for _, leaked := range []string{"what", "not text", "1, 2"} {
		if strings.Contains(joined, leaked) {
			t.Fatalf("a warning echoes a damaged password field: %v", result.Warnings)
		}
	}
}

func TestParseRDMHonorsPrivateKeyType(t *testing.T) {
	export := `[
		{"ConnectionType": 77, "Name": "File Mode", "Terminal": {"Host": "a.example.test", "Username": "ops", "PrivateKeyType": 1, "PrivateKey": "C:\\keys\\id_rsa", "SafePassword": "` + rdmSSHCipherFixture + `"}},
		{"ConnectionType": 77, "Name": "Numeric NoKey", "Terminal": {"Host": "b.example.test", "Username": "ops", "PrivateKeyType": 0, "PrivateKey": "C:\\keys\\leftover", "SafePassword": "` + rdmSSHCipherFixture + `"}},
		{"ConnectionType": "SSHShell", "Name": "Named NoKey", "Terminal": {"Host": "c.example.test", "Username": "ops", "PrivateKeyType": "NoKey", "SafePassword": "` + rdmSSHCipherFixture + `"}},
		{"ConnectionType": 77, "Name": "Link Mode", "Terminal": {"Host": "d.example.test", "Username": "ops", "PrivateKeyType": 3, "SafePassword": "` + rdmSSHCipherFixture + `"}, "PrivateKeyConnectionID": "10a46b93-52fb-471e-82d9-00baea99df03"},
		{"ConnectionType": 77, "Name": "Data Mode", "Terminal": {"Host": "e.example.test", "Username": "ops", "PrivateKeyType": 2, "SafePassword": "` + rdmSSHCipherFixture + `"}},
		{"ConnectionType": 77, "Name": "Unknown Mode", "Terminal": {"Host": "f.example.test", "Username": "ops", "PrivateKeyType": 42, "SafePassword": "` + rdmSSHCipherFixture + `"}},
		{"ConnectionType": 77, "Name": "Unknown Name", "Terminal": {"Host": "g.example.test", "Username": "ops", "PrivateKeyType": "SomethingElse", "SafePassword": "` + rdmSSHCipherFixture + `"}}
	]`
	result, err := ParseRDM(write(t, t.TempDir(), "keys.json", []byte(export)))
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Entries) != 7 || result.Keys != 5 {
		t.Fatalf("entries %d keys %d warnings %v", len(result.Entries), result.Keys, result.Warnings)
	}
	byName := map[string]Entry{}
	for _, entry := range result.Entries {
		byName[entry.Name] = entry
	}
	for _, name := range []string{"File Mode", "Link Mode", "Data Mode", "Unknown Mode", "Unknown Name"} {
		if keyed := byName[name]; keyed.Password != "" {
			t.Fatalf("%s leaked a passphrase as a login password: %+v", name, keyed)
		}
	}
	for _, name := range []string{"Numeric NoKey", "Named NoKey"} {
		if plain := byName[name]; plain.Password != rdmSSHPlainFixture {
			t.Fatalf("%s lost its login password: %+v", name, plain)
		}
	}
}

// A session that still points at a private key entry on its own keeps no login
// password, and neither does an explicit NoKey contradicted by such a
// reference: both are unclear key configurations. Plain NoKey keeps its login
// password.
func TestParseRDMHonorsSessionKeyReferences(t *testing.T) {
	export := `[
		{"ConnectionType": 77, "Name": "Reference Only", "Terminal": {"Host": "a.example.test", "Username": "ops", "SafePassword": "` + rdmSSHCipherFixture + `"}, "PrivateKeyConnectionID": "10a46b93-52fb-471e-82d9-00baea99df03"},
		{"ConnectionType": 77, "Name": "NoKey With Reference", "Terminal": {"Host": "b.example.test", "Username": "ops", "PrivateKeyType": 0, "SafePassword": "` + rdmSSHCipherFixture + `"}, "PrivateKeyConnectionID": "10a46b93-52fb-471e-82d9-00baea99df03"},
		{"ConnectionType": "SSHShell", "Name": "Named NoKey With Reference", "Terminal": {"Host": "c.example.test", "Username": "ops", "PrivateKeyType": "NoKey", "SafePassword": "` + rdmSSHCipherFixture + `"}, "PrivateKeyConnectionID": "10a46b93-52fb-471e-82d9-00baea99df03"},
		{"ConnectionType": 77, "Name": "Plain NoKey", "Terminal": {"Host": "d.example.test", "Username": "ops", "PrivateKeyType": 0, "SafePassword": "` + rdmSSHCipherFixture + `"}}
	]`
	result, err := ParseRDM(write(t, t.TempDir(), "refs.json", []byte(export)))
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Entries) != 4 || result.Keys != 3 {
		t.Fatalf("entries %d keys %d", len(result.Entries), result.Keys)
	}
	byName := map[string]Entry{}
	for _, entry := range result.Entries {
		byName[entry.Name] = entry
	}
	for _, name := range []string{"Reference Only", "NoKey With Reference", "Named NoKey With Reference"} {
		if keyed := byName[name]; keyed.Password != "" {
			t.Fatalf("%s leaked a passphrase as a login password: %+v", name, keyed)
		}
	}
	if plain := byName["Plain NoKey"]; plain.Password != rdmSSHPlainFixture {
		t.Fatalf("Plain NoKey lost its login password: %+v", plain)
	}
}

// A damaged session-level reference costs only its own entry: the connection
// stays, its password is not offered, and the other entries and even entries of
// kinds that are skipped are untouched.
func TestParseRDMSeparatesMalformedSessionReferences(t *testing.T) {
	export := `[
		{"ConnectionType": 77, "Name": "Broken Reference", "Terminal": {"Host": "a.example.test", "Username": "ops", "SafePassword": "` + rdmSSHCipherFixture + `"}, "PrivateKeyConnectionID": {"entry": "key-1"}},
		{"ConnectionType": 77, "Name": "Broken Password", "Terminal": {"Host": "b.example.test", "Username": "ops", "SafePassword": {"no": "text"}}},
		{"ConnectionType": 77, "Name": "Good SSH", "Terminal": {"Host": "c.example.test", "Username": "ops", "SafePassword": "` + rdmSSHCipherFixture + `"}},
		{"ConnectionType": 2, "Name": "FTP", "Url": "ftp.example.test", "PrivateKeyConnectionID": [1]}
	]`
	result, err := ParseRDM(write(t, t.TempDir(), "badrefs.json", []byte(export)))
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Entries) != 3 || result.Skipped != 1 || result.Keys != 1 {
		t.Fatalf("entries %d skipped %d keys %d", len(result.Entries), result.Skipped, result.Keys)
	}
	byName := map[string]Entry{}
	for _, entry := range result.Entries {
		byName[entry.Name] = entry
	}
	if broken := byName["Broken Reference"]; broken.Host != "a.example.test" || broken.Password != "" {
		t.Fatalf("entry = %+v", broken)
	}
	if good := byName["Good SSH"]; good.Password != rdmSSHPlainFixture {
		t.Fatalf("entry = %+v", good)
	}
	joined := strings.Join(result.Warnings, "\n")
	for _, leaked := range []string{"key-1", "{", "[", "}"} {
		if strings.Contains(joined, leaked) {
			t.Fatalf("a warning echoes damaged field content: %v", result.Warnings)
		}
	}
}

// Only the default spellings the format allows stand for "no port named". An
// empty string, or the word null written as text, is a damaged port: its entry
// is left out with a sanitized warning instead of moving to the default
// endpoint, while a native null and a numeric string keep working.
func TestParseRDMDistinguishesNullAndInvalidStringPorts(t *testing.T) {
	export := `[
		{"ConnectionType": 1, "Name": "Blank Port", "Url": "a.example.test", "RDP": {"Port": ""}},
		{"ConnectionType": 1, "Name": "Word Port", "Url": "b.example.test", "RDP": {"Port": "null"}},
		{"ConnectionType": 1, "Name": "Native Null", "Url": "c.example.test", "RDP": {"Port": null}},
		{"ConnectionType": 1, "Name": "Text Number", "Url": "d.example.test", "RDP": {"Port": "3390"}}
	]`
	result, err := ParseRDM(write(t, t.TempDir(), "nullports.json", []byte(export)))
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Entries) != 2 {
		t.Fatalf("entries = %+v", result.Entries)
	}
	if native := result.Entries[0]; native.Name != "Native Null" || native.Port != 3389 {
		t.Fatalf("entry = %+v", native)
	}
	if text := result.Entries[1]; text.Name != "Text Number" || text.Port != 3390 {
		t.Fatalf("entry = %+v", text)
	}
	joined := strings.Join(result.Warnings, "\n")
	if len(result.Warnings) != 2 || strings.Count(joined, "not usable") != 2 {
		t.Fatalf("warnings = %v", result.Warnings)
	}
	for _, leaked := range []string{"3389", "3390", "blank", "word"} {
		if strings.Contains(joined, leaked) {
			t.Fatalf("a warning echoes or invents a port value: %v", result.Warnings)
		}
	}
}

// An explicit zero is not a port: only a missing field or a native JSON null
// stands for "the file named none". Both the number 0 and the string "0" are
// damaged, and cost only their own entry.
func TestParseRDMSkipsExplicitZeroPorts(t *testing.T) {
	export := `[
		{"ConnectionType": 77, "Name": "Zero Number", "Terminal": {"Host": "a.example.test", "HostPort": 0, "Username": "ops"}},
		{"ConnectionType": 1, "Name": "Zero Text", "Url": "b.example.test", "RDP": {"Port": "0"}},
		{"ConnectionType": 1, "Name": "Healthy Desk", "Url": "desk.example.test"},
		{"ConnectionType": 77, "Name": "Healthy SSH", "Terminal": {"Host": "c.example.test", "HostPort": 2222, "Username": "ops"}}
	]`
	result, err := ParseRDM(write(t, t.TempDir(), "zero.json", []byte(export)))
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Entries) != 2 {
		t.Fatalf("entries = %+v", result.Entries)
	}
	if desk := result.Entries[0]; desk.Name != "Healthy Desk" || desk.Protocol != RDP || desk.Port != 3389 {
		t.Fatalf("entry = %+v", desk)
	}
	if sshEntry := result.Entries[1]; sshEntry.Name != "Healthy SSH" || sshEntry.Protocol != SSH || sshEntry.Port != 2222 {
		t.Fatalf("entry = %+v", sshEntry)
	}
	joined := strings.Join(result.Warnings, "\n")
	if len(result.Warnings) != 2 || strings.Count(joined, "not usable") != 2 {
		t.Fatalf("warnings = %v", result.Warnings)
	}
	if strings.Contains(joined, "0") {
		t.Fatalf("a warning echoes the damaged port: %v", result.Warnings)
	}
}
