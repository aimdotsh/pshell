package completion

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"errors"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestNewerComparesNumericVersions(t *testing.T) {
	cases := []struct {
		a, b string
		want bool
	}{
		{"v1.9.0", "v1.8.1", true},
		{"v1.8.1", "v1.8.1", false},
		{"v1.8.0", "v1.10.0", false},
		{"v2", "v1.99.99", true},
		{"v1.9.0-rc1", "v1.8.1", false}, // a prerelease suffix is not installed
		{"nightly", "v1.8.1", false},
		{"", "v1.8.1", false},
	}
	for _, test := range cases {
		if got := Newer(test.a, test.b); got != test.want {
			t.Errorf("Newer(%q, %q) = %v, want %v", test.a, test.b, got, test.want)
		}
	}
}

func TestCatalogPathSitsBesideTheConfigurationStore(t *testing.T) {
	path := CatalogPath(filepath.Join("/data", "config.db"))
	if want := filepath.Join("/data", "completion", FileName); path != want {
		t.Fatalf("CatalogPath = %q, want %q", path, want)
	}
	if CatalogPath("") != "" {
		t.Fatal("an empty store path must have no installed catalog")
	}
}

func TestInstallCatalogReplacesAtomicallyAndLoadsBack(t *testing.T) {
	path := filepath.Join(t.TempDir(), "completion", FileName)
	catalog := testCatalog(t)
	if err := InstallCatalog(path, catalog); err != nil {
		t.Fatalf("install: %v", err)
	}
	loaded, err := LoadInstalled(path)
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	if !bytes.Equal(loaded.Encode(), catalog.Encode()) {
		t.Fatal("the loaded catalog differs from the installed one")
	}
	// A damaged file is refused rather than half read; the caller then keeps
	// the built-in snapshot.
	if err := os.WriteFile(path, []byte("pshell-completion\t1\ntruncated"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadInstalled(path); err == nil {
		t.Fatal("a damaged catalog was accepted")
	}
}

func TestInstallCatalogFailuresPreserveExistingFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), FileName)
	catalog := testCatalog(t)
	if err := InstallCatalog(path, catalog); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := installCatalog(ctx, path, catalog); !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled installation = %v", err)
	}
	if err := InstallCatalog(filepath.Join(path, FileName), catalog); err == nil {
		t.Fatal("an invalid parent directory was accepted")
	}
	loaded, err := LoadInstalled(path)
	if err != nil || !bytes.Equal(loaded.Encode(), catalog.Encode()) {
		t.Fatalf("failed installation changed the file: %v", err)
	}
	if err := InstallCatalog("", catalog); err == nil {
		t.Fatal("an empty catalog path was accepted")
	}
	// A directory at the destination makes the final replacement fail after
	// the temporary file has been fully written; that file must be removed.
	dir := t.TempDir()
	if err := InstallCatalog(dir, catalog); err == nil {
		t.Fatal("an installation replaced a directory")
	}
	entries, err := os.ReadDir(filepath.Dir(dir))
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range entries {
		if strings.HasPrefix(entry.Name(), "catalog-") && strings.HasSuffix(entry.Name(), ".tmp") {
			t.Fatalf("temporary catalog was left behind: %s", entry.Name())
		}
	}
}

func TestInstallCatalogUsesPrivatePermissions(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Windows has no permission bits to check")
	}
	dir := filepath.Join(t.TempDir(), "completion")
	path := filepath.Join(dir, FileName)
	if err := InstallCatalog(path, testCatalog(t)); err != nil {
		t.Fatal(err)
	}
	directory, err := os.Stat(dir)
	if err != nil {
		t.Fatal(err)
	}
	if mode := directory.Mode().Perm(); mode != 0o700 {
		t.Fatalf("catalog directory mode = %o, want 700", mode)
	}
	file, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if mode := file.Mode().Perm(); mode != 0o600 {
		t.Fatalf("catalog file mode = %o, want 600", mode)
	}
}

func TestOnlineCatalogOperationsRejectBeforeMakingRequests(t *testing.T) {
	ctx := context.Background()
	client := &http.Client{Transport: catalogTransport(func(*http.Request) (*http.Response, error) {
		t.Fatal("offline catalog operation attempted a request")
		return nil, nil
	})}
	if release, err := LatestCommit(ctx, client); release != (Release{}) || !errors.Is(err, errOfflineCatalogDisabled) {
		t.Fatalf("latest = %+v, %v", release, err)
	}
	if catalog, _, err := FetchCatalog(ctx, client, Release{Tag: "v1.9.0", Commit: "commit-sha"}); catalog != nil || !errors.Is(err, errOfflineCatalogDisabled) {
		t.Fatalf("fetch = %v, %v", catalog, err)
	}
	var result struct{}
	for _, endpoint := range []string{"https://api.github.com/releases/latest", "https://gh-proxy.com/https://api.github.com/releases/latest"} {
		if err := getJSON(ctx, client, endpoint, &result); !errors.Is(err, errOfflineCatalogDisabled) {
			t.Errorf("%s: %v", endpoint, err)
		}
	}
}

func TestLocalArchiveImportsThePinnedArchive(t *testing.T) {
	catalog, stats, err := importArchiveFixture(releaseArchive(t), Release{Tag: "v1.9.0", Commit: "commit-sha"})
	if err != nil {
		t.Fatalf("fetch: %v", err)
	}
	if catalog.Release != "v1.9.0" || catalog.Commit != "commit-sha" {
		t.Fatalf("metadata = %q %q", catalog.Release, catalog.Commit)
	}
	if catalog.RootCount() != 1 || catalog.Root("tool") == nil {
		t.Fatalf("roots = %d", catalog.RootCount())
	}
	if stats.RepairedFiles != 0 || stats.SkippedSources != 0 {
		t.Fatalf("clean archive reported %+v", stats)
	}
}

func TestLocalArchiveRepairsAnUpstreamSourceAndReportsIt(t *testing.T) {
	catalog, stats, err := importArchiveFixture(repairableReleaseArchive(t), Release{Tag: "v1.9.0", Commit: "commit-sha"})
	if err != nil {
		t.Fatalf("fetch: %v", err)
	}
	if stats.RepairedFiles != 2 || stats.SkippedSources != 0 {
		t.Fatalf("stats = %+v", stats)
	}
	flag, ok := catalog.FindFlag(catalog.Root("tool"), "--align")
	if !ok || flag.Desc != "Vertical position (default: top). Details see --align-x" {
		t.Fatalf("repaired flag = %+v, found=%v", flag, ok)
	}
	flag, ok = catalog.FindFlag(catalog.Lookup([]string{"tool", "run"}), "--growable-table")
	if !ok || flag.Desc != "WebAssembly: remove maximum size from function table" {
		t.Fatalf("repaired zig-style flag = %+v, found=%v", flag, ok)
	}
}

func TestUpdateClientBoundsRedirects(t *testing.T) {
	client := UpdateClient()
	if client.Timeout != updateTimeout {
		t.Fatalf("timeout = %v", client.Timeout)
	}
	for _, test := range []struct {
		url   string
		hops  int
		allow bool
	}{
		{"https://codeload.github.com/archive", 1, false},
		{"https://api.github.com/repos/carapace-sh/carapace-bin", 1, false},
		{"https://objects.githubusercontent.com/archive", 1, true},
		{"https://gh-proxy.com/https://api.github.com/repos/carapace-sh/carapace-bin/releases/latest", 1, false},
		{"http://example.com", 1, false},
		{"https://evil.example/archive", 1, false},
		{"https://github.com.evil.example/archive", 1, false},
		{"https://example.com", 5, false},
	} {
		target, err := url.Parse(test.url)
		if err != nil {
			t.Fatal(err)
		}
		err = client.CheckRedirect(&http.Request{URL: target}, make([]*http.Request, test.hops))
		if (err == nil) != test.allow {
			t.Errorf("redirect %s (%d hops) = %v", test.url, test.hops, err)
		}
	}
}

func TestDirectUpdateClient(t *testing.T) {
	client := DirectUpdateClient()
	if client.Timeout != updateTimeout {
		t.Fatalf("timeout = %v", client.Timeout)
	}
	tr, ok := client.Transport.(*http.Transport)
	if !ok {
		t.Fatalf("expected *http.Transport, got %T", client.Transport)
	}
	if tr.Proxy != nil {
		t.Fatal("expected nil Proxy on direct transport")
	}
	if client.CheckRedirect == nil {
		t.Fatal("expected CheckRedirect to be set")
	}
}

func releaseArchive(t *testing.T) []byte {
	t.Helper()
	return tarGzipArchive(t, map[string]string{
		"carapace-bin-1.9.0/LICENSE":                    "MIT",
		"carapace-bin-1.9.0/man/cmd/tool/tool.yaml":     "name: tool\r\ndescription: a tool\r\n",
		"carapace-bin-1.9.0/man/cmd/tool/tool.run.yaml": "name: run\r\nflags:\r\n  '-v=': verbose\r\n",
		"carapace-bin-1.9.0/cmd/carapace/main.go":       "package main",
	})
}

// repairableReleaseArchive is a release that ships the upstream defect: one
// plain scalar contains ": ", which the importer must quote and count.
func repairableReleaseArchive(t *testing.T) []byte {
	t.Helper()
	return tarGzipArchive(t, map[string]string{
		"carapace-bin-1.9.0/LICENSE": "MIT",
		// The two defect shapes in real releases: mpv's "(default: top)" and
		// zig's leading "WebAssembly:" in an option description.
		"carapace-bin-1.9.0/man/cmd/tool/tool.yaml":     "name: tool\nflags:\n  --align?: Vertical position (default: top). Details see --align-x\n",
		"carapace-bin-1.9.0/man/cmd/tool/tool.run.yaml": "name: run\nflags:\n  --growable-table: WebAssembly: remove maximum size from function table\n",
	})
}

func tarGzipArchive(t *testing.T, entries map[string]string) []byte {
	t.Helper()
	var buffer bytes.Buffer
	zipper := gzip.NewWriter(&buffer)
	writer := tar.NewWriter(zipper)
	// tar reads its members in order; the import sorts the source files itself.
	for name := range entries {
		data := entries[name]
		header := &tar.Header{Name: name, Mode: 0o644, Size: int64(len(data)), Typeflag: tar.TypeReg}
		if err := writer.WriteHeader(header); err != nil {
			t.Fatal(err)
		}
		if _, err := writer.Write([]byte(data)); err != nil {
			t.Fatal(err)
		}
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	if err := zipper.Close(); err != nil {
		t.Fatal(err)
	}
	return buffer.Bytes()
}
