package workbench

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/vivaui/viva/app"
)

func TestPromiseStagingLifetimeAndBudget(t *testing.T) {
	for _, k := range []string{"HOME", "LocalAppData", "XDG_CACHE_HOME"} {
		t.Setenv(k, t.TempDir())
	}
	files := []app.FilePromise{{Name: "report", Open: func() (io.ReadCloser, error) { return io.NopCloser(strings.NewReader("data")), nil }}}
	var p desktopPromisedClipboard
	p.install(1, files)
	paths, _, _, a, err := p.stage(1)
	if err != nil {
		t.Fatal(err)
	}
	other, _, _, b, err := p.stage(1)
	if err != nil || other[0] != paths[0] {
		t.Fatal("staging not reused", err)
	}
	p.release(1)
	a()
	if _, _, _, err := stagePromisesWithLimit(context.Background(), files, 3); !errors.Is(err, errPromiseLimit) {
		t.Fatal(err)
	}
	if data, err := os.ReadFile(paths[0]); err != nil || string(data) != "data" {
		t.Fatal("lost active lease", err)
	}
	b()
	root := filepath.Dir(paths[0])
	for deadline := time.Now().Add(time.Second); time.Now().Before(deadline); {
		if _, err := os.Stat(root); errors.Is(err, os.ErrNotExist) {
			return
		}
		time.Sleep(time.Millisecond)
	}
	t.Fatal("staging not removed")
}
