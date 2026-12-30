package sessionimport

import (
	"archive/zip"
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func fuzzClient(f *testing.F, client Client, name, seed string) {
	dir := f.TempDir()
	if client == XPipe {
		for _, sub := range []string{"categories/a", "stores/a"} {
			if err := os.MkdirAll(filepath.Join(dir, sub), 0700); err != nil {
				f.Fatal(err)
			}
		}
	}
	for _, s := range []string{seed, seed[:len(seed)/2], "", "\xff\x00\xfe", "Host=../../a\nHost=" + strings.Repeat("x", 8192), "Port=999999999999999999999999", strings.Repeat("[", 512) + "0" + strings.Repeat("]", 512)} {
		f.Add([]byte(s))
	}
	f.Fuzz(func(t *testing.T, data []byte) {
		path := write(t, dir, name, data)
		switch client {
		case FinalShell:
			write(t, dir, "folder.json", data)
			path = dir
		case XPipe:
			write(t, dir, "stores/a/entry.json", data)
			write(t, dir, "categories/a/category.json", data)
			path = dir
		}
		result, err := Parse(client, []string{path})
		checkImport(t, client, result, err)
		if client == MobaXterm {
			result, err = ParseMobaXtermWithEncoding(path, MobaGB18030)
			checkImport(t, client, result, err)
		}
	})
}

func checkImport(t *testing.T, client Client, r Result, err error) {
	t.Helper()
	diagnostics := strings.Join(r.Warnings, "\n")
	if err != nil {
		if strings.TrimSpace(err.Error()) == "" {
			t.Fatal("empty import error")
		}
		diagnostics += "\n" + err.Error()
	}
	if len(r.Entries) > MaxEntries || len(r.Warnings) > 64 {
		t.Fatal("import limit exceeded")
	}
	for _, e := range r.Entries {
		if e.Host == "" || e.Port < 0 || e.Port > 65535 || strings.ContainsAny(e.Name+e.Host, "\x00\x1b\n") {
			t.Fatal("unsafe entry")
		}
		if e.Password != "" {
			switch client {
			case Tabby, Electerm, Netcatty, RDM:
				// These clients intentionally offer ephemeral candidates to the vault.
				if len(e.Password) >= 12 && strings.Contains(diagnostics, e.Password) {
					t.Fatal("password in diagnostic")
				}
			default:
				t.Fatal("unexpected password candidate")
			}
		}
	}
}

func FuzzPuTTY(f *testing.F) {
	f.Add([]byte("Windows Registry Editor Version 5.00\n\n[HKEY_CURRENT_USER\\Software\\SimonTatham\\PuTTY\\Sessions\\x]\n\"HostName\"=\"h\"\n"))
	fuzzClient(f, PuTTY, "session", "HostName=h\nProtocol=ssh\nPortNumber=22")
}

func FuzzXshell(f *testing.F) {
	f.Add(utf16le(xshellSession))
	fuzzClient(f, Xshell, "session.xsh", xshellSession)
}

func FuzzXshellArchive(f *testing.F) {
	var buf bytes.Buffer
	w := zip.NewWriter(&buf)
	for _, name := range []string{"a/b.xsh", "../../c.xsh"} {
		file, err := w.Create(name)
		if err != nil {
			f.Fatal(err)
		}
		if _, err = file.Write([]byte(xshellSession)); err != nil {
			f.Fatal(err)
		}
	}
	if err := w.Close(); err != nil {
		f.Fatal(err)
	}
	fuzzClient(f, Xshell, "export.xts", buf.String())
}

func FuzzMobaXterm(f *testing.F) {
	fuzzClient(f, MobaXterm, "m.ini", "[Bookmarks]\nA=#109#0%h%22%u%\n")
}

func FuzzWindTerm(f *testing.F) {
	fuzzClient(f, WindTerm, "sessions", `[{"session.label":"a","session.target":"h","session.port":22,"session.protocol":"SSH"}]`)
}

func FuzzElecterm(f *testing.F) {
	fuzzClient(f, Electerm, "a.json", `{"bookmarks":[{"id":"a","host":"h","password":"candidate-12345"}],"bookmarkGroups":[{"id":"g","title":"G","bookmarkIds":["a"],"bookmarkGroupIds":["g"]}]}`)
}

func FuzzNetcatty(f *testing.F) {
	fuzzClient(f, Netcatty, "a.csv", "Host,Username,Password\nh,u,candidate-12345\n")
}

func FuzzSecureCRT(f *testing.F) { fuzzClient(f, SecureCRT, "a.ini", secureCRTSession) }

func FuzzFinalShell(f *testing.F) {
	fuzzClient(f, FinalShell, "a_connect_config.json", `{"id":"a","host":"h","conection_type":1,"password":"ignored"}`)
}

func FuzzXPipe(f *testing.F) {
	fuzzClient(f, XPipe, "stores/a/store.json", `{"type":"ssh","host":"h","name":"a","port":22}`)
}

func FuzzWinSCP(f *testing.F) {
	fuzzClient(f, WinSCP, "WinSCP.ini", "[Sessions\\a]\nHostName=h\nPassword=ignored\n")
}

func FuzzTabby(f *testing.F) {
	data, err := os.ReadFile("testdata/tabby-vault.yaml")
	if err != nil {
		f.Fatal(err)
	}
	f.Add(data)
	fuzzClient(f, Tabby, "config.yaml", "profiles:\n- type: ssh\n  name: a\n  options: {host: h, password: candidate-12345}\n")
}

func FuzzRDM(f *testing.F) {
	fuzzClient(f, RDM, "a.json", `{"Connections":[{"ConnectionType":"SSHShell","Terminal":{"Host":"h","SafePassword":"`+rdmSSHCipherFixture+`"}}]}`)
}

func FuzzXterminal(f *testing.F) {
	path := xtermStore(f, filepath.Join(f.TempDir(), "local-store.db"), []struct{ key, payload string }{{"local-user-GeneralDatabaseLocalImp-ServerDatabaseLocalImp", `{"_id":"a","host":"h","password":"ignored"}`}})
	data, err := os.ReadFile(path)
	if err != nil {
		f.Fatal(err)
	}
	fuzzClient(f, Xterminal, "local-store.db", string(data))
}
