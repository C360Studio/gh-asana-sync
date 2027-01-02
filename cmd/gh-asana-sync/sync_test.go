package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
)

const (
	asanaToken = "asana-secret"
	syncConfig = `version: 1
asana: {workspace_gid: 1, project_gid: 2}
filters: {sync_milestones: true, sync_releases: true, issues: {}}
mappings:
  correlation_field_gid: 5
  milestone_progress_field_gid: 6
  status_field: {custom_field_gid: 7, open_option_gid: 71, closed_option_gid: 72}
`
)

type gidRef struct {
	GID  string `json:"gid"`
	Name string `json:"name,omitempty"`
}

type fakeTask struct {
	name, subtype, section string
	done                   bool
	deps                   []string
	custom                 map[string]any
}

// fakeAsana keeps the one project 2 in memory, as Asana's API documentation
// describes it.
type fakeAsana struct {
	t             *testing.T
	sections      []gidRef
	tasks         map[string]*fakeTask
	next          int
	reads, writes int
	reject        func(method, path, body string) bool
}

func (a *fakeAsana) newGID() string { a.next++; return strconv.Itoa(a.next) }

func (a *fakeAsana) taskGIDs() []string {
	var gids []string
	for g := range a.tasks {
		gids = append(gids, g)
	}
	slices.Sort(gids) // all have three digits
	return gids
}

func (a *fakeAsana) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if got := r.Header.Get("Authorization"); got != "Bearer "+asanaToken {
		a.t.Errorf("Asana got Authorization %q", got)
	}
	reply := func(data any) { json.NewEncoder(w).Encode(map[string]any{"data": data}) }
	refuse := func(message string) {
		w.WriteHeader(http.StatusBadRequest)
		json.NewEncoder(w).Encode(map[string]any{"errors": []any{map[string]string{"message": message}}})
	}
	part := strings.Split(strings.Trim(r.URL.Path, "/"), "/")
	if r.Method == http.MethodGet {
		a.reads++
		switch r.URL.Path {
		case "/projects/2/sections":
			reply(append([]gidRef{}, a.sections...))
		case "/projects/2/custom_field_settings":
			fmt.Fprint(w, `{"data":[{"custom_field":{"gid":"5","resource_subtype":"text"}},
				{"custom_field":{"gid":"6","resource_subtype":"number","format":"percentage"}},
				{"custom_field":{"gid":"7","resource_subtype":"enum","enum_options":[{"gid":"71","enabled":true},{"gid":"72","enabled":true}]}}]}`)
		case "/projects/2/tasks":
			list := []any{}
			for _, gid := range a.taskGIDs() {
				t := a.tasks[gid]
				deps := []gidRef{}
				for _, d := range t.deps {
					deps = append(deps, gidRef{GID: d})
				}
				field := func(gid, part string, v any) map[string]any { return map[string]any{"gid": gid, part: v} }
				var option any
				if o, ok := t.custom["7"].(string); ok {
					option = gidRef{GID: o}
				}
				list = append(list, map[string]any{
					"gid": gid, "name": t.name, "completed": t.done, "resource_subtype": t.subtype, "dependencies": deps,
					"memberships": []any{map[string]any{"project": gidRef{GID: "2"}, "section": gidRef{GID: t.section}}},
					"custom_fields": []any{field("5", "text_value", t.custom["5"]), field("6", "number_value", t.custom["6"]),
						field("7", "enum_value", option)},
				})
			}
			reply(list)
		default:
			a.t.Errorf("unexpected read of %s", r.URL)
		}
		return
	}

	a.writes++
	var raw bytes.Buffer
	raw.ReadFrom(r.Body)
	if a.reject != nil && a.reject(r.Method, r.URL.Path, raw.String()) {
		refuse("refused, says " + asanaToken)
		return
	}
	var body struct {
		Data struct {
			Name         *string
			Completed    *bool
			Subtype      *string        `json:"resource_subtype"`
			Custom       map[string]any `json:"custom_fields"`
			Memberships  []struct{ Project, Section string }
			Task         string
			Dependencies []string
		}
	}
	if err := json.Unmarshal(raw.Bytes(), &body); err != nil {
		a.t.Error(err)
	}
	d := body.Data
	isSection := func(gid string) bool {
		return slices.ContainsFunc(a.sections, func(s gidRef) bool { return s.GID == gid })
	}
	set := func(t *fakeTask) {
		if d.Name != nil {
			t.name = *d.Name
		}
		if d.Completed != nil {
			t.done = *d.Completed
		}
		if d.Subtype != nil {
			t.subtype = *d.Subtype
		}
		for k, v := range d.Custom {
			t.custom[k] = v
		}
	}
	switch route := r.Method + " " + part[0] + " " + part[len(part)-1]; {
	case r.URL.Path == "/projects/2/sections":
		s := gidRef{a.newGID(), *d.Name}
		a.sections = append(a.sections, s)
		reply(s)
	case r.URL.Path == "/tasks":
		if len(d.Memberships) != 1 || d.Memberships[0].Project != "2" || !isSection(d.Memberships[0].Section) {
			refuse("bad membership")
			return
		}
		t := &fakeTask{subtype: "default_task", section: d.Memberships[0].Section, custom: map[string]any{}}
		set(t)
		gid := a.newGID()
		a.tasks[gid] = t
		reply(gidRef{GID: gid})
	case r.Method == http.MethodPut && part[0] == "sections" && isSection(part[1]):
		for i := range a.sections {
			if a.sections[i].GID == part[1] {
				a.sections[i].Name = *d.Name
			}
		}
		reply(struct{}{})
	case route == "POST sections addTask" && isSection(part[1]) && a.tasks[d.Task] != nil:
		a.tasks[d.Task].section = part[1]
		reply(struct{}{})
	case part[0] == "tasks" && a.tasks[part[1]] != nil:
		t := a.tasks[part[1]]
		for _, g := range d.Dependencies {
			if a.tasks[g] == nil {
				refuse("unknown dependency")
				return
			}
			t.deps = slices.DeleteFunc(t.deps, func(x string) bool { return x == g })
			if part[2] == "addDependencies" {
				t.deps = append(t.deps, g)
			}
		}
		if r.Method == http.MethodPut {
			set(t)
		}
		reply(struct{}{})
	default:
		refuse("unknown object")
	}
}

// String shows the tasks by section, one per line.
func (a *fakeAsana) String() string {
	var b strings.Builder
	for _, s := range a.sections {
		for _, gid := range a.taskGIDs() {
			t := a.tasks[gid]
			if t.section != s.GID {
				continue
			}
			fmt.Fprintf(&b, "%s | %s | done=%v status=%v progress=%v", s.Name, t.name, t.done, t.custom["7"], t.custom["6"])
			for _, d := range t.deps {
				fmt.Fprintf(&b, " <- %s", a.tasks[d].name)
			}
			b.WriteByte('\n')
		}
	}
	return b.String()
}

// world is a GitHub with the repository 42, o/app, and an Asana project.
type world struct {
	t                            *testing.T
	asana                        *fakeAsana
	asanaURL                     string
	issues, milestones, releases string            // JSON lists
	takenAt                      int               // the request from which o/app is another repository; 0 is never
	hidden                       bool              // GitHub answers 404
	asked                        []string          // GitHub paths
	env                          map[string]string // what the commands see
}

// What GitHub sends with every item, apart from what the tests set.
const (
	noDue   = `,"html_url":"u","due_on":null}`
	bare    = `,"html_url":"u","labels":[]}`
	release = `,"draft":false,"prerelease":false}`
)

func newWorld(t *testing.T) *world {
	t.Helper()
	w := &world{
		t:          t,
		asana:      &fakeAsana{t: t, next: 100, sections: []gidRef{{"90", "Backlog"}}, tasks: map[string]*fakeTask{}},
		milestones: `[{"number":1,"title":"v1","state":"open","open_issues":2,"closed_issues":2` + noDue + `]`,
		issues: `[{"number":1,"title":"One","state":"open","milestone":{"number":1}` + bare + `,
			{"number":2,"title":"Two","state":"open","milestone":{"number":1}` + bare + `,
			{"number":3,"title":"Three","state":"open","milestone":null` + bare + `]`,
		releases: `[]`,
	}
	srv := httptest.NewServer(w.asana)
	t.Cleanup(srv.Close)
	w.asanaURL = srv.URL
	gh := httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		if got := r.Header.Get("Authorization"); got != "Bearer gh-token" {
			t.Errorf("GitHub got Authorization %q", got)
		}
		w.asked = append(w.asked, r.URL.Path)
		if w.hidden {
			rw.WriteHeader(http.StatusNotFound)
			return
		}
		// A name stands for whoever has it at this request, an ID always for the same one.
		taken := w.takenAt > 0 && len(w.asked) >= w.takenAt
		id, rest, name := 42, "", "o/app"
		if taken {
			name = "o/moved"
		}
		if after, ok := strings.CutPrefix(r.URL.Path, "/repositories/42"); ok {
			rest = after
		} else if after, ok := strings.CutPrefix(r.URL.Path, "/repos/o/app"); ok {
			rest = after
			if taken {
				id, name = 99, "o/app"
			}
		} else if after, ok := strings.CutPrefix(r.URL.Path, "/repos/o/old"); ok { // as GitHub does after a rename
			http.Redirect(rw, r, "/repositories/42"+after, http.StatusMovedPermanently)
			return
		} else {
			t.Errorf("unexpected request %s", r.URL)
		}
		milestones, issues, releases := w.milestones, w.issues, w.releases
		if id == 99 {
			milestones, issues, releases = `[{"number":1,"title":"Other","state":"open","open_issues":0,"closed_issues":0`+noDue+`]`, `[]`, `[{"tag_name":"Other"`+release+`]`
		}
		switch rest {
		case "":
			fmt.Fprintf(rw, `{"id":%d,"full_name":%q}`, id, name)
		case "/issues":
			fmt.Fprint(rw, issues)
		case "/milestones":
			fmt.Fprint(rw, milestones)
		case "/releases":
			fmt.Fprint(rw, releases)
		default:
			var all []json.RawMessage
			json.Unmarshal([]byte(milestones), &all)
			for _, m := range all {
				if strings.HasPrefix(string(m), fmt.Sprintf(`{"number":%s,`, filepath.Base(r.URL.Path))) {
					rw.Write(m)
					return
				}
			}
			rw.WriteHeader(http.StatusNotFound)
		}
	}))
	t.Cleanup(gh.Close)
	dir := t.TempDir()
	config := filepath.Join(dir, "config.yaml")
	if err := os.WriteFile(config, []byte(syncConfig), 0o600); err != nil {
		t.Fatal(err)
	}
	w.env = map[string]string{
		"ASANA_PAT": asanaToken + "\n", "GITHUB_TOKEN": "gh-token", "GITHUB_API_URL": gh.URL, "GITHUB_REPOSITORY": "o/app",
		"GITHUB_STEP_SUMMARY": filepath.Join(dir, "summary.md"), "config": config,
	}
	return w
}

// run runs a command and returns the text of the step summary it added.
func (w *world) run(command string, args ...string) (code int, stdout, stderr, summary string) {
	w.t.Helper()
	os.Remove(w.env["GITHUB_STEP_SUMMARY"])
	w.asked, w.asana.reads, w.asana.writes = nil, 0, 0
	var out, errs bytes.Buffer
	code = syncProject(command, append([]string{"--config", w.env["config"]}, args...), w.asanaURL, func(k string) string { return w.env[k] }, &out, &errs)
	text, _ := os.ReadFile(w.env["GITHUB_STEP_SUMMARY"])
	for _, s := range []string{out.String(), errs.String(), string(text)} {
		if strings.Contains(s, asanaToken) {
			w.t.Errorf("the token is in the output: %s", s)
		}
	}
	return code, out.String(), errs.String(), string(text)
}

func (w *world) mustRun(command string, args ...string) (stdout, summary string) {
	w.t.Helper()
	code, stdout, stderr, summary := w.run(command, args...)
	if code != 0 || stderr != "" {
		w.t.Fatalf("%s: exit = %d, stderr = %q", command, code, stderr)
	}
	return stdout, summary
}

// event sets the event that the next event command reads.
func (w *world) event(name, action, rest string) {
	w.t.Helper()
	path := filepath.Join(filepath.Dir(w.env["config"]), "event.json")
	payload := fmt.Sprintf(`{"action":%q,"repository":{"id":42,"full_name":"o/app"},%s}`, action, rest)
	if err := os.WriteFile(path, []byte(payload), 0o600); err != nil {
		w.t.Fatal(err)
	}
	w.env["GITHUB_EVENT_NAME"], w.env["GITHUB_EVENT_PATH"] = name, path
}

func (w *world) wantProject(want string) {
	w.t.Helper()
	if got := w.asana.String(); got != want {
		w.t.Errorf("project:\n%swant:\n%s", got, want)
	}
}

func table(gates, issues string) string {
	return "| | Created | Updated | Unchanged |\n| --- | ---: | ---: | ---: |\n| Milestones | " + gates + " |\n| Issue tasks | " + issues + " |\n\n"
}

const synced = `Backlog | Three | done=false status=71 progress=<nil>
v1 | [Gate] app: v1 | done=false status=<nil> progress=0.5 <- One <- Two
v1 | One | done=false status=71 progress=<nil>
v1 | Two | done=false status=71 progress=<nil>
`

// spec: sync-commands / Reconcile command
// spec: sync-commands / Dry run
// spec: sync-commands / Command output
// spec: sync-commands / Step summary
func TestReconcileTwice(t *testing.T) {
	w := newWorld(t)
	const changes = `create_section "v1"
create_task "[Gate] app: v1"
create_task "One"
create_task "Two"
create_task "Three"
add_dependencies "[Gate] app: v1"
`
	stdout, summary := w.mustRun("reconcile", "--dry-run")
	if want := changes + "Dry run: 6 changes planned, nothing written.\n"; stdout != want {
		t.Errorf("dry run printed\n%swant\n%s", stdout, want)
	}
	const title = "### Asana sync\n\n"
	if want := title + "**Dry run:** these changes are planned, and nothing was written.\n\n" + table("1 | 0 | 0", "3 | 0 | 0"); summary != want {
		t.Errorf("summary = %s\nwant %s", summary, want)
	}
	if w.asana.writes != 0 || w.asana.reads != 3 {
		t.Errorf("dry run sent %d writes and %d reads", w.asana.writes, w.asana.reads)
	}

	stdout, summary = w.mustRun("reconcile")
	if want := changes + "6 changes made.\n"; stdout != want {
		t.Errorf("printed\n%swant\n%s", stdout, want)
	}
	if want := title + table("1 | 0 | 0", "3 | 0 | 0"); summary != want {
		t.Errorf("summary = %s\nwant %s", summary, want)
	}
	w.wantProject(synced)

	stdout, summary = w.mustRun("reconcile", "--json")
	if want := `{"dry_run":false,"changes":[],"warnings":[],"errors":[]}` + "\n"; stdout != want {
		t.Errorf("second run printed %s", stdout)
	}
	if want := title + table("0 | 0 | 1", "0 | 0 | 3"); summary != want {
		t.Errorf("summary = %s\nwant %s", summary, want)
	}
	if w.asana.writes != 0 {
		t.Errorf("second run sent %d writes", w.asana.writes)
	}
}

// spec: sync-commands / Event command
// spec: sync-commands / Events that need a full sync
func TestEvents(t *testing.T) {
	const (
		backlog = "Backlog | Three | done=false status=71 progress=<nil>\n"
		one     = "v1 | One | done=false status=71 progress=<nil>\n"
		two     = "v1 | Two | done=false status=71 progress=<nil>\n"
		stale   = `{"number":1,"title":"old","state":"open","open_issues":9,"closed_issues":0` + noDue
	)
	single := []string{"/repositories/42", "/repositories/42/milestones/1"}
	full := []string{"/repositories/42", "/repositories/42/issues", "/repositories/42/milestones", "/repositories/42/releases"}
	for _, tc := range []struct {
		name                string
		event, action, rest string
		change              func(*world)
		asked               []string
		want                string
	}{
		{"issue closed", "issues", "closed", `"issue":{"number":1,"title":"One","state":"closed","milestone":` + stale + bare,
			func(w *world) {
				w.milestones = `[{"number":1,"title":"v1","state":"open","open_issues":1,"closed_issues":3` + noDue + `]`
				w.issues = `[]` // reading these would complete every task
			}, single, backlog +
				"v1 | [Gate] app: v1 | done=false status=<nil> progress=0.75 <- Two\n" +
				"v1 | One | done=true status=72 progress=<nil>\n" + two},
		{"issue without a milestone", "issues", "edited", `"issue":{"number":3,"title":"Drei","state":"open","milestone":null` + bare, nil, nil,
			"Backlog | Drei | done=false status=71 progress=<nil>\n" + "v1 | [Gate] app: v1 | done=false status=<nil> progress=0.5 <- One <- Two\n" + one + two},
		{"milestone renamed", "milestone", "edited", `"milestone":` + stale,
			func(w *world) {
				w.milestones = `[{"number":1,"title":"v2","state":"open","open_issues":2,"closed_issues":2` + noDue + `]`
			}, single, backlog +
				"v2 | [Gate] app: v2 | done=false status=<nil> progress=0.5 <- One <- Two\n" + strings.ReplaceAll(one+two, "v1 |", "v2 |")},
		{"milestone deleted", "milestone", "deleted", `"milestone":{"number":1,"title":"v1","state":"open","open_issues":0,"closed_issues":0` + noDue,
			func(w *world) { w.milestones = `[]` }, nil, backlog +
				"v1 | [Gate] app: v1 | done=true status=<nil> progress=0 <- One <- Two\n" + one + two},
		{"milestone gone", "issues", "edited", `"issue":{"number":1,"title":"One","state":"open","milestone":` + stale + bare,
			func(w *world) {
				w.milestones = `[]`
				w.issues = strings.ReplaceAll(w.issues, `"milestone":{"number":1}`, `"milestone":null`)
			}, append(slices.Clone(single), full...),
			strings.ReplaceAll(one+two, "v1 |", "Backlog |") + backlog +
				"v1 | [Gate] app: v1 | done=true status=<nil> progress=0.5\n"},
		{"release", "release", "published", `"release":{"tag_name":"V1"` + release,
			func(w *world) { w.releases = `[{"tag_name":"V1"` + release + `]` }, full, strings.Replace(synced, "app: v1 | done=false", "app: v1 | done=true", 1)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			w := newWorld(t)
			w.mustRun("reconcile")
			w.wantProject(synced)
			if tc.change != nil {
				tc.change(w)
			}
			w.event(tc.event, tc.action, tc.rest)
			w.mustRun("event")
			if !slices.Equal(w.asked, tc.asked) {
				t.Errorf("asked GitHub for %q, want %q", w.asked, tc.asked)
			}
			w.wantProject(tc.want)
			w.mustRun("event")
			if w.asana.writes != 0 {
				t.Errorf("the same event again sent %d writes", w.asana.writes)
			}
		})
	}
}

// Another repository can take the name o/app before any request of a run. The run
// must go on with repository 42 and give the project the same state as without that.
//
// spec: sync-commands / Reconcile command
// spec: sync-commands / Event command
// spec: sync-commands / Events that need a full sync
// spec: planner / Permanent task identity
func TestNameTakenByAnother(t *testing.T) {
	const (
		milestone = `{"number":1,"title":"v1","state":"open","open_issues":2,"closed_issues":2` + noDue
		issue     = `"issue":{"number":1,"title":"One","state":"open","milestone":` + milestone + bare
		noV1      = `[{"number":2,"title":"v2","state":"closed","open_issues":0,"closed_issues":0` + noDue + `]`
	)
	for _, tc := range []struct {
		name, event, action, rest string
		milestones                string // when they differ from what was synced before
		requests                  int
	}{
		{name: "reconcile", requests: 4},
		{name: "release", event: "release", action: "published", rest: `"release":{"tag_name":"v9"` + release, requests: 4},
		{name: "milestone", event: "milestone", action: "edited", rest: `"milestone":` + milestone, requests: 2},
		{name: "issue", event: "issues", action: "edited", rest: issue, requests: 2},
		{name: "milestone gone", event: "issues", action: "edited", rest: issue, milestones: noV1, requests: 6},
	} {
		run := func(t *testing.T, takenAt int) (project string, writes int) {
			w := newWorld(t)
			w.env["GITHUB_REPOSITORY_ID"] = "42" // as GitHub Actions sets it, beside the name
			w.mustRun("reconcile")
			if tc.milestones != "" {
				w.milestones = tc.milestones
			}
			w.takenAt = takenAt
			if tc.event == "" {
				w.mustRun("reconcile")
			} else {
				w.event(tc.event, tc.action, tc.rest)
				w.mustRun("event")
			}
			if len(w.asked) != tc.requests {
				t.Errorf("sent %d GitHub requests, want %d: %q", len(w.asked), tc.requests, w.asked)
			}
			return w.asana.String(), w.asana.writes
		}
		want, wantWrites := run(t, 0)
		if tc.milestones == "" && (want != synced || wantWrites != 0) {
			t.Fatalf("%s: the project changed without a reason:\n%s", tc.name, want)
		}
		for at := 1; at <= tc.requests; at++ {
			t.Run(fmt.Sprintf("%s, request %d", tc.name, at), func(t *testing.T) {
				got, writes := run(t, at)
				// The gate follows the repository's new name if that was known in time.
				got = strings.ReplaceAll(got, "[Gate] moved:", "[Gate] app:")
				if got != want {
					t.Errorf("project:\n%swant:\n%s", got, want)
				}
				if tc.milestones == "" && at > 1 && writes != 0 {
					t.Errorf("sent %d writes", writes)
				}
			})
		}
	}
}

// spec: sync-commands / Event command
// spec: planner / Permanent task identity
func TestRenamedRepository(t *testing.T) {
	w := newWorld(t)
	w.mustRun("reconcile")
	w.takenAt = 1 // now o/moved
	w.event("milestone", "edited", `"milestone":{"number":1,"title":"v1","state":"open","open_issues":2,"closed_issues":2`+noDue)
	w.mustRun("event")
	w.wantProject(strings.ReplaceAll(synced, "] app:", "] moved:"))

	w = newWorld(t)
	w.mustRun("reconcile", "--repo", "o/old") // redirected
	w.wantProject(synced)
}

// A typed name wins over the ID of the repository that a workflow runs in.
//
// spec: sync-commands / Reconcile command
func TestTypedRepository(t *testing.T) {
	for _, id := range []string{"99", "junk"} {
		w := newWorld(t)
		w.env["GITHUB_REPOSITORY_ID"], w.env["GITHUB_REPOSITORY"] = id, "other/repo"
		w.mustRun("reconcile", "--repo", "o/app")
		w.wantProject(synced)
	}
	// Without a name, the ID is enough.
	w := newWorld(t)
	w.env["GITHUB_REPOSITORY_ID"], w.env["GITHUB_REPOSITORY"] = "42", ""
	w.mustRun("reconcile")
	w.wantProject(synced)
}

// Nothing may be cleared in Asana because GitHub's data lacks it.
//
// spec: github / Incomplete items
func TestIncompleteData(t *testing.T) {
	for _, tc := range []struct {
		name, event, action, rest string // no event is a full sync
		change                    func(*world)
		want                      string
	}{
		{name: "issue event", event: "issues", action: "edited", rest: `"issue":{"number":1}`, want: "issue 1 has no title"},
		{name: "issue event without labels", event: "issues", action: "edited",
			rest: `"issue":{"number":1,"title":"One","html_url":"u","state":"open","milestone":{"number":1}}`, want: "issue 1 has no labels"},
		{name: "deleted milestone", event: "milestone", action: "deleted", rest: `"milestone":{"number":1}`, want: "milestone 1 has no title"},
		{name: "milestone read for an event", event: "issues", action: "edited",
			rest:   `"issue":{"number":1,"title":"One","state":"open","milestone":{"number":1}` + bare,
			change: func(w *world) { w.milestones = `[{"number":1,"state":"open"}]` }, want: "milestone 1 has no title"},
		{name: "issue list", change: func(w *world) { w.issues = `[{"number":1}]` }, want: "issue 1 has no title"},
		{name: "milestone list", change: func(w *world) { w.milestones = `[{"number":1}]` }, want: "milestone 1 has no title"},
		{name: "release list", change: func(w *world) { w.releases = `[{"tag_name":"v1","draft":false}]` }, want: `release "v1" has no prerelease flag`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			w := newWorld(t)
			w.mustRun("reconcile")
			if tc.change != nil {
				tc.change(w)
			}
			command := "reconcile"
			if tc.event != "" {
				command = "event"
				w.event(tc.event, tc.action, tc.rest)
			}
			code, stdout, stderr, _ := w.run(command)
			if code != 1 || stdout != "" || !strings.Contains(stderr, tc.want) || w.asana.writes != 0 {
				t.Errorf("exit = %d, stdout = %q, stderr = %q, %d writes", code, stdout, stderr, w.asana.writes)
			}
			w.wantProject(synced)
		})
	}
}

// spec: sync-commands / Event command
func TestUnhandledEvent(t *testing.T) {
	w := newWorld(t)
	w.event("issues", "pinned", `"issue":{"number":1}`)
	stdout, summary := w.mustRun("event")
	if stdout != "0 changes made.\n" || summary != "" || len(w.asked)+w.asana.reads+w.asana.writes != 0 {
		t.Errorf("stdout = %q, summary = %q, %d GitHub and %d Asana requests", stdout, summary, len(w.asked), w.asana.reads+w.asana.writes)
	}
}

// spec: sync-commands / Events that need a full sync
func TestEventWithoutAccess(t *testing.T) {
	w := newWorld(t)
	w.mustRun("reconcile")
	w.hidden = true
	w.event("milestone", "edited", `"milestone":{"number":1,"title":"v1","state":"open","open_issues":2,"closed_issues":2`+noDue)
	code, stdout, stderr, _ := w.run("event")
	if code != 1 || stdout != "" || !strings.Contains(stderr, "not found") || w.asana.writes != 0 {
		t.Errorf("exit = %d, stdout = %q, stderr = %q, %d writes", code, stdout, stderr, w.asana.writes)
	}
	w.wantProject(synced)
}

// spec: sync-commands / Command output
// spec: sync-commands / Failed changes
// spec: sync-commands / The Asana token stays secret
func TestFailureHalfway(t *testing.T) {
	w := newWorld(t)
	w.asana.reject = func(_, _, body string) bool { return strings.Contains(body, "[Gate]") }
	code, stdout, stderr, summary := w.run("reconcile", "--json")
	const reason = `create_task "[Gate] app: v1": asana: POST /tasks: 400 Bad Request: refused, says [token]`
	var got struct {
		Changes []struct{ Op, ID, Name string }
		Errors  []string
	}
	if err := json.Unmarshal([]byte(stdout), &got); err != nil {
		t.Fatal(err)
	}
	if code != 1 || len(got.Changes) != 1 || got.Changes[0].Name != "v1" || got.Changes[0].ID != "101" || !slices.Equal(got.Errors, []string{reason}) {
		t.Errorf("exit = %d, stdout = %s", code, stdout)
	}
	if stderr != "error: "+reason+"\n" || !strings.HasSuffix(summary, table("0 | 0 | 0", "0 | 0 | 0")+"```text\nerror: "+reason+"\n```\n\n") {
		t.Errorf("stderr = %q\nsummary = %s", stderr, summary)
	}
	w.asana.reject = nil
	w.mustRun("reconcile")
	if got := w.asana.String(); got != synced {
		t.Errorf("the next run did not repair the project:\n%s", got)
	}
}

// spec: sync-commands / Command output
// spec: sync-commands / Step summary
// spec: sync-commands / The Asana token stays secret
func TestWarnings(t *testing.T) {
	w := newWorld(t)
	w.issues = `[{"number":1,"title":"` + "```\\n# " + asanaToken + `","state":"open","milestone":null` + bare + `]`
	w.mustRun("reconcile")
	// Someone links the task to 30 others, and then it joins the milestone.
	for _, task := range w.asana.tasks {
		if task.custom["5"] == "42#issue:1" {
			for range 30 {
				gid := w.asana.newGID()
				w.asana.tasks[gid] = &fakeTask{name: "x", section: "90"}
				task.deps = append(task.deps, gid)
			}
		}
	}
	w.issues = strings.Replace(w.issues, `"milestone":null`, `"milestone":{"number":1}`, 1)
	code, _, stderr, summary := w.run("reconcile")
	if code != 0 || !strings.HasPrefix(stderr, "warning: task ") || strings.Count(stderr, "\n") != 1 || !strings.Contains(stderr, `"`+"```"+`\n# [token]"`) {
		t.Errorf("exit = %d, stderr = %q", code, stderr)
	}
	if !strings.HasSuffix(summary, "```text\n"+stderr+"```\n\n") {
		t.Errorf("summary = %s", summary)
	}

	w.env["GITHUB_STEP_SUMMARY"] = t.TempDir()
	os.WriteFile(filepath.Join(w.env["GITHUB_STEP_SUMMARY"], "x"), nil, 0o600) // so that run cannot remove it
	if code, _, stderr, _ := w.run("reconcile"); code != 0 || !strings.Contains(stderr, "warning: the step summary was not written: ") {
		t.Errorf("exit = %d, stderr = %q", code, stderr)
	}
}

// spec: sync-commands / Step summary
func TestSummaryIsAppended(t *testing.T) {
	path := filepath.Join(t.TempDir(), "summary.md")
	if err := os.WriteFile(path, []byte("before\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	w := newWorld(t)
	var out bytes.Buffer
	w.env["GITHUB_STEP_SUMMARY"] = path
	if code := syncProject("reconcile", []string{"--config", w.env["config"]}, w.asanaURL, func(k string) string { return w.env[k] }, &out, &out); code != 0 {
		t.Fatal(out.String())
	}
	if text, _ := os.ReadFile(path); !strings.HasPrefix(string(text), "before\n### Asana sync\n") {
		t.Errorf("summary = %s", text)
	}
}

// spec: sync-commands / Command output
// spec: sync-commands / Reconcile command
// spec: sync-commands / The Asana token stays secret
func TestSyncStopsEarly(t *testing.T) {
	for _, tc := range []struct {
		name, command string
		args          []string
		env           map[string]string
		code          int
		stderr        string // its start
	}{
		{"no repository", "reconcile", nil, map[string]string{"GITHUB_REPOSITORY": ""}, 2, "--repo is required"},
		{"empty repository", "reconcile", []string{"--repo", ""}, map[string]string{"GITHUB_REPOSITORY_ID": "42"}, 2, "--repo is required"},
		{"ID is no number", "reconcile", nil, map[string]string{"GITHUB_REPOSITORY_ID": "o/app"}, 2, "GITHUB_REPOSITORY_ID must be"},
		{"ID is zero", "reconcile", nil, map[string]string{"GITHUB_REPOSITORY_ID": "0"}, 2, "GITHUB_REPOSITORY_ID must be"},
		{"ID is negative", "reconcile", nil, map[string]string{"GITHUB_REPOSITORY_ID": "-42"}, 2, "GITHUB_REPOSITORY_ID must be"},
		{"no event", "event", nil, nil, 2, "GITHUB_EVENT_NAME and GITHUB_EVENT_PATH must be set"},
		{"extra argument", "reconcile", []string{asanaToken}, nil, 2, `unexpected argument "[token]"`},
		{"repo on event", "event", []string{"--repo", "o/app"}, nil, 2, "flag provided but not defined"},
		{"no token", "reconcile", nil, map[string]string{"ASANA_PAT": " \n"}, 1, "ASANA_PAT is not set"},
		{"no config", "reconcile", []string{"--config", "none.yaml"}, nil, 1, "open none.yaml"},
		{"no payload", "event", nil, map[string]string{"GITHUB_EVENT_NAME": "issues", "GITHUB_EVENT_PATH": "none.json"}, 1, "open none.json"},
		{"help", "event", []string{"-h"}, nil, 0, "Usage of event"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			w := newWorld(t)
			for k, v := range tc.env {
				w.env[k] = v
			}
			code, stdout, stderr, summary := w.run(tc.command, tc.args...)
			if code != tc.code || stdout != "" || summary != "" || !strings.HasPrefix(stderr, tc.stderr) {
				t.Errorf("exit = %d, stdout = %q, stderr = %q", code, stdout, stderr)
			}
			if len(w.asked)+w.asana.reads+w.asana.writes != 0 {
				t.Error("a request was sent")
			}
		})
	}
	w := newWorld(t)
	w.asana.sections = nil
	w.env["GITHUB_REPOSITORY"] = "other/repo"
	w.mustRun("reconcile", "--repo", "o/app") // the flag wins
}
