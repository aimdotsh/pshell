package workbench

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
)

func TestContainerFilesDialog(t *testing.T) {
	s, _ := openContainerDetailsForTest(t)
	d := &s.remote.containerDetails
	clickPageLabelIn(t, s, remoteToolsPageSize, gfx.RoleTab, s.messages.SFTPFiles)
	waitFor(t, s, func() bool { return d.files.cancel == nil && d.files.dir == "/" })
	clickPageLabelIn(t, s, remoteToolsPageSize, gfx.RoleButton, s.messages.Tools.ContainerOpen)
	waitFor(t, s, func() bool { return d.files.cancel == nil && d.files.dir == "/etc" })
	target := filepath.Join(t.TempDir(), "chosen")
	calls := 0
	s.options.SaveFile = func(o app.SaveFileOptions) (string, error) {
		calls++
		if o.SuggestedName != "example.conf" {
			t.Fatal(o.SuggestedName)
		}
		if calls == 1 {
			return "", nil
		}
		return target, nil
	}
	clickPageLabelIn(t, s, remoteToolsPageSize, gfx.RoleButton, s.messages.SFTPDownload)
	if calls != 1 || d.files.cancel != nil {
		t.Fatal("cancelled save started a download")
	}
	clickPageLabelIn(t, s, remoteToolsPageSize, gfx.RoleButton, s.messages.SFTPDownload)
	waitFor(t, s, func() bool { return d.files.cancel == nil })
	data, err := os.ReadFile(target)
	if err != nil || string(data) != "fixture\x00payload" {
		t.Fatal(err, data, d.files.notice)
	}
	session, _ := s.remoteSession()
	session.host.InteractiveOnly = true
	s.downloadContainerFile("example.conf")
	if calls != 2 {
		t.Fatal("interactive-only session opened file picker")
	}
}
