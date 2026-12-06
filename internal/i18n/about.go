// Modified for pshell in 2026 under the Apache License, Version 2.0.

package i18n

// AboutMessages are the texts of the About page of the settings: the
// application's version, where to talk about it and where it is developed.
type AboutMessages struct {
	Title string // the settings category, and the page's title

	Tagline string

	// The facts of the build. BuildUnavailable stands in for the commit when
	// this copy was built without one.
	InfoTitle        string
	Version          string
	Platform         string
	Build            string
	BuildUnavailable string
	Runtime          string

	// The update controls sit beside those facts, because they act on the copy
	// the facts describe.
	UpdateTitle string

	// This build never asks a release feed whether a newer version exists, so
	// the update group says so and sends the user to the official download
	// page instead of pretending to check.
	UpdateDownload       string // the row's name
	UpdateOffline        string // what the row says about this build
	UpdateDownloadAction string // the button's label

	// Copying those facts for a bug report.
	CopyRow         string
	CopyDescription string
	CopyAction      string
	CopiedAction    string // the button's label once the facts are on the clipboard
	Copied          string

	// Where to report issues and find project / upstream repositories.
	CommunityTitle    string
	Issues            string
	IssuesDescription string
	ProjectTitle      string
	Repo              string
	RepoDescription   string
	Docs              string
	DocsDescription   string

	Website            string
	WebsiteDescription string

	// Viva is the desktop framework pshell is built on, listed with the project
	// like the repository and upstream attribution.
	Viva            string
	VivaDescription string
	Join            string
	Open            string
}
