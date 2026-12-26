// Package github reads milestones, issues and releases from GitHub, either from
// a GitHub Actions event or from the REST API.
package github

import (
	"errors"
	"time"
)

// RepoState is everything the sync needs to know about one repository.
type RepoState struct {
	RepoID     int64  // stays the same when the repository is renamed or moved
	Repo       string // full name, spelled as GitHub spells it
	Milestones []Milestone
	Issues     []Issue // no pull requests
	Releases   []Release
}

// Milestone is a GitHub milestone. Its counts include pull requests.
type Milestone struct {
	Number       int
	Title        string
	URL          string
	Closed       bool
	DueOn        string // YYYY-MM-DD, or empty
	OpenIssues   int
	ClosedIssues int
}

// Issue is a GitHub issue. Labels compare with strings.EqualFold.
type Issue struct {
	Number    int
	Title     string
	URL       string
	Closed    bool
	Labels    []string
	Milestone int // milestone number, or 0
}

// Release is a published GitHub release.
type Release struct {
	Tag        string
	Name       string
	URL        string
	Prerelease bool
}

// The api types are GitHub's JSON, which events and API replies share. JSON that
// lacks a field decodes without error, so check finds an item that cannot be
// told from others; it must pass before normalize.

type apiRepo struct {
	ID       int64  `json:"id"`
	FullName string `json:"full_name"`
}

func (r apiRepo) check() error {
	if r.FullName == "" {
		return errors.New("the repository has no name")
	}
	if r.ID <= 0 {
		return errors.New("the repository has no ID")
	}
	return nil
}

type apiMilestone struct {
	Number       int        `json:"number"`
	Title        string     `json:"title"`
	HTMLURL      string     `json:"html_url"`
	State        string     `json:"state"`
	DueOn        *time.Time `json:"due_on"`
	OpenIssues   int        `json:"open_issues"`
	ClosedIssues int        `json:"closed_issues"`
}

func (m apiMilestone) check() error {
	if m.Number <= 0 {
		return errors.New("a milestone has no number")
	}
	return nil
}

func (m apiMilestone) normalize() Milestone {
	out := Milestone{
		Number:       m.Number,
		Title:        m.Title,
		URL:          m.HTMLURL,
		Closed:       m.State == "closed",
		OpenIssues:   m.OpenIssues,
		ClosedIssues: m.ClosedIssues,
	}
	if m.DueOn != nil {
		// GitHub stores the chosen day as a time from 00:00 to 08:00 UTC.
		out.DueOn = m.DueOn.UTC().Format(time.DateOnly)
	}
	return out
}

type apiIssue struct {
	Number  int    `json:"number"`
	Title   string `json:"title"`
	HTMLURL string `json:"html_url"`
	State   string `json:"state"`
	Labels  []struct {
		Name string `json:"name"`
	} `json:"labels"`
	Milestone   *apiMilestone `json:"milestone"`
	PullRequest *struct{}     `json:"pull_request"` // set only on pull requests
}

func (i apiIssue) check() error {
	if i.Number <= 0 {
		return errors.New("an issue has no number")
	}
	if i.Milestone != nil {
		return i.Milestone.check()
	}
	return nil
}

func (i apiIssue) normalize() Issue {
	out := Issue{Number: i.Number, Title: i.Title, URL: i.HTMLURL, Closed: i.State == "closed"}
	for _, l := range i.Labels {
		out.Labels = append(out.Labels, l.Name)
	}
	if i.Milestone != nil {
		out.Milestone = i.Milestone.Number
	}
	return out
}

type apiRelease struct {
	TagName    string `json:"tag_name"`
	Name       string `json:"name"`
	HTMLURL    string `json:"html_url"`
	Draft      bool   `json:"draft"`
	Prerelease bool   `json:"prerelease"`
}

// A draft may not have its tag yet. It passes so that a list holding one can be
// read; whoever calls check must not use a draft.
func (r apiRelease) check() error {
	if r.TagName == "" && !r.Draft {
		return errors.New("a release has no tag")
	}
	return nil
}

func (r apiRelease) normalize() Release {
	return Release{Tag: r.TagName, Name: r.Name, URL: r.HTMLURL, Prerelease: r.Prerelease}
}
