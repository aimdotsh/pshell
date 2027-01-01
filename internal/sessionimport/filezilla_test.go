package sessionimport

import (
	"reflect"
	"strings"
	"testing"
)

func TestFileZillaImport(t *testing.T) {
	result, err := Parse(FileZilla, []string{"testdata/filezilla/sitemanager.xml", "testdata/filezilla/recentservers.xml"})
	if err != nil {
		t.Fatal(err)
	}
	want := Result{Skipped: 6, Entries: []Entry{
		{Name: "Stage", Group: "Team/测试", Host: "stage.example.test", User: "deploy", Port: 2222, Notes: "Build & test", Source: "sitemanager.xml"},
		{Name: "recent.example.test", Host: "recent.example.test", User: "ops", Port: 22, Source: "recentservers.xml"},
		{Name: "other.example.test", Host: "other.example.test", Port: 21, Source: "recentservers.xml"},
	}}
	if !reflect.DeepEqual(result, want) {
		t.Errorf("unexpected metadata, passwords or warnings: %+v", result)
	}
}

func TestFileZillaInvalidSites(t *testing.T) {
	data := bom + `<FileZilla3><Servers>
 <Server><Host>a.test</Host><Protocol>0</Protocol><Protocol>1</Protocol></Server>
 <Server><Host>b.test</Host><Protocol>1</Protocol><Port>65536</Port></Server>
 <Server><Host>c.test</Host><Protocol>SFTP</Protocol></Server>
 <RecentServer><Host>d.test</Host><Protocol>1</Protocol></RecentServer>
 </Servers></FileZilla3>`
	got, err := ParseFileZilla(write(t, t.TempDir(), "export.xml", []byte(data)))
	if err != nil || got.Skipped != 3 || len(got.Entries) != 1 || got.Entries[0].Host != "d.test" {
		t.Fatalf("result %+v, err %v", got, err)
	}
}

func TestFileZillaRejectsUnsafeXML(t *testing.T) {
	for _, tc := range []struct{ name, data, problem string }{
		{"empty", "", "invalid"},
		{"malformed", "<FileZilla3><Servers></privateToken>", "invalid"},
		{"doctype", "<!DOCTYPE FileZilla3><FileZilla3><Servers/></FileZilla3>", "DOCTYPE"},
		{"multiple", "<FileZilla3><Servers/></FileZilla3><extra/>", "invalid"},
		{"wrong", "<other><Servers/></other>", "expected"},
		{"depth", strings.Repeat("<x>", maxFileZillaDepth+1) + strings.Repeat("</x>", maxFileZillaDepth+1), "depth"},
		{"nodes", "<x>" + strings.Repeat("<y/>", maxFileZillaNodes) + "</x>", "element count"},
		{"size", strings.Repeat(" ", MaxFileSize+1), "too large"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := ParseFileZilla(write(t, t.TempDir(), "sites.xml", []byte(tc.data)))
			if err == nil || !strings.Contains(err.Error(), tc.problem) || strings.Contains(err.Error(), "privateToken") {
				t.Fatalf("unexpected error %v", err)
			}
		})
	}
}
