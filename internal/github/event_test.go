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
			want := EventEnvelope{Name: tt.name, Action: tt.action, RepoID: 186853002, Repo: "Codertocat/Hello-World",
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
		{"pull request without a milestone", "issues", `{"action":"labeled","repository":{"id":42,"full_name":"o/r"},"issue":{"number":2,"pull_request":{}}}`},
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
// spec: github / Permanent repository ID
func TestParseEventDamaged(t *testing.T) {
	const repo = `"repository":{"id":42,"full_name":"o/r"}`
	tests := []struct{ desc, name, payload, want string }{
		{"empty file", "issues", ``, "JSON"},
		{"cut short", "issues", `{"action":"opened",`, "JSON"},
		{"no action", "issues", `{` + repo + `}`, "no action"},
		{"no issue", "issues", `{"action":"opened",` + repo + `}`, "no issue"},
		{"issue without number", "issues", `{"action":"opened","issue":{},` + repo + `}`, "issue has no number"},
		{"issue milestone without number", "issues", `{"action":"opened","issue":{"number":1,"title":"T","html_url":"u","state":"open","labels":[],"milestone":{}},` + repo + `}`, "milestone has no number"},
		{"no milestone", "milestone", `{"action":"closed",` + repo + `}`, "no milestone"},
		{"milestone without number", "milestone", `{"action":"closed","milestone":{},` + repo + `}`, "milestone has no number"},
		{"no release", "release", `{"action":"published",` + repo + `}`, "no release"},
		{"release without tag", "release", `{"action":"published","release":{"draft":false,"prerelease":false},` + repo + `}`, "release has no tag"},
		{"untagged draft", "release", `{"action":"published","release":{"draft":true,"prerelease":false},` + repo + `}`, "still a draft"},
		{"tagged draft", "release", `{"action":"published","release":{"tag_name":"v1","draft":true,"prerelease":false},` + repo + `}`, "still a draft"},
		{"no repository", "issues", `{"action":"opened","issue":{"number":1}}`, "repository has no name"},
		{"repository without ID", "issues", `{"action":"opened","issue":{"number":1},"repository":{"full_name":"o/r"}}`, "repository has no ID"},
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

// An event sets only its own kind of item, whatever else the payload holds.
//
// spec: github / Webhook event parsing
func TestParseEventSetsOnlyItsKind(t *testing.T) {
	const payload = `,"repository":{"id":42,"full_name":"o/r"},"milestone":{"number":7` + milestoneRest + `},"issue":{"number":1` + issueRest + `},"release":{"tag_name":"v1"` + releaseRest + `}}`
	for name, want := range map[string]EventEnvelope{
		"milestone": {Name: "milestone", Action: "edited", RepoID: 42, Repo: "o/r", Milestone: &Milestone{Number: 7, Title: "T", URL: "u"}},
		"issues":    {Name: "issues", Action: "edited", RepoID: 42, Repo: "o/r", Issue: &Issue{Number: 1, Title: "T", URL: "u"}},
		"release":   {Name: "release", Action: "published", RepoID: 42, Repo: "o/r", Release: &Release{Tag: "v1"}},
	} {
		got, handled, err := ParseEvent(name, []byte(`{"action":"`+want.Action+`"`+payload))
		if err != nil || !handled || !reflect.DeepEqual(got, want) {
			t.Errorf("%s: got %+v, %v, %v; want %+v", name, got, handled, err, want)
		}
	}
}

// An issue or pull request that joins or leaves a milestone must say which one,
// or its counts would never be refreshed.
//
// spec: github / Webhook event parsing
// spec: github / Unhandled events and damaged payloads
// spec: github / Complete items without a value
func TestParseEventMilestoneChange(t *testing.T) {
	const lost = "does not say which milestone"
	const noNumber = "milestone has no number"
	tests := []struct {
		action, changed, current string // JSON of the two milestones
		want                     int    // affected milestone, or 0 for an error
		wantErr                  string
	}{
		{"demilestoned", `{"number":7}`, `null`, 7, ""},
		{"demilestoned", `{"number":7}`, `{"number":8}`, 7, ""}, // moved on to 8
		{"demilestoned", `null`, `null`, 0, lost},
		{"demilestoned", `null`, `{"number":8}`, 0, lost},
		{"demilestoned", `{"number":7}`, `{"number":7}`, 0, lost},
		{"demilestoned", `{}`, `null`, 0, noNumber},
		{"demilestoned", `{"number":7}`, `{}`, 0, noNumber},
		{"milestoned", `{"number":7}`, `{"number":7}`, 7, ""},
		{"milestoned", `null`, `null`, 0, lost},
		{"milestoned", `{"number":7}`, `null`, 0, lost},
		{"milestoned", `null`, `{"number":7}`, 0, lost},
		{"milestoned", `{"number":7}`, `{"number":8}`, 0, lost},
		{"milestoned", `{}`, `{"number":7}`, 0, noNumber},
		{"milestoned", `{"number":7}`, `{}`, 0, noNumber},
	}
	for _, tt := range tests {
		for kind, extra := range map[string]string{"issue": `,"title":"T","html_url":"u","state":"open","labels":[]`, "pull request": `,"pull_request":{}`} {
			t.Run(kind+" "+tt.action+" "+tt.changed+" "+tt.current, func(t *testing.T) {
				payload := `{"action":"` + tt.action + `","repository":{"id":42,"full_name":"o/r"},"milestone":` + tt.changed +
					`,"issue":{"number":1,"milestone":` + tt.current + extra + `}}`
				env, handled, err := ParseEvent("issues", []byte(payload))
				if tt.want == 0 {
					if err == nil || !strings.Contains(err.Error(), tt.wantErr) || handled || env != (EventEnvelope{}) {
						t.Errorf("got %+v, %v, %v; want only an error with %q", env, handled, err, tt.wantErr)
					}
					return
				}
				if err != nil || !handled || env.Milestone == nil || env.Milestone.Number != tt.want {
					t.Errorf("got %+v, %v, %v; want milestone %d", env, handled, err, tt.want)
				}
				if (env.Issue != nil) != (kind == "issue") {
					t.Errorf("Issue = %+v for a %s", env.Issue, kind)
				}
			})
		}
	}
}
