// Modified for pshell in 2026 under the Apache License, Version 2.0.

package workbench

import (
	"net/http"
	"reflect"
	"runtime/debug"
	"strings"
	"testing"

	"github.com/vivaui/viva/gfx"
	"pshell/internal/i18n"
	"pshell/internal/update"
)

func TestAboutBuildMetadataAndMissingInformation(t *testing.T) {
	for _, test := range []struct {
		name  string
		info  *debug.BuildInfo
		build string
	}{
		{name: "no build info"},
		{name: "no VCS settings", info: &debug.BuildInfo{}},
		{name: "release", info: &debug.BuildInfo{Settings: []debug.BuildSetting{
			{Key: "vcs.revision", Value: "429c5f54ea0b283e40c8dcfd7bc0d19300ba1fc8"},
			{Key: "vcs.time", Value: "2026-10-28T07:55:15Z"},
		}}, build: "429c5f5 · 2026-10-28"},
		{name: "revision without a date", info: &debug.BuildInfo{Settings: []debug.BuildSetting{
			{Key: "vcs.revision", Value: "123456789"},
			{Key: "vcs.time", Value: "invalid"},
		}}, build: "1234567"},
	} {
		t.Run(test.name, func(t *testing.T) {
			facts := readAboutFacts(test.info)
			if facts.build != test.build {
				t.Fatalf("build=%q, want %q", facts.build, test.build)
			}
			for _, language := range []i18n.Language{i18n.English, i18n.Chinese} {
				want := test.build
				if want == "" {
					want = i18n.For(language).About.BuildUnavailable
				}
				if got := facts.buildText(i18n.For(language).About); got != want {
					t.Fatalf("build text=%q, want %q", got, want)
				}
			}
			if test.build != "" && !strings.Contains(facts.copyText, "build: "+test.build+"\n") {
				t.Fatal("copied information lost the build identity")
			}
		})
	}
}

func TestAboutShowsTheBuildAndOpensTheCommunityLinks(t *testing.T) {
	state := newTestState(t, testOptions(t))
	var copied string
	state.options.SetClipboardText = func(value string) error { copied = value; return nil }
	var opened []string
	state.options.OpenURL = func(url string) error { opened = append(opened, url); return nil }

	state.Click(hitSettings)
	state.selectSettingsCategory(settingsAbout)
	var canvas gfx.Canvas
	state.Paint(&canvas, gfx.Size{Width: 1400, Height: 1200})
	var texts []string
	for _, text := range canvas.Texts() {
		texts = append(texts, text.Value)
	}

	about := state.messages.About
	if state.settingsCategoryName(settingsAbout) != about.Title {
		t.Fatalf("the category is named %q", state.settingsCategoryName(settingsAbout))
	}
	facts := aboutFacts()
	for _, want := range []string{about.Tagline, about.InfoTitle, about.UpdateTitle, about.UpdateDownload, about.UpdateDownloadAction, about.ProjectTitle, about.Repo, about.Issues, about.Docs, about.Viva, facts.versionText, facts.platform, facts.runtime} {
		if !contains(texts, want) {
			t.Errorf("the About page does not paint %q", want)
		}
	}
	for _, id := range []gfx.ID{hitAboutCopyInfo, hitSettingsUpdateDownloadSite, hitAboutIssues, hitAboutRepo, hitAboutDocs, hitAboutViva} {
		if _, ok := hitByID(&canvas, id); !ok {
			t.Errorf("the About page does not paint %d", id)
		}
	}

	state.Click(hitAboutCopyInfo)
	for _, want := range []string{"pshell " + facts.version, "platform: " + facts.platform, "runtime: " + facts.runtime} {
		if !strings.Contains(copied, want) {
			t.Errorf("the copied version info %q does not name %q", copied, want)
		}
	}
	if state.status != about.Copied {
		t.Errorf("copy status = %q", state.status)
	}
	canvas = gfx.Canvas{}
	state.Paint(&canvas, gfx.Size{Width: 1400, Height: 1200})
	if hit, ok := hitByID(&canvas, hitAboutCopyInfo); !ok || hit.Label != about.CopiedAction {
		t.Errorf("the copy button says %q after copying, want %q", hit.Label, about.CopiedAction)
	}
	// A new visit to the page asks again with the plain label.
	state.selectSettingsCategory(settingsGeneral)
	state.selectSettingsCategory(settingsAbout)
	canvas = gfx.Canvas{}
	state.Paint(&canvas, gfx.Size{Width: 1400, Height: 1200})
	if hit, ok := hitByID(&canvas, hitAboutCopyInfo); !ok || hit.Label != about.CopyAction {
		t.Errorf("the copy button says %q on a new visit, want %q", hit.Label, about.CopyAction)
	}

	for _, link := range []struct {
		id  gfx.ID
		url string
	}{
		{hitAboutIssues, aboutIssuesURL},
		{hitAboutRepo, aboutRepoURL},
		{hitAboutDocs, aboutUpstreamURL},
		{hitAboutViva, aboutVivaURL},
	} {
		opened = nil
		state.Click(link.id)
		if len(opened) != 1 || opened[0] != link.url {
			t.Errorf("%d opened %v, want %q", link.id, opened, link.url)
		}
	}
}

func TestAboutWebsiteIsSearchableAndOpensFromTheCard(t *testing.T) {
	options := testOptions(t)
	var opened string
	options.OpenURL = func(url string) error {
		opened = url
		return nil
	}
	state := newTestState(t, options)
	state.setLanguage(i18n.English)
	const label = "Official Website"
	searchSettings(t, state, label)
	for index, row := range state.settings.results[:state.settings.count] {
		if row.category == settingsAbout && row.label == label {
			state.Click(hitSettingsResultList.At(index))
			var canvas gfx.Canvas
			state.Paint(&canvas, gfx.Size{Width: 1400, Height: 1200})
			for _, hit := range canvas.Hits() {
				if hit.Label == label {
					state.Click(hit.ID)
					if opened != "https://pshell.liups.com" {
						t.Fatalf("website card opened %q", opened)
					}
					return
				}
			}
			t.Fatal("About did not paint the official website card")
		}
	}
	t.Fatal("settings search did not find the official website")
}

// The update section is a way to the official download page, not a check: this
// build never asks a release feed, so the controls that only ever answered
// "disabled" are gone and pressing the entry only opens the browser.
func TestTheUpdateSectionOpensTheOfficialDownloadPageWithoutChecking(t *testing.T) {
	options := testOptions(t)
	var opened []string
	options.OpenURL = func(url string) error { opened = append(opened, url); return nil }
	// A release feed, so that a check asked for anywhere would have an answer
	// to give. The assertion below reads the state, not the answer: a check
	// marks the state before it asks the feed, so a check that was started is
	// already visible while its answer is still on its way.
	options.CheckUpdate = func(*http.Client) (update.Release, error) {
		return update.Release{}, nil
	}
	state := newTestState(t, options)
	state.setLanguage(i18n.English)
	openAboutSettings(state)
	var canvas gfx.Canvas
	state.Paint(&canvas, gfx.Size{Width: 1400, Height: 1200})
	var texts []string
	for _, text := range canvas.Texts() {
		texts = append(texts, text.Value)
	}

	about := state.messages.About
	if !contains(texts, about.UpdateDownload) || !contains(texts, about.UpdateDownloadAction) {
		t.Fatalf("the update section does not offer the download: %q", texts)
	}
	if !contains(texts, "SHA-256") {
		t.Error("the update section does not say how to check the package")
	}
	// The labels of the removed controls, which no longer exist in the
	// catalogue, must not come back either.
	for _, gone := range []string{"Check now", "Update source", "Check automatically"} {
		if contains(texts, gone) {
			t.Errorf("the update section still paints the removed control %q", gone)
		}
	}

	hit, ok := hitByID(&canvas, hitSettingsUpdateDownloadSite)
	if !ok {
		t.Fatal("the download entry is not painted")
	}
	if hit.Label != about.UpdateDownloadAction {
		t.Fatalf("the download entry says %q, want %q", hit.Label, about.UpdateDownloadAction)
	}
	state.Click(hitSettingsUpdateDownloadSite)
	if !reflect.DeepEqual(opened, []string{"https://pshell.liups.com/zh/download/"}) {
		t.Fatalf("opened %v, want the official download page", opened)
	}
	// The serial counts the checks that were started and never goes back, so
	// this reads a check that was asked for even when its answer is still on
	// its way.
	if state.update.checkSerial != 0 || state.update.checking {
		t.Fatalf("the update section started a release check: serial %d, checking %v",
			state.update.checkSerial, state.update.checking)
	}
	if state.update.available || state.update.release.Version != "" {
		t.Fatalf("the update section learned about a release: %+v", state.update.release)
	}
}
