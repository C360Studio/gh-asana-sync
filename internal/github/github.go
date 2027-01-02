// Package github reads milestones, issues and releases from GitHub, either from
// a GitHub Actions event or from the REST API.
package github

import (
	"encoding/json"
	"errors"
	"fmt"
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
// lacks a field decodes without error, and a sync would take the missing value
// for an empty one and clear it in Asana. So check refuses an item that lacks a
// field the sync uses; it must pass before normalize.

// nullable tells a null, which GitHub sends for "none", from a missing field.
type nullable[T any] struct {
	sent  bool
	value *T
}

func (n *nullable[T]) UnmarshalJSON(data []byte) error {
	n.sent = true
	return json.Unmarshal(data, &n.value)
}

func checkState(state string) error {
	if state != "open" && state != "closed" {
		return fmt.Errorf("state %q is not open or closed", state)
	}
	return nil
}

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
	Number       int                 `json:"number"`
	Title        string              `json:"title"`
	HTMLURL      string              `json:"html_url"`
	State        string              `json:"state"`
	DueOn        nullable[time.Time] `json:"due_on"`
	OpenIssues   *int                `json:"open_issues"`
	ClosedIssues *int                `json:"closed_issues"`
}

// checkNumber is enough for a milestone that is only referred to.
func (m apiMilestone) checkNumber() error {
	if m.Number <= 0 {
		return errors.New("a milestone has no number")
	}
	return nil
}

func (m apiMilestone) check() error {
	if err := m.checkNumber(); err != nil {
		return err
	}
	missing := ""
	switch {
	case m.Title == "":
		missing = "title"
	case m.HTMLURL == "":
		missing = "html_url"
	case !m.DueOn.sent:
		missing = "due_on"
	case m.OpenIssues == nil:
		missing = "open_issues"
	case m.ClosedIssues == nil:
		missing = "closed_issues"
	}
	if missing != "" {
		return fmt.Errorf("milestone %d has no %s", m.Number, missing)
	}
	if err := checkState(m.State); err != nil {
		return fmt.Errorf("milestone %d: %w", m.Number, err)
	}
	return nil
}

func (m apiMilestone) normalize() Milestone {
	out := Milestone{
		Number: m.Number,
		Title:  m.Title,
		URL:    m.HTMLURL,
		Closed: m.State == "closed",
	}
	// One that is only referred to may have no counts.
	if m.OpenIssues != nil {
		out.OpenIssues = *m.OpenIssues
	}
	if m.ClosedIssues != nil {
		out.ClosedIssues = *m.ClosedIssues
	}
	if due := m.DueOn.value; due != nil {
		// GitHub stores the chosen day as a time from 00:00 to 08:00 UTC.
		out.DueOn = due.UTC().Format(time.DateOnly)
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
	Milestone   nullable[apiMilestone] `json:"milestone"`
	PullRequest *struct{}              `json:"pull_request"` // set only on pull requests
}

func (i apiIssue) check() error {
	if i.Number <= 0 {
		return errors.New("an issue has no number")
	}
	if m := i.Milestone.value; m != nil {
		if err := m.checkNumber(); err != nil {
			return err
		}
	}
	if i.PullRequest != nil {
		return nil // nothing else of it is used
	}
	missing := ""
	switch {
	case i.Title == "":
		missing = "title"
	case i.HTMLURL == "":
		missing = "html_url"
	case i.Labels == nil:
		missing = "labels"
	case !i.Milestone.sent:
		missing = "milestone"
	}
	if missing != "" {
		return fmt.Errorf("issue %d has no %s", i.Number, missing)
	}
	for _, l := range i.Labels {
		if l.Name == "" {
			return fmt.Errorf("issue %d has a label without a name", i.Number)
		}
	}
	if err := checkState(i.State); err != nil {
		return fmt.Errorf("issue %d: %w", i.Number, err)
	}
	return nil
}

func (i apiIssue) normalize() Issue {
	out := Issue{Number: i.Number, Title: i.Title, URL: i.HTMLURL, Closed: i.State == "closed"}
	for _, l := range i.Labels {
		out.Labels = append(out.Labels, l.Name)
	}
	if m := i.Milestone.value; m != nil {
		out.Milestone = m.Number
	}
	return out
}

type apiRelease struct {
	TagName    string `json:"tag_name"`
	Name       string `json:"name"`
	HTMLURL    string `json:"html_url"`
	Draft      *bool  `json:"draft"`
	Prerelease *bool  `json:"prerelease"`
}

func (r apiRelease) isDraft() bool { return r.Draft != nil && *r.Draft }

// A draft may not have its tag yet. It passes so that a list holding one can be
// read; whoever calls check must not use a draft.
func (r apiRelease) check() error {
	if r.TagName == "" && !r.isDraft() {
		return errors.New("a release has no tag")
	}
	if r.Draft == nil {
		return fmt.Errorf("release %q has no draft flag", r.TagName)
	}
	if r.Prerelease == nil {
		return fmt.Errorf("release %q has no prerelease flag", r.TagName)
	}
	return nil
}

func (r apiRelease) normalize() Release {
	return Release{Tag: r.TagName, Name: r.Name, URL: r.HTMLURL, Prerelease: *r.Prerelease}
}
