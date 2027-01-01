package sessionimport

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestMRemoteNGImport(t *testing.T) {
	got, err := Parse(MRemoteNG, []string{filepath.Join("testdata", "confCons.xml")})
	if err != nil {
		t.Fatal(err)
	}
	want := []Entry{
		{Name: "Shell", Protocol: SSH, Host: "shell.example.test", Port: 2222, User: "ops", Group: "实验室/Linux", Notes: "A & B", Source: "confCons.xml"},
		{Name: "Desktop", Protocol: RDP, Host: "win.example.test", Port: 3389, User: "LAB\\tester", Group: "实验室", Notes: "Windows", Source: "confCons.xml"},
		{Name: "Screen", Protocol: VNC, Host: "screen.example.test", Port: 5900, Source: "confCons.xml"},
	}
	if !slices.Equal(got.Entries, want) || got.Skipped != 6 || !got.PasswordsOmitted || got.PlainSecrets != 0 || len(got.Warnings) != 0 {
		t.Fatal("unexpected connections, credentials or skip report")
	}
}

func TestMRemoteNGInvalidInput(t *testing.T) {
	for _, tc := range []struct{ name, xml, reason string }{
		{"empty", "", "invalid"},
		{"wrong root", "<Other/>", "invalid"},
		{"two roots", "<Connections/><Connections/>", "invalid"},
		{"broken", `<Connections><Node Type="Connection" Protocol="SSH2" Hostname="a"/><secret-marker></Connections>`, "invalid"},
		{"entity", `<!DOCTYPE Connections [<!ENTITY x SYSTEM "file:///secret-marker">]><Connections>&x;</Connections>`, "DOCTYPE"},
		{"encrypted", `<Connections FullFileEncryption="True">secret-marker</Connections>`, "encrypted"},
		{"deep", "<Connections>" + strings.Repeat("<x>", maxMRemoteDepth), "depth"},
		{"many", "<Connections>" + strings.Repeat("<x/>", maxMRemoteElements) + "</Connections>", "elements"},
		{"attribute", `<Connections Password="` + strings.Repeat("x", maxMRemoteToken) + `"/>`, "token"},
		{"large", strings.Repeat(" ", MaxFileSize+1), "too large"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "confCons.xml")
			if err := os.WriteFile(path, []byte(tc.xml), 0600); err != nil {
				t.Fatal(err)
			}
			got, err := ParseMRemoteNG(path)
			if err == nil || !strings.Contains(err.Error(), tc.reason) || strings.Contains(err.Error(), "secret-marker") || len(got.Entries) != 0 {
				t.Fatalf("expected sanitized %s error and no entries", tc.reason)
			}
		})
	}
}

func TestMRemoteNGNoConnections(t *testing.T) {
	path := filepath.Join(t.TempDir(), "confCons.xml")
	if err := os.WriteFile(path, []byte(`<Connections><Node Type="Container" Name="Empty"/></Connections>`), 0600); err != nil {
		t.Fatal(err)
	}
	got, err := ParseMRemoteNG(path)
	if err != nil || len(got.Entries) != 0 || got.Skipped != 0 {
		t.Fatalf("empty tree: %+v, %v", got, err)
	}
}
