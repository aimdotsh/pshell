// Modified for pshell in 2026 under the Apache License, Version 2.0.

package workbench

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"pshell/internal/configstore"
)

func TestRecordsOfKindsThisBuildDoesNotKnowAreNeitherReadNorDeleted(t *testing.T) {
	options := freshOptions(t)
	options.StatePath = filepath.Join(filepath.Dir(options.KnownHostsPath), "config.db")
	raw, err := configstore.Open(options.StatePath, configFormat)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := raw.Commit(configstore.Change{Put: []configstore.Entry{
		{Kind: "tunnel", ID: "t1", Payload: []byte(`{"d":{"x":1}}`)},
		{Kind: kindSetting, ID: "a_setting_from_the_future", Payload: []byte(`{"d":5}`)},
	}}); err != nil {
		t.Fatal(err)
	}
	raw.Close()

	state := newTestState(t, options)
	state.terminalScrollback = 10000
	state.save()
	check, err := configstore.Open(options.StatePath, configFormat)
	if err != nil {
		t.Fatal(err)
	}
	defer check.Close()
	records, _ := check.Records()
	live := 0
	for _, record := range records {
		if (record.Kind == "tunnel" || record.ID == "a_setting_from_the_future") && !record.Deleted {
			live++
		}
	}
	if live != 2 {
		t.Fatalf("what an older build does not know was deleted: %v", records)
	}
}

// A record of the wrong shape is refused, not taken for a damaged database.
func TestARecordOfTheWrongShapeDoesNotMakeTheDatabaseLookDamaged(t *testing.T) {
	options := freshOptions(t)
	options.StatePath = filepath.Join(filepath.Dir(options.KnownHostsPath), "config.db")
	raw, err := configstore.Open(options.StatePath, configFormat)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := raw.Commit(configstore.Change{Put: []configstore.Entry{
		{Kind: "host", ID: "bad", Payload: []byte(`{"o":1,"d":{"id":"bad","label":"n","address":"a.example","port":"abc"}}`)},
		{Kind: "host", ID: "good", Payload: []byte(`{"o":2,"d":{"id":"good","label":"Fine","address":"b.example","port":22}}`)},
	}}); err != nil {
		t.Fatal(err)
	}
	raw.Close()

	saved, report, err := loadState(options.StatePath)
	if err != nil || report.outcome != loadOK {
		t.Fatalf("outcome %d, %v", report.outcome, err)
	}
	if len(saved.Hosts) != 1 || saved.Hosts[0].Label != "Fine" {
		t.Fatalf("hosts %+v", saved.Hosts)
	}
	if _, err := os.Stat(options.StatePath); err != nil {
		t.Fatal("the database was moved aside")
	}
	kept, refused := holdableRecords([]configstore.Record{
		{Kind: "host", ID: "bad", Stamp: "x", Payload: []byte(`{"o":1,"d":{"label":"n","address":"a","port":"abc"}}`)},
		{Kind: "host", ID: "good", Stamp: "x", Payload: []byte(`{"o":1,"d":{"label":"n","address":"a","port":22}}`)},
		{Kind: "tunnel", ID: "unknown kind", Stamp: "x", Payload: []byte(`{"d":1}`)},
		{Kind: "host", ID: "gone", Stamp: "x", Deleted: true},
	})
	if refused != 1 || len(kept) != 3 {
		t.Fatalf("kept %d, refused %d", len(kept), refused)
	}
}

func TestALongNameDoesNotStopEverythingFromBeingSaved(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.db")
	long := strings.Repeat("g", 300)
	saved := richState()
	saved.HostGroups = append(saved.HostGroups, savedHostGroup{Name: long})
	saved.Snippets = append(saved.Snippets, savedSnippet{Name: strings.Repeat("s", 400), Command: "ls"})
	if err := saveState(path, saved); err != nil {
		t.Fatalf("a long name made saving fail: %v", err)
	}
	got, _, err := loadState(path)
	if err != nil {
		t.Fatal(err)
	}
	names := map[string]bool{}
	for _, group := range got.HostGroups {
		names[group.Name] = true
	}
	if !names[long] || len(got.Snippets) != len(saved.Snippets) {
		t.Fatalf("groups %v, %d snippets", names, len(got.Snippets))
	}
}
