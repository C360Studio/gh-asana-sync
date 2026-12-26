package github

import (
	"encoding/json"
	"os"
	"reflect"
	"strings"
	"testing"
)

func readFixture(t *testing.T, name string) []byte {
	t.Helper()
	data, err := os.ReadFile("testdata/events/" + name + ".json")
	if err != nil {
		t.Fatal(err)
	}
	return data
}

const (
	repoURL      = "https://github.com/Codertocat/Hello-World"
	issueTitle   = "Spelling error in the README file"
	milestoneURL = repoURL + "/milestone/1"
)

// spec: github / Webhook event parsing
// spec: github / Normalized GitHub state
func TestParseEventFixtures(t *testing.T) {
	issue := func(closed bool, labels []string, milestone int) *Issue {
		return &Issue{Number: 1, Title: issueTitle, URL: repoURL + "/issues/1", Closed: closed, Labels: labels, Milestone: milestone}
	}
	milestone := func(closed bool, open int) *Milestone {
		return &Milestone{Number: 1, Title: "v1.0", URL: milestoneURL, Closed: closed, DueOn: "2019-05-23", OpenIssues: open}
	}
	bug := []string{"bug"}
	tests := []struct {
		fixture, name, action string
		milestone             *Milestone
		issue                 *Issue
		release               *Release
	}{
		{"milestone_created", "milestone", "created", milestone(false, 0), nil, nil},
		{"milestone_edited", "milestone", "edited", milestone(false, 0), nil, nil},
		{"milestone_closed", "milestone", "closed", milestone(true, 0), nil, nil},
		{"milestone_opened", "milestone", "opened", milestone(false, 0), nil, nil},
		{"milestone_deleted", "milestone", "deleted", milestone(true, 0), nil, nil},
		// The issues below sit in a closed milestone that has 1 open issue.
		{"issues_opened", "issues", "opened", milestone(true, 1), issue(false, bug, 1), nil},
		{"issues_edited", "issues", "edited", milestone(true, 1), issue(false, bug, 1), nil},
		{"issues_closed", "issues", "closed", milestone(true, 1), issue(true, bug, 1), nil},
		{"issues_reopened", "issues", "reopened", milestone(true, 1), issue(false, bug, 1), nil},
		{"issues_labeled", "issues", "labeled", milestone(true, 1), issue(false, bug, 1), nil},
		{"issues_unlabeled", "issues", "unlabeled", nil, issue(false, bug, 0), nil},
		{"issues_milestoned", "issues", "milestoned", milestone(true, 1), issue(false, bug, 1), nil},
		{"issues_demilestoned", "issues", "demilestoned", milestone(true, 1), issue(false, bug, 0), nil},
		// A pull request changes the milestone's counts but is not an issue.
		{"issues_milestoned_pull_request", "issues", "milestoned", milestone(true, 1), nil, nil},
		{"issues_demilestoned_pull_request", "issues", "demilestoned", milestone(true, 1), nil, nil},
		{"release_published", "release", "published", nil, nil, &Release{Tag: "0.0.1", URL: repoURL + "/releases/tag/0.0.1"}},
	}
	for _, tt := range tests {
		t.Run(tt.fixture, func(t *testing.T) {
			got, handled, err := ParseEvent(tt.name, readFixture(t, tt.fixture))
			if err != nil || !handled {
				t.Fatalf("handled = %v, err = %v; want handled", handled, err)
			}
			want := EventEnvelope{Name: tt.name, Action: tt.action, Repo: "Codertocat/Hello-World",
				Milestone: tt.milestone, Issue: tt.issue, Release: tt.release}
			if !reflect.DeepEqual(got, want) {
				g, _ := json.Marshal(got)
				w, _ := json.Marshal(want)
				t.Errorf("got  %s\nwant %s", g, w)
			}
		})
	}
}

// spec: github / Unhandled events and damaged payloads
func TestParseEventNotHandled(t *testing.T) {
	tests := []struct{ desc, name, payload string }{
		{"action outside the list", "issues", string(readFixture(t, "issues_pinned"))},
		{"release action outside the list", "release", `{"action":"deleted"}`},
		{"event outside the list", "push", `{"ref":"refs/heads/main"}`},
		{"pull request without a milestone", "issues", `{"action":"labeled","repository":{"full_name":"o/r"},"issue":{"number":2,"pull_request":{}}}`},
	}
	for _, tt := range tests {
		t.Run(tt.desc, func(t *testing.T) {
			env, handled, err := ParseEvent(tt.name, []byte(tt.payload))
			if handled || err != nil || env != (EventEnvelope{}) {
				t.Errorf("got %+v, %v, %v; want an empty envelope, not handled, no error", env, handled, err)
			}
		})
	}
}

// spec: github / Unhandled events and damaged payloads
func TestParseEventDamaged(t *testing.T) {
	const repo = `"repository":{"full_name":"o/r"}`
	tests := []struct{ desc, name, payload, want string }{
		{"empty file", "issues", ``, "JSON"},
		{"cut short", "issues", `{"action":"opened",`, "JSON"},
		{"no action", "issues", `{` + repo + `}`, "no action"},
		{"no issue", "issues", `{"action":"opened",` + repo + `}`, "no issue number"},
		{"issue without number", "issues", `{"action":"opened","issue":{},` + repo + `}`, "no issue number"},
		{"issue milestone without number", "issues", `{"action":"opened","issue":{"number":1,"milestone":{}},` + repo + `}`, "no milestone number"},
		{"no milestone", "milestone", `{"action":"closed",` + repo + `}`, "no milestone"},
		{"milestone without number", "milestone", `{"action":"closed","milestone":{},` + repo + `}`, "no milestone number"},
		{"no release", "release", `{"action":"published",` + repo + `}`, "no release tag"},
		{"release without tag", "release", `{"action":"published","release":{},` + repo + `}`, "no release tag"},
		{"no repository", "issues", `{"action":"opened","issue":{"number":1}}`, "no repository name"},
	}
	for _, tt := range tests {
		t.Run(tt.desc, func(t *testing.T) {
			env, handled, err := ParseEvent(tt.name, []byte(tt.payload))
			if err == nil || !strings.Contains(err.Error(), tt.want) || !strings.HasPrefix(err.Error(), tt.name) {
				t.Errorf("err = %v; want one starting with %q and naming %q", err, tt.name, tt.want)
			}
			if handled || env != (EventEnvelope{}) {
				t.Errorf("got %+v, %v with the error", env, handled)
			}
		})
	}
}
