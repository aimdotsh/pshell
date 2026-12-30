package sessionimport

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestUniTermImport(t *testing.T) {
	r, err := Parse(UniTerm, []string{"testdata/uniterm.utm"})
	if err != nil {
		t.Fatal(err)
	}
	if len(r.Entries) != 7 || r.Skipped != 4 || !r.CredentialsOmitted || r.PlainSecrets != 0 || r.Keys != 0 || strings.Contains(fmt.Sprint(r), "dummy-secret") {
		t.Fatal("unexpected counts or leaked credentials")
	}
	if r.Entries[0] != (Entry{Name: "Build", Host: "build.example", Protocol: SSH, Port: 2222, User: "ops", Group: "Team/Lab", Notes: "line one\nline two", Source: "uniterm.utm"}) {
		t.Fatal("incorrect SSH metadata")
	}
	for i, p := range []Protocol{SSH, RDP, VNC, SSH, SSH, Telnet, Serial} {
		e := r.Entries[i]
		if e.Protocol != p || e.Port != []int{2222, 3389, 5900, 22, 2200, 23, 0}[i] || e.Password != "" || e.SSHSettings != nil || e.Command != "" {
			t.Fatalf("incorrect mapping at %d", i)
		}
	}
	if r.Entries[1].User != "LAB\\admin" || r.Entries[5].User != "" || r.Entries[6].Line != "9600 8E1" {
		t.Fatal("incorrect protocol settings")
	}
}

func TestUniTermBounds(t *testing.T) {
	path := filepath.Join(t.TempDir(), "test.utm")
	parse := func(data string) (Result, error) {
		if err := os.WriteFile(path, []byte(data), 0600); err != nil {
			t.Fatal(err)
		}
		return ParseUniTerm(path)
	}
	const start = `{"format":"uniterm","connections":[`
	const host = `{"type":"ssh","host":"a","password":"enc:v1:dummy-secret"}`
	r, err := parse(bom + start + host + `],"encrypted":true}`)
	if err != nil || len(r.Entries) != 1 || r.Entries[0].Password != "" || !r.CredentialsOmitted {
		t.Fatal("encrypted metadata")
	}
	var groups []string
	for i := 1; i <= maxGroupDepth+1; i++ {
		groups = append(groups, fmt.Sprintf(`{"id":"%d","name":"g","parentId":"%s"}`, i, fmt.Sprint(i-1)))
	}
	groups[0] = `{"id":"1","name":"g"}`
	for name, data := range map[string]string{
		"wrong":        `{"format":"other","connections":[]}`,
		"missing":      `{"format":"uniterm"}`,
		"syntax":       start + host,
		"duplicate":    start + host + `],"connections":[]}`,
		"port":         start + `{"type":"ssh","host":"a","port":65536}]}`,
		"secret error": start + `{"type":"ssh","port":"dummy-secret"}]}`,
		"cycle":        start + `],"groups":[{"id":"1","parentId":"1","name":"g"}]}`,
		"groups":       start + `],"groups":[` + strings.Join(groups, ",") + `]}`,
		"depth":        start + `],"ignored":` + strings.Repeat("[", 33) + strings.Repeat("]", 33) + "}",
		"count":        start + strings.Repeat(`{"type":"ftp"},`, MaxEntries) + host + `]}`,
		"address":      start + `{"type":"ssh","host":"` + strings.Repeat("x", 256) + `"}]}`,
		"field":        start + host + `],"ignored":"` + strings.Repeat("x", uniTermFieldLimit+1) + `"}`,
		"file":         start + host + `]}` + strings.Repeat(" ", MaxFileSize),
	} {
		r, err := parse(data)
		if err == nil || len(r.Entries) != 0 || strings.Contains(err.Error(), "dummy-secret") {
			t.Errorf("%s: expected safe rejection", name)
		}
	}
}
