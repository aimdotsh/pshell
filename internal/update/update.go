// Modified for pshell in 2026 under the Apache License, Version 2.0.

// Package update asks a release feed whether a newer version exists. It only
// reads: telling the user and opening the download page is the caller's job,
// and nothing here replaces the running program.
package update

import (
	"context"
	"crypto/ed25519"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	vivaupdate "github.com/vivaui/viva/update"
)

// Current is the version of this build. A test keeps it equal to viva.toml's.
const Current = "0.5.05"

// 离线安全定制版已清空全部在线更新源地址，确保编译产物不含外部更新域名。
const Feed = ""

const MirrorFeed = ""

const VivaFeed = ""

// ErrOfflineDisabled 表示当前离线定制构建已物理禁用在线更新功能。
var ErrOfflineDisabled = errors.New("离线安全定制版已禁用在线更新")

// IsLoopbackEndpoint limits the legacy update readers to local HTTP fixtures.
func IsLoopbackEndpoint(rawURL string) bool {
	if rawURL == "" {
		return false
	}
	parsed, err := url.Parse(rawURL)
	if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") {
		return false
	}
	host := parsed.Hostname()
	if strings.EqualFold(host, "localhost") {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

// LoopbackClient preserves a caller's transport and redirect checks while
// refusing redirects to non-local update endpoints.
func LoopbackClient(client *http.Client, timeout time.Duration) *http.Client {
	if client == nil {
		client = &http.Client{Timeout: timeout}
	}
	checked := *client
	checked.CheckRedirect = func(request *http.Request, via []*http.Request) error {
		if !IsLoopbackEndpoint(request.URL.String()) {
			return ErrOfflineDisabled
		}
		if client.CheckRedirect != nil {
			return client.CheckRedirect(request, via)
		}
		if len(via) >= 10 {
			return errors.New("update: stopped after 10 redirects")
		}
		return nil
	}
	return &checked
}

// VivaPublicKey is the base64 Ed25519 public key that signs VivaFeed. Its
// private half is PSHELL_VIVA_UPDATE_KEY in CI, never in the repository.
const VivaPublicKey = "nmgLeV6s/EOjzzDOC7G59NotyGPqjTY4/6Ejd4KpcbY="

// ErrNoRelease means the feed has no published release, which is also what a
// private repository looks like to an anonymous request.
var ErrNoRelease = errors.New("update: no published release was found")

// Release is the newest published version.
type Release struct {
	Version string // without a leading v
	URL     string // the page to download it from
	Notes   string // the release notes as published (Markdown), possibly cut short
	// PlatformPackageChecked reports whether the answer included the feed's
	// package list for the platform that asked. A GitHub page fallback can
	// announce a release without proving whether that release has a package.
	PlatformPackageChecked bool
	// Asset is the package for the platform that asked, when the feed names one.
	// The zero value means there is none: either the feed checked and this
	// platform has none, or PlatformPackageChecked is false and it never said.
	Asset Asset
}

// Asset is one downloadable package, as the mirror describes it.
type Asset struct {
	Name   string // the file name of the versioned copy
	URL    string // https, on the host the feed came from
	SHA256 string // lower-case hex
	Size   int64
	// Signature is the base64 minisign signature over the package, naming its
	// version and file. An empty signature means the release cannot be
	// installed in place, only downloaded by hand.
	Signature string
	// FeedVerified marks a package whose size and digest were read from the
	// signed Viva feed. The feed's Ed25519 signature is its authenticity, so
	// there is no per-package minisign signature to check.
	FeedVerified bool
	// Format is the Viva feed's format for the asset: zip, nsis or tar.gz.
	Format string
	// Patches are the deltas the feed offers from earlier versions to this
	// one. Only a feed-verified package has them.
	Patches []Patch
}

// Patch is one delta update from an installed version to this release.
type Patch struct {
	FromVersion string
	URL         string
	Size        int64
	SHA256      string
}

// PatchFrom returns the patch that applies to version, if the feed offers one.
func (asset Asset) PatchFrom(version string) (Patch, bool) {
	for _, patch := range asset.Patches {
		if patch.FromVersion == version {
			return patch, true
		}
	}
	return Patch{}, false
}

// Has reports whether the release carries a package for the asking platform.
func (asset Asset) Has() bool { return asset.URL != "" }

// Signed reports whether the package's authenticity can be checked: a minisign
// signature, or the signed feed that named it.
func (asset Asset) Signed() bool { return asset.Signature != "" || asset.FeedVerified }

const (
	maxFeedBytes  = 1 << 20
	maxNotesBytes = 16 << 10
	// A minisign signature is a few hundred bytes; anything far past that is
	// not one, and the feed should not be allowed to make the app carry it.
	maxSignatureBytes = 4096
	// CheckBudget bounds a whole check, caller side: the feeds are
	// alternatives tried one after another, each may use feedAttemptTimeout,
	// and the last one still needs room to answer.
	CheckBudget = 35 * time.Second
)

// feedAttemptTimeout bounds one feed in the fallback chain, so a feed that
// stalls cannot spend the time the next one needs. Tests shorten it.
var feedAttemptTimeout = 10 * time.Second

// Latest reads a loopback feed. A nil client uses a 15 second timeout.
func Latest(ctx context.Context, client *http.Client, feed string) (Release, error) {
	// 离线门禁：仅放行本地回环测试桩，拦截一切公网更新请求
	if !IsLoopbackEndpoint(feed) {
		return Release{}, ErrOfflineDisabled
	}
	client = LoopbackClient(client, 15*time.Second)
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, feed, nil)
	if err != nil {
		return Release{}, err
	}
	request.Header.Set("Accept", "application/vnd.github+json")
	request.Header.Set("User-Agent", "pshell/"+Current)
	response, err := client.Do(request)
	if err != nil {
		return Release{}, err
	}
	defer response.Body.Close()
	if response.StatusCode == http.StatusNotFound {
		return Release{}, ErrNoRelease
	}
	if response.StatusCode != http.StatusOK {
		return Release{}, fmt.Errorf("update: the release feed answered %s", response.Status)
	}
	var body struct {
		Tag        string `json:"tag_name"`
		URL        string `json:"html_url"`
		Notes      string `json:"body"`
		Draft      bool   `json:"draft"`
		Prerelease bool   `json:"prerelease"`
	}
	if err := json.NewDecoder(io.LimitReader(response.Body, maxFeedBytes)).Decode(&body); err != nil {
		return Release{}, fmt.Errorf("update: reading the release feed: %w", err)
	}
	version := strings.TrimPrefix(strings.TrimSpace(body.Tag), "v")
	if _, ok := parse(version); !ok || body.Draft || body.Prerelease {
		return Release{}, errors.New("update: the release feed has no usable version")
	}
	// The page is opened in the user's browser; only a web address is trusted.
	if !strings.HasPrefix(body.URL, "https://") {
		return Release{}, errors.New("update: the release page is not an https address")
	}
	return Release{Version: version, URL: body.URL, Notes: cutUTF8(body.Notes, maxNotesBytes)}, nil
}

// cutUTF8 keeps at most limit bytes of text, never splitting a character.
func cutUTF8(text string, limit int) string {
	if len(text) <= limit {
		return text
	}
	for limit > 0 && !utf8.RuneStart(text[limit]) {
		limit--
	}
	return text[:limit]
}

// Check reports that online update checks are disabled.
func Check(ctx context.Context, client *http.Client, goos, goarch string) (Release, error) {
	return CheckPackage(ctx, client, goos, goarch, PackageArchive)
}

// Package identifies the installation format, not just the host operating system.
type Package uint8

const (
	PackageArchive Package = iota
	PackageDeb
	PackagePortable
)

// Source is where an installation reads releases and packages from.
type Source uint8

const (
	// SourceOfficial is the project's own mirror: the signed Viva feed on the
	// official download host, with its mirror and GitHub fallbacks.
	SourceOfficial Source = iota
	// SourceCNB is the copy of the same signed feed and the same packages on
	// CNB, for networks where the official host is slow or unreachable.
	SourceCNB
)

// String is the value the setting is saved as.
func (source Source) String() string {
	if source == SourceCNB {
		return "cnb"
	}
	return "official"
}

// ParseSource reads a saved source. Anything unknown is the official one, so a
// file written by an older or newer version never leaves the app without a
// source.
func ParseSource(value string) Source {
	if value == "cnb" {
		return SourceCNB
	}
	return SourceOfficial
}

// 离线安全定制版已清空镜像更新源地址。
const CNBFeed = ""

func CheckPackage(ctx context.Context, client *http.Client, goos, goarch string, pkg Package) (Release, error) {
	// 离线安全定制版直接阻断生产环境的在线包检查
	return Release{}, ErrOfflineDisabled
}

func CheckPackageFrom(ctx context.Context, client *http.Client, goos, goarch string, pkg Package, source Source) (Release, error) {
	// 离线安全定制版直接阻断任何更新源请求
	return Release{}, ErrOfflineDisabled
}

// checkVivaPackageAt reads a Viva feed. The feed URL and keys are parameters so
// a test can sign a feed of its own.
func checkVivaPackageAt(ctx context.Context, client *http.Client, feedURL string, keys []string, goos, goarch string, pkg Package) (Release, error) {
	// 离线门禁：仅允许本地回环测试地址
	if !IsLoopbackEndpoint(feedURL) {
		return Release{}, ErrOfflineDisabled
	}
	client = LoopbackClient(client, 30*time.Second)
	publicKeys := make([]ed25519.PublicKey, 0, len(keys))
	for _, encoded := range keys {
		key, err := vivaupdate.ParsePublicKey(encoded)
		if err != nil {
			return Release{}, fmt.Errorf("update: the Viva feed key: %w", err)
		}
		publicKeys = append(publicKeys, key)
	}
	// Viva requires SemVer numbers without leading zeros. Keep Current as the
	// published version and normalize it for the feed comparison only.
	parts, ok := parse(Current)
	if !ok {
		return Release{}, fmt.Errorf("update: invalid current version %q", Current)
	}
	comparisonVersion := fmt.Sprintf("%d.%d.%d", parts[0], parts[1], parts[2])
	vivaClient, err := vivaupdate.New(vivaupdate.Config{
		FeedURL: feedURL, PublicKeys: publicKeys, Current: comparisonVersion, HTTP: client,
	})
	if err != nil {
		return Release{}, err
	}
	feed, err := vivaClient.Check(ctx)
	if err != nil {
		return Release{}, err
	}
	if feed == nil {
		// The feed is reachable and has nothing newer: the running version is
		// the latest, which is what the caller compares against.
		return Release{Version: Current, PlatformPackageChecked: true}, nil
	}
	asset, err := selectVivaAsset(feed, goos, goarch, pkg)
	if err != nil {
		return Release{}, err
	}
	release := Release{
		Version:                feed.Latest.Version,
		URL:                    feed.Latest.NotesURL,
		Notes:                  fetchReleaseNotes(ctx, client, feed.Latest.Version),
		PlatformPackageChecked: true,
		Asset: Asset{
			Name: StableNamePackage(goos, goarch, pkg), URL: asset.URL,
			SHA256: asset.SHA256, Size: asset.Size, FeedVerified: true,
			Format: asset.Format, Patches: mapVivaPatches(patchesFor(feed, goos, goarch, asset)),
		},
	}
	if release.URL == "" {
		release.URL = feedURL
	}
	return release, nil
}

// patchesFor returns the patches an installation can use. The Windows feed
// lists a patch on the portable zip because that is the payload; an NSIS
// installation holds the same application files, so it may use that patch too.
func patchesFor(feed *vivaupdate.Feed, goos, goarch string, selected vivaupdate.Asset) []vivaupdate.Patch {
	if len(selected.Patches) > 0 {
		return selected.Patches
	}
	for _, candidate := range feed.Latest.Assets {
		if candidate.OS == goos && candidate.Arch == goarch && candidate.Format == vivaupdate.FormatZIP {
			return candidate.Patches
		}
	}
	return nil
}

// mapVivaPatches copies the feed's patch list into the application's type.
func mapVivaPatches(patches []vivaupdate.Patch) []Patch {
	if len(patches) == 0 {
		return nil
	}
	out := make([]Patch, len(patches))
	for index, patch := range patches {
		out[index] = Patch{FromVersion: patch.FromVersion, URL: patch.URL, Size: patch.Size, SHA256: patch.SHA256}
	}
	return out
}

// AppID is the application identifier the update feed names.
const AppID = "io.github.aimdotsh.pshell"

func DownloadPatch(ctx context.Context, client *http.Client, asset Asset, patch Patch, dir string, progress func(done, total int64)) (string, error) {
	// 离线安全定制版已禁用差分更新包下载
	return "", ErrOfflineDisabled
}

func ApplyPatch(patchPath, fromVersion, toVersion string) (string, error) {
	return vivaupdate.ApplyPatch(patchPath, AppID, fromVersion, toVersion)
}

// selectVivaAsset picks the archive the installation kind needs. The feed's
// own choice prefers the NSIS setup on Windows; a portable copy needs the zip.
func selectVivaAsset(feed *vivaupdate.Feed, goos, goarch string, pkg Package) (vivaupdate.Asset, error) {
	if pkg == PackagePortable {
		for _, asset := range feed.Latest.Assets {
			if asset.OS == goos && asset.Arch == goarch && asset.Format == vivaupdate.FormatZIP {
				return asset, nil
			}
		}
		return vivaupdate.Asset{}, fmt.Errorf("%w: the feed has no portable zip for %s/%s", ErrNoRelease, goos, goarch)
	}
	return feed.Asset(goos, goarch)
}

// fetchReleaseNotes is releaseNotes, replaceable by tests.
var fetchReleaseNotes = releaseNotes

// releaseNotes reads the release notes for the update dialog. It checks the
// mirror feed first (which carries the notes without GitHub API rate limits),
// and falls back to the GitHub release body. A failed lookup leaves the dialog
// saying there are no notes.
func releaseNotes(ctx context.Context, client *http.Client, version string) string {
	// 离线安全定制版不请求远端发布说明
	return ""
}

func releaseNotesFrom(ctx context.Context, client *http.Client, mirrorURL, githubURL, version string) string {
	client = LoopbackClient(client, 15*time.Second)
	if notes := mirrorNotes(ctx, client, mirrorURL, version); notes != "" {
		return notes
	}
	return githubNotes(ctx, client, githubURL)
}

func mirrorNotes(ctx context.Context, client *http.Client, feedURL, version string) string {
	if !IsLoopbackEndpoint(feedURL) {
		return ""
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, feedURL, nil)
	if err != nil {
		return ""
	}
	request.Header.Set("User-Agent", "pshell/"+Current)
	response, err := client.Do(request)
	if err != nil {
		return ""
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return ""
	}
	var body struct {
		Version string `json:"version"`
		Notes   string `json:"notes"`
	}
	if err := json.NewDecoder(io.LimitReader(response.Body, maxFeedBytes)).Decode(&body); err != nil {
		return ""
	}
	if body.Version != version || strings.TrimSpace(body.Notes) == "" {
		return ""
	}
	return cutUTF8(body.Notes, maxNotesBytes)
}

func githubNotes(ctx context.Context, client *http.Client, url string) string {
	if !IsLoopbackEndpoint(url) {
		return ""
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return ""
	}
	request.Header.Set("Accept", "application/vnd.github+json")
	request.Header.Set("User-Agent", "pshell/"+Current)
	response, err := client.Do(request)
	if err != nil {
		return ""
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return ""
	}
	var body struct {
		Body string `json:"body"`
	}
	if err := json.NewDecoder(io.LimitReader(response.Body, maxFeedBytes)).Decode(&body); err != nil {
		return ""
	}
	return cutUTF8(body.Body, maxNotesBytes)
}

func checkFeeds(ctx context.Context, client *http.Client, mirrorFeed, githubFeed, goos, goarch string) (Release, error) {
	return checkFeedsPackage(ctx, client, mirrorFeed, githubFeed, goos, goarch, PackageArchive)
}

// checkFeedsPackage asks the mirror and, when it cannot answer, GitHub. Each
// one gets its own attempt timeout, so a mirror that stalls still leaves the
// fallback enough time to answer.
func checkFeedsPackage(ctx context.Context, client *http.Client, mirrorFeed, githubFeed, goos, goarch string, pkg Package) (Release, error) {
	mirrorCtx, cancelMirror := context.WithTimeout(ctx, feedAttemptTimeout)
	release, err := latestMirrorPackage(mirrorCtx, client, mirrorFeed, goos, goarch, pkg)
	cancelMirror()
	if err == nil {
		return release, nil
	}
	githubCtx, cancelGitHub := context.WithTimeout(ctx, feedAttemptTimeout)
	defer cancelGitHub()
	if fallback, fallbackErr := Latest(githubCtx, client, githubFeed); fallbackErr == nil || errors.Is(fallbackErr, ErrNoRelease) {
		return fallback, fallbackErr
	}
	return Release{}, err
}

// StableName is the name the mirror gives the package of a platform, or "" for
// a platform that has none: the three systems the release builds for, on the
// architectures it builds for.
func StableName(goos, goarch string) string {
	switch {
	case goos == "darwin" && (goarch == "arm64" || goarch == "amd64"):
		return "pshell-darwin-" + goarch + ".zip"
	case goos == "linux" && (goarch == "arm64" || goarch == "amd64"):
		return "pshell-linux-" + goarch + ".tar.gz"
	case goos == "windows" && (goarch == "arm64" || goarch == "amd64"):
		return "pshell-windows-" + goarch + "-setup.exe"
	}
	return ""
}

// StableNamePackage names a DEB only for the architectures we publish.
func StableNamePackage(goos, goarch string, pkg Package) string {
	if pkg == PackagePortable {
		if goos == "windows" && (goarch == "arm64" || goarch == "amd64") {
			return "pshell-windows-" + goarch + ".zip"
		}
		return ""
	}
	if pkg == PackageDeb {
		if goos == "linux" && (goarch == "arm64" || goarch == "amd64") {
			return "pshell_" + goarch + ".deb"
		}
		return ""
	}
	return StableName(goos, goarch)
}

const maxAssetBytes = 1 << 29

var (
	tagPattern    = regexp.MustCompile(`^v[0-9]+(\.[0-9]+){0,2}$`)
	sha256Pattern = regexp.MustCompile(`^[0-9a-f]{64}$`)
)

// LatestMirror reads the mirror's latest.json at feed. The package URL is built
// from the feed's own address and the release tag, never taken from the file,
// so the answer cannot send a download to another host.
func LatestMirror(ctx context.Context, client *http.Client, feed, goos, goarch string) (Release, error) {
	return latestMirrorPackage(ctx, client, feed, goos, goarch, PackageArchive)
}

func latestMirrorPackage(ctx context.Context, client *http.Client, feed, goos, goarch string, pkg Package) (Release, error) {
	if !IsLoopbackEndpoint(feed) {
		return Release{}, ErrOfflineDisabled
	}
	client = LoopbackClient(client, 15*time.Second)
	base, err := url.Parse(feed)
	if err != nil || base.Scheme != "https" || base.Host == "" {
		return Release{}, errors.New("update: the mirror feed is not an https address")
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, feed, nil)
	if err != nil {
		return Release{}, err
	}
	request.Header.Set("User-Agent", "pshell/"+Current)
	response, err := client.Do(request)
	if err != nil {
		return Release{}, err
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return Release{}, fmt.Errorf("update: the mirror answered %s", response.Status)
	}
	var body struct {
		Version string `json:"version"`
		Tag     string `json:"tag"`
		Source  string `json:"source"`
		Notes   string `json:"notes"`
		Files   []struct {
			Name      string `json:"name"`
			Size      int64  `json:"size"`
			SHA256    string `json:"sha256"`
			Signature string `json:"signature"`
		} `json:"files"`
	}
	if err := json.NewDecoder(io.LimitReader(response.Body, maxFeedBytes)).Decode(&body); err != nil {
		return Release{}, fmt.Errorf("update: reading the mirror feed: %w", err)
	}
	if _, ok := parse(body.Version); !ok || body.Tag != "v"+body.Version || !tagPattern.MatchString(body.Tag) {
		return Release{}, errors.New("update: the mirror feed has no usable version")
	}
	if !strings.HasPrefix(body.Source, "https://") {
		return Release{}, errors.New("update: the release page is not an https address")
	}
	release := Release{
		Version: body.Version, URL: body.Source, Notes: cutUTF8(body.Notes, maxNotesBytes),
		PlatformPackageChecked: true,
	}
	stable := StableNamePackage(goos, goarch, pkg)
	for _, file := range body.Files {
		if stable == "" || file.Name != stable {
			continue
		}
		if !sha256Pattern.MatchString(file.SHA256) || file.Size <= 0 || file.Size > maxAssetBytes {
			// The feed names this platform's file but nothing that could hold a
			// download to it. The list is there, the answer is not: calling the
			// release package-less would be the same wrong claim a bare page
			// fallback makes.
			release.PlatformPackageChecked = false
			break
		}
		name := strings.Replace(stable, "pshell-", "pshell-"+body.Version+"-", 1)
		if pkg == PackageDeb {
			name = "pshell_" + body.Version + "_" + goarch + ".deb"
		}
		pinned := url.URL{Scheme: "https", Host: base.Host, Path: "/releases/" + body.Tag + "/" + name}
		release.Asset = Asset{Name: name, URL: pinned.String(), SHA256: file.SHA256, Size: file.Size, Signature: validSignature(file.Signature)}
		break
	}
	return release, nil
}

// validSignature keeps a signature the app can use and drops anything that is
// not a base64 string of a sane length: a broken one is the same as none, and
// the download page still works.
func validSignature(signature string) string {
	if signature == "" || len(signature) > maxSignatureBytes {
		return ""
	}
	if _, err := base64.StdEncoding.DecodeString(signature); err != nil {
		return ""
	}
	return signature
}

// Newer reports whether latest is a later version than current. Either that is
// not a plain dotted number is "no".
func Newer(current, latest string) bool {
	a, okA := parse(strings.TrimPrefix(current, "v"))
	b, okB := parse(strings.TrimPrefix(latest, "v"))
	if !okA || !okB {
		return false
	}
	for index := range a {
		if a[index] != b[index] {
			return b[index] > a[index]
		}
	}
	return false
}

func parse(version string) (parts [3]int, ok bool) {
	fields := strings.Split(version, ".")
	if len(fields) == 0 || len(fields) > 3 {
		return parts, false
	}
	for index, field := range fields {
		number, err := strconv.Atoi(field)
		if err != nil || number < 0 || number > 1<<20 {
			return parts, false
		}
		parts[index] = number
	}
	return parts, true
}
