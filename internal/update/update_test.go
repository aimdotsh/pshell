package update

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"regexp"
	"strings"
	"testing"
	"time"

	vivaupdate "github.com/vivaui/viva/update"
)

func TestNewer(t *testing.T) {
	for _, test := range []struct {
		current, latest string
		want            bool
	}{
		{"0.1.0", "0.1.1", true}, {"0.1.0", "0.2", true}, {"0.9.0", "0.10.0", true}, {"1.0", "1.0.0", false},
		{"0.2.0", "0.1.9", false}, {"v0.1.0", "v0.1.0", false}, {"0.1.0", "next", false}, {"dev", "1.0.0", false},
		{"1.0.0", "1.0.0.1", false},
	} {
		if got := Newer(test.current, test.latest); got != test.want {
			t.Errorf("Newer(%q, %q) = %v", test.current, test.latest, got)
		}
	}
}

func TestStableName(t *testing.T) {
	// These are the names the mirror publishes after taking the version out of
	// a release asset, so they have to be the files the release workflow builds.
	for _, test := range []struct {
		goos, goarch, want string
	}{
		{"darwin", "arm64", "pshell-darwin-arm64.zip"},
		{"darwin", "amd64", "pshell-darwin-amd64.zip"},
		{"linux", "arm64", "pshell-linux-arm64.tar.gz"},
		{"linux", "amd64", "pshell-linux-amd64.tar.gz"},
		{"windows", "amd64", "pshell-windows-amd64-setup.exe"},
		{"windows", "arm64", "pshell-windows-arm64-setup.exe"},
		{"darwin", "386", ""},
		{"freebsd", "amd64", ""},
	} {
		if got := StableName(test.goos, test.goarch); got != test.want {
			t.Errorf("StableName(%q, %q) = %q, want %q", test.goos, test.goarch, got, test.want)
		}
	}
}

func TestDebPackageSelection(t *testing.T) {
	for _, architecture := range []string{"amd64", "arm64"} {
		if got := StableNamePackage("linux", architecture, PackageDeb); got != "pshell_"+architecture+".deb" {
			t.Fatalf("DEB %s: %s", architecture, got)
		}
		server := mirrorServer(t, `{"version":"1.2.3","tag":"v1.2.3","source":"https://github.com/aimdotsh/pshell/releases/tag/v1.2.3","files":[{"name":"pshell_`+architecture+`.deb","size":100,"sha256":"`+strings.Repeat("a", 64)+`","signature":"c2ln"}]}`)
		release, err := latestMirrorPackage(context.Background(), server.Client(), server.URL, "linux", architecture, PackageDeb)
		server.Close()
		if err != nil || release.Asset.Name != "pshell_1.2.3_"+architecture+".deb" || !strings.HasSuffix(release.Asset.URL, "/releases/v1.2.3/"+release.Asset.Name) {
			t.Fatalf("DEB %s: %+v, %v", architecture, release.Asset, err)
		}
	}
	if StableNamePackage("darwin", "amd64", PackageDeb) != "" || StableNamePackage("linux", "386", PackageDeb) != "" {
		t.Fatal("off-platform DEB was offered")
	}
}

func TestPortableWindowsUsesTheSignedZipInsteadOfTheInstaller(t *testing.T) {
	for _, architecture := range []string{"amd64", "arm64"} {
		stable := "pshell-windows-" + architecture + ".zip"
		if got := StableNamePackage("windows", architecture, PackagePortable); got != stable {
			t.Fatalf("%s: %s", architecture, got)
		}
		server := mirrorServer(t, `{"version":"1.2.3","tag":"v1.2.3","source":"https://github.com/aimdotsh/pshell/releases/tag/v1.2.3","files":[{"name":"`+stable+`","size":100,"sha256":"`+goodHash+`","signature":"c2ln"},{"name":"pshell-windows-`+architecture+`-setup.exe","size":100,"sha256":"`+goodHash+`"}]}`)
		release, err := latestMirrorPackage(context.Background(), server.Client(), server.URL, "windows", architecture, PackagePortable)
		server.Close()
		if err != nil || release.Asset.Name != "pshell-1.2.3-windows-"+architecture+".zip" || release.Asset.Signature == "" {
			t.Fatalf("%s: %+v, %v", architecture, release.Asset, err)
		}
	}
	if StableNamePackage("windows", "386", PackagePortable) != "" || StableNamePackage("linux", "amd64", PackagePortable) != "" {
		t.Fatal("off-platform portable package was offered")
	}
}

func TestCurrentMatchesTheManifest(t *testing.T) {
	data, err := os.ReadFile("../../viva.toml")
	if os.IsNotExist(err) {
		t.Skip("the manifest is not next to this test (it was built elsewhere)")
	}
	if err != nil {
		t.Fatal(err)
	}
	match := regexp.MustCompile(`(?m)^version\s*=\s*"([^"]+)"`).FindSubmatch(data)
	if match == nil || string(match[1]) != Current {
		t.Fatalf("viva.toml version %q, update.Current %q", match, Current)
	}
}

func serve(body string, status int) *httptest.Server {
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("User-Agent") == "" {
			status = http.StatusForbidden
		}
		w.WriteHeader(status)
		w.Write([]byte(body))
	}))
}

func TestLatestReadsTheFeed(t *testing.T) {
	server := serve(`{"tag_name":"v0.3.0","html_url":"https://github.com/aimdotsh/pshell/releases/tag/v0.3.0"}`, 200)
	defer server.Close()
	release, err := Latest(context.Background(), server.Client(), server.URL)
	if err != nil || release.Version != "0.3.0" || release.URL != "https://github.com/aimdotsh/pshell/releases/tag/v0.3.0" {
		t.Fatalf("%+v %v", release, err)
	}
}

func TestLatestRefusesWhatItCannotTrust(t *testing.T) {
	for name, body := range map[string]string{
		"bad version": `{"tag_name":"nightly","html_url":"https://x/y"}`,
		"prerelease":  `{"tag_name":"v1.0.0","html_url":"https://x/y","prerelease":true}`,
		"draft":       `{"tag_name":"v1.0.0","html_url":"https://x/y","draft":true}`,
		"plain http":  `{"tag_name":"v1.0.0","html_url":"http://x/y"}`,
		"javascript":  `{"tag_name":"v1.0.0","html_url":"javascript:alert(1)"}`,
		"not json":    `<html>`,
	} {
		server := serve(body, 200)
		if _, err := Latest(context.Background(), server.Client(), server.URL); err == nil {
			t.Errorf("%s was accepted", name)
		}
		server.Close()
	}
	missing := serve(`{"message":"Not Found"}`, 404)
	defer missing.Close()
	if _, err := Latest(context.Background(), missing.Client(), missing.URL); !errors.Is(err, ErrNoRelease) {
		t.Errorf("a 404 gave %v, want ErrNoRelease", err)
	}
	server := serve(`{}`, 500)
	defer server.Close()
	if _, err := Latest(context.Background(), server.Client(), server.URL); err == nil {
		t.Error("an error status was accepted")
	}
}

func TestLatestKeepsTheReleaseNotes(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Write([]byte(`{"tag_name":"v1.2.3","html_url":"https://example.com/r","body":"notes"}`))
	}))
	defer server.Close()
	release, err := Latest(context.Background(), server.Client(), server.URL)
	if err != nil || release.Notes != "notes" {
		t.Fatalf("release %+v, error %v", release, err)
	}
}

func mirrorServer(t *testing.T, body string) *httptest.Server {
	t.Helper()
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.Write([]byte(body)) }))
	t.Cleanup(server.Close)
	return server
}

const goodHash = "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"

func TestTheMirrorNamesThePackageOfThePlatformAndWhereToGetIt(t *testing.T) {
	server := mirrorServer(t, `{"version":"1.2.3","tag":"v1.2.3","source":"https://github.com/o/r/releases/tag/v1.2.3","mirror":"https://evil.example","notes":"## Fixed",
	  "files":[{"name":"pshell-darwin-arm64.zip","size":100,"sha256":"`+goodHash+`","url":"https://evil.example/x"},{"name":"pshell-linux-amd64.tar.gz","size":5,"sha256":"`+goodHash+`"}]}`)
	release, err := LatestMirror(context.Background(), server.Client(), server.URL+"/latest.json", "darwin", "arm64")
	if err != nil {
		t.Fatal(err)
	}
	want := server.URL + "/releases/v1.2.3/pshell-1.2.3-darwin-arm64.zip"
	if release.Version != "1.2.3" || release.Notes != "## Fixed" || !release.PlatformPackageChecked ||
		release.Asset.URL != want || release.Asset.SHA256 != goodHash || release.Asset.Size != 100 {
		t.Fatalf("release %+v, want asset at %s", release, want)
	}

	// A platform the release has no package for still gets the page.
	release, err = LatestMirror(context.Background(), server.Client(), server.URL+"/latest.json", "darwin", "amd64")
	if err != nil || !release.PlatformPackageChecked || release.Asset.Has() || release.URL == "" {
		t.Fatalf("release %+v, err %v", release, err)
	}
}

func TestGitHubFallbackDoesNotClaimThePackageListWasChecked(t *testing.T) {
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/mirror":
			http.Error(w, "temporarily unavailable", http.StatusServiceUnavailable)
		case "/github":
			w.Write([]byte(`{"tag_name":"v1.2.3","html_url":"https://github.com/aimdotsh/pshell/releases/tag/v1.2.3"}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	release, err := checkFeeds(context.Background(), server.Client(), server.URL+"/mirror", server.URL+"/github", "windows", "amd64")
	if err != nil {
		t.Fatal(err)
	}
	if release.Version != "1.2.3" || release.PlatformPackageChecked || release.Asset.Has() {
		t.Fatalf("fallback release = %+v", release)
	}
}

func TestAStalledMirrorLeavesTheFallbackItsOwnTime(t *testing.T) {
	// The mirror accepts the request and never answers. The GitHub fallback
	// must still get an attempt of its own, not the dead context a shared
	// deadline would hand it.
	unblock := make(chan struct{})
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/mirror" {
			<-unblock
			return
		}
		w.Write([]byte(`{"tag_name":"v1.2.3","html_url":"https://github.com/aimdotsh/pshell/releases/tag/v1.2.3"}`))
	}))
	defer server.Close()
	defer close(unblock)

	previous := feedAttemptTimeout
	feedAttemptTimeout = 50 * time.Millisecond
	defer func() { feedAttemptTimeout = previous }()

	release, err := checkFeeds(context.Background(), server.Client(), server.URL+"/mirror", server.URL+"/github", "darwin", "arm64")
	if err != nil {
		t.Fatal(err)
	}
	if release.Version != "1.2.3" {
		t.Fatalf("fallback release = %+v", release)
	}
}

func TestTheMirrorCarriesTheReleaseSignature(t *testing.T) {
	signature := base64.StdEncoding.EncodeToString([]byte("minisign armour"))
	files := func(sig string) string {
		return `"files":[{"name":"pshell-darwin-arm64.zip","size":100,"sha256":"` + goodHash + `","signature":"` + sig + `"}]`
	}
	server := mirrorServer(t, `{"version":"1.2.3","tag":"v1.2.3","source":"https://github.com/o/r",`+files(signature)+`}`)
	release, err := LatestMirror(context.Background(), server.Client(), server.URL, "darwin", "arm64")
	if err != nil || !release.Asset.Signed() || release.Asset.Signature != signature {
		t.Fatalf("release %+v, err %v", release, err)
	}

	for name, sig := range map[string]string{
		"absent":     "",
		"not base64": "no!",
		"too long":   strings.Repeat("A", 8192),
	} {
		server := mirrorServer(t, `{"version":"1.2.3","tag":"v1.2.3","source":"https://github.com/o/r",`+files(sig)+`}`)
		release, err := LatestMirror(context.Background(), server.Client(), server.URL, "darwin", "arm64")
		if err != nil || !release.Asset.Has() || release.Asset.Signed() {
			t.Errorf("%s: %+v %v", name, release, err)
		}
	}
}

func TestAMirrorAnswerThatCannotBeTrustedGivesNoPackage(t *testing.T) {
	for name, files := range map[string]string{
		"short hash": `[{"name":"pshell-darwin-arm64.zip","size":100,"sha256":"abc"}]`,
		"no size":    `[{"name":"pshell-darwin-arm64.zip","size":0,"sha256":"` + goodHash + `"}]`,
		"huge":       `[{"name":"pshell-darwin-arm64.zip","size":99999999999,"sha256":"` + goodHash + `"}]`,
	} {
		server := mirrorServer(t, `{"version":"1.2.3","tag":"v1.2.3","source":"https://github.com/o/r","files":`+files+`}`)
		release, err := LatestMirror(context.Background(), server.Client(), server.URL, "darwin", "arm64")
		if err != nil || release.Asset.Has() {
			t.Errorf("%s: %+v %v", name, release, err)
		}
		if release.PlatformPackageChecked {
			t.Errorf("%s: a file the feed cannot hold a download to was reported as a checked package list: %+v", name, release)
		}
	}
	for name, body := range map[string]string{
		"tag and version differ": `{"version":"1.2.3","tag":"v9.9.9","source":"https://x","files":[]}`,
		"odd tag":                `{"version":"1.2.3","tag":"v1.2.3/../x","source":"https://x","files":[]}`,
		"page not https":         `{"version":"1.2.3","tag":"v1.2.3","source":"http://x","files":[]}`,
	} {
		server := mirrorServer(t, body)
		if _, err := LatestMirror(context.Background(), server.Client(), server.URL, "darwin", "arm64"); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
}

func TestAMirrorThatNamesNoPackageForThisPlatformWasChecked(t *testing.T) {
	server := mirrorServer(t, `{"version":"1.2.3","tag":"v1.2.3","source":"https://github.com/o/r","files":[{"name":"pshell-darwin-arm64.zip","size":100,"sha256":"`+goodHash+`"}]}`)
	release, err := LatestMirror(context.Background(), server.Client(), server.URL, "linux", "amd64")
	if err != nil || release.Asset.Has() || !release.PlatformPackageChecked {
		t.Fatalf("release %+v, err %v", release, err)
	}
}

func TestCheckVivaFeedMapsTheReleaseAndTrustsTheSignedFeed(t *testing.T) {
	public, private, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	feed := vivaupdate.Feed{
		Schema: vivaupdate.SchemaVersion, App: "io.github.aimdotsh.pshell",
		Latest: vivaupdate.Release{
			Version: "99.0.0", Date: time.Now().UTC(),
			Assets: []vivaupdate.Asset{
				{OS: "darwin", Arch: "arm64", Format: vivaupdate.FormatZIP, URL: "https://example.com/pshell-99.0.0-darwin-arm64.zip", Size: 10, SHA256: strings.Repeat("a", 64), Patches: []vivaupdate.Patch{{FromVersion: "0.4.7", URL: "https://example.com/pshell-darwin-arm64.patch", Size: 5, SHA256: strings.Repeat("d", 64)}}},
				{OS: "windows", Arch: "amd64", Format: vivaupdate.FormatNSIS, URL: "https://example.com/pshell-99.0.0-windows-amd64-setup.exe", Size: 20, SHA256: strings.Repeat("b", 64)},
				{OS: "windows", Arch: "amd64", Format: vivaupdate.FormatZIP, URL: "https://example.com/pshell-99.0.0-windows-amd64.zip", Size: 30, SHA256: strings.Repeat("c", 64), Patches: []vivaupdate.Patch{{FromVersion: "0.4.7", URL: "https://example.com/pshell-windows-amd64.patch", Size: 6, SHA256: strings.Repeat("e", 64)}}},
			},
		},
	}
	body, err := json.Marshal(feed)
	if err != nil {
		t.Fatal(err)
	}
	signature, err := vivaupdate.Sign(body, private)
	if err != nil {
		t.Fatal(err)
	}
	server := httptest.NewTLSServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		switch request.URL.Path {
		case "/latest.json":
			_, _ = writer.Write(body)
		case "/latest.json.sig":
			_, _ = writer.Write([]byte(signature))
		default:
			http.NotFound(writer, request)
		}
	}))
	t.Cleanup(server.Close)
	fetchReleaseNotes = func(context.Context, *http.Client, string) string { return "notes" }
	t.Cleanup(func() { fetchReleaseNotes = releaseNotes })

	release, err := checkVivaPackageAt(context.Background(), server.Client(), server.URL+"/latest.json",
		[]string{base64.StdEncoding.EncodeToString(public)}, "darwin", "arm64", PackageArchive)
	if err != nil {
		t.Fatal(err)
	}
	if release.Version != "99.0.0" || release.Notes != "notes" || !release.Asset.FeedVerified || !release.Asset.Signed() {
		t.Fatalf("release = %+v", release)
	}
	if release.Asset.URL != "https://example.com/pshell-99.0.0-darwin-arm64.zip" || release.Asset.Size != 10 {
		t.Fatalf("asset = %+v", release.Asset)
	}
	if patch, ok := release.Asset.PatchFrom("0.4.7"); !ok || patch.URL != "https://example.com/pshell-darwin-arm64.patch" {
		t.Fatalf("darwin patch = %+v, %v", patch, ok)
	}
	setup, err := checkVivaPackageAt(context.Background(), server.Client(), server.URL+"/latest.json",
		[]string{base64.StdEncoding.EncodeToString(public)}, "windows", "amd64", PackageArchive)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := setup.Asset.PatchFrom("0.4.7"); !ok {
		t.Fatalf("the NSIS asset did not take the portable zip's patch: %+v", setup.Asset)
	}

	portable, err := checkVivaPackageAt(context.Background(), server.Client(), server.URL+"/latest.json",
		[]string{base64.StdEncoding.EncodeToString(public)}, "windows", "amd64", PackagePortable)
	if err != nil {
		t.Fatal(err)
	}
	if portable.Asset.URL != "https://example.com/pshell-99.0.0-windows-amd64.zip" || portable.Asset.Name != "pshell-windows-amd64.zip" {
		t.Fatalf("portable asset = %+v", portable.Asset)
	}
}

func TestSavedSourceReadsWhatTheSettingWrote(t *testing.T) {
	for _, test := range []struct {
		value string
		want  Source
	}{
		{"", SourceOfficial}, {"official", SourceOfficial}, {"cnb", SourceCNB}, {"beta", SourceOfficial},
	} {
		if got := ParseSource(test.value); got != test.want {
			t.Errorf("ParseSource(%q) = %v, want %v", test.value, got, test.want)
		}
	}
	if SourceCNB.String() != "cnb" || SourceOfficial.String() != "official" {
		t.Errorf("sources save as %q and %q", SourceOfficial, SourceCNB)
	}
}

type offlineTransport func(*http.Request) (*http.Response, error)

func (transport offlineTransport) RoundTrip(request *http.Request) (*http.Response, error) {
	return transport(request)
}

func TestOnlineUpdateEntrypointsAreDisabled(t *testing.T) {
	ctx := context.Background()
	client := &http.Client{Transport: offlineTransport(func(request *http.Request) (*http.Response, error) {
		t.Fatalf("offline updater attempted a request to %v", request.URL)
		return nil, errors.New("unexpected request")
	})}
	_, err := Check(ctx, client, "darwin", "arm64")
	if !errors.Is(err, ErrOfflineDisabled) {
		t.Fatalf("check: %v", err)
	}
	for _, source := range []Source{SourceOfficial, SourceCNB} {
		if _, err := CheckPackageFrom(ctx, client, "darwin", "arm64", PackageArchive, source); !errors.Is(err, ErrOfflineDisabled) {
			t.Errorf("source %v: %v", source, err)
		}
	}
	for _, endpoint := range []string{"https://updates.example.invalid/latest.json", "file://localhost/feed"} {
		if _, err := Latest(ctx, client, endpoint); !errors.Is(err, ErrOfflineDisabled) {
			t.Errorf("feed %q: %v", endpoint, err)
		}
	}
	if _, err := DownloadPatch(ctx, client, Asset{}, Patch{}, t.TempDir(), nil); !errors.Is(err, ErrOfflineDisabled) {
		t.Errorf("patch download: %v", err)
	}
}

func TestLocalUpdateFeedCannotRedirectOffLoopback(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "https://updates.example.invalid/latest.json", http.StatusFound)
	}))
	defer server.Close()
	if _, err := Latest(context.Background(), server.Client(), server.URL); !errors.Is(err, ErrOfflineDisabled) {
		t.Fatalf("redirect to a non-loopback feed: %v", err)
	}
}

func TestReleaseNotesPrefersMirror(t *testing.T) {
	mirrorCalled := false
	mirror := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mirrorCalled = true
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"version":"1.2.3","notes":"## Notes from Mirror"}`))
	}))
	defer mirror.Close()

	githubCalled := false
	github := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		githubCalled = true
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"body":"## Notes from GitHub"}`))
	}))
	defer github.Close()

	notes := releaseNotesFrom(context.Background(), mirror.Client(), mirror.URL, github.URL, "1.2.3")
	if !mirrorCalled {
		t.Fatal("mirror was not called")
	}
	if githubCalled {
		t.Fatal("github should not be called when mirror succeeds")
	}
	if notes != "## Notes from Mirror" {
		t.Fatalf("got notes %q, want %q", notes, "## Notes from Mirror")
	}
}

func TestReleaseNotesFallsBackToGitHub(t *testing.T) {
	// Mirror returns an older version so it should be skipped
	mirror := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"version":"1.2.2","notes":"## Old Notes"}`))
	}))
	defer mirror.Close()

	github := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"body":"## Fallback Notes"}`))
	}))
	defer github.Close()

	notes := releaseNotesFrom(context.Background(), mirror.Client(), mirror.URL, github.URL, "1.2.3")
	if notes != "## Fallback Notes" {
		t.Fatalf("got notes %q, want %q", notes, "## Fallback Notes")
	}
}

func TestReleaseNotesParsesGitHubPayloadLargerThanOldLimit(t *testing.T) {
	// A GitHub release JSON with many assets is typically 37KB - 45KB+,
	// with "body" placed after "assets". The old LimitReader of 32KB truncated
	// the response and caused unexpected EOF.
	padding := strings.Repeat("x", 40000)
	payload := `{"tag_name":"v1.2.3","assets_padding":"` + padding + `","body":"## Large Release Notes"}`
	github := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(payload))
	}))
	defer github.Close()

	notes := releaseNotesFrom(context.Background(), github.Client(), "", github.URL, "1.2.3")
	if notes != "## Large Release Notes" {
		t.Fatalf("got notes %q, want %q", notes, "## Large Release Notes")
	}
}

func TestReleaseNotesEmptyWhenBothFail(t *testing.T) {
	mirror := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "server error", http.StatusInternalServerError)
	}))
	defer mirror.Close()

	github := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "not found", http.StatusNotFound)
	}))
	defer github.Close()

	notes := releaseNotesFrom(context.Background(), mirror.Client(), mirror.URL, github.URL, "1.2.3")
	if notes != "" {
		t.Fatalf("expected empty notes, got %q", notes)
	}
}
