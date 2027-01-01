package sshconfig

import (
	"os"
	"path/filepath"
	"testing"
)

func FuzzParseFile(f *testing.F) {
	path := filepath.Join(f.TempDir(), "config")
	f.Add([]byte("Host x\n HostName h\n ProxyJump u@jump:22\n IdentityFile ../../key\n"))
	f.Add([]byte("Host *\n Port 99999999999999\n Port 22\n"))
	f.Add([]byte("Host x\r\n User \"\xff"))
	f.Fuzz(func(t *testing.T, data []byte) {
		// Never let mutated Include directives read files outside the fixture.
		for _, line := range newDoc(path, data, true, 0600).lines {
			if name, _, _ := parseLine(line.text); name == "include" {
				return
			}
		}
		if err := os.WriteFile(path, data, 0600); err != nil {
			t.Fatal(err)
		}
		result, err := ParseFile(path)
		if err != nil && err.Error() == "" {
			t.Fatal("empty config error")
		}
		for _, host := range result.Hosts {
			if host.Alias == "" {
				t.Fatal("missing host alias")
			}
		}
	})
}
