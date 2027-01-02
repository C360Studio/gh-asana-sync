package sync

import (
	"encoding/json"
	"fmt"
	"math/rand/v2"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/C360Studio/gh-asana-sync/internal/asana"
	"github.com/C360Studio/gh-asana-sync/internal/config"
	"github.com/C360Studio/gh-asana-sync/internal/github"
)

// testConfig switches everything on. Fields are 1 to 7, their options 10 times
// that and up.
func testConfig() *config.Config {
	return &config.Config{
		Filters: config.Filters{SyncMilestones: true, SyncReleases: true, Issues: &config.IssueFilter{ExcludeLabels: []string{"wontfix"}}},
		Mappings: config.Mappings{
			CorrelationFieldGID:       "1",
			RepoField:                 &config.RepoField{CustomFieldGID: "2", OptionGID: "20"},
			MilestoneProgressFieldGID: ptr("3"),
			GHURLFieldGID:             ptr("4"),
			StatusField: &config.StatusField{CustomFieldGID: "5", OpenOptionGID: "50", ClosedOptionGID: "51",
				InProgressLabel: ptr("doing"), InProgressOptionGID: ptr("52")},
			LabelFields: []config.LabelField{
				{CustomFieldGID: "6", Labels: map[string]string{"P1": "60", "P2": "61"}},
				{CustomFieldGID: "7", Labels: map[string]string{"bug": "70", "docs": "71", "defect": "70"}},
			},
		},
	}
}

func emptyProject() *asana.Snapshot {
	field := func(gid, typ, format string, options ...string) asana.CustomField {
		f := asana.CustomField{Ref: asana.Ref{GID: gid}, Type: typ, Format: format}
		for _, o := range options {
			f.EnumOptions = append(f.EnumOptions, asana.EnumOption{Ref: asana.Ref{GID: o}, Enabled: true})
		}
		return f
	}
	return &asana.Snapshot{
		Sections: []asana.Ref{{GID: "100", Name: "Backlog"}},
		CustomFields: []asana.CustomField{
			field("1", "text", ""), field("2", "enum", "", "20"), field("3", "number", "none"), field("4", "text", ""),
			field("5", "enum", "", "50", "51", "52"), field("6", "enum", "", "60", "61", "62"), field("7", "multi_enum", "", "70", "71", "72"),
		},
	}
}

func repo(milestones []github.Milestone, issues ...github.Issue) *github.RepoState {
	return &github.RepoState{RepoID: 9, Repo: "o/app", Milestones: milestones, Issues: issues}
}

func v1() []github.Milestone {
	return []github.Milestone{{Number: 1, Title: "v1", URL: "m1", DueOn: "2027-01-31", OpenIssues: 3, ClosedIssues: 1}}
}

func open(n, milestone int, labels ...string) github.Issue {
	return github.Issue{Number: n, Title: fmt.Sprint("Issue ", n), URL: fmt.Sprint("i", n), Milestone: milestone, Labels: labels}
}

func mustPlan(t *testing.T, cfg *config.Config, state *github.RepoState, complete bool, snap *asana.Snapshot) []Mutation {
	t.Helper()
	plan, _, err := Plan(cfg, state, complete, snap)
	if err != nil {
		t.Fatal(err)
	}
	return plan
}

func warnings(t *testing.T, cfg *config.Config, state *github.RepoState, complete bool, snap *asana.Snapshot) []string {
	t.Helper()
	_, w, err := Plan(cfg, state, complete, snap)
	if err != nil {
		t.Fatal(err)
	}
	return w
}

// sync plans, applies the plan and requires that nothing is left to do and that
// the next run repeats the warnings.
func sync(t *testing.T, cfg *config.Config, state *github.RepoState, complete bool, snap *asana.Snapshot) (*asana.Snapshot, []Mutation) {
	t.Helper()
	plan := mustPlan(t, cfg, state, complete, snap)
	after := apply(t, snap, plan)
	if again := mustPlan(t, cfg, state, complete, after); len(again) > 0 {
		t.Fatalf("second plan is not empty: %s\nfirst: %s", dump(again), dump(plan))
	}
	// A task the first run created is named by its GID in the next.
	if a, b := warnings(t, cfg, state, complete, snap), warnings(t, cfg, state, complete, after); len(a) != len(b) {
		t.Fatalf("warnings changed from %q to %q", a, b)
	}
	return after, plan
}

func dump(v any) string {
	b, _ := json.MarshalIndent(v, "", " ")
	return string(b)
}

// apply is a model of Asana as its API documentation describes it. It fails the
// test on what Asana would reject: unknown GIDs and too many links.
func apply(t *testing.T, before *asana.Snapshot, plan []Mutation) *asana.Snapshot {
	t.Helper()
	s := clone(before)
	made := map[string]string{} // placeholder -> GID
	next := 1000 + len(s.Tasks) + len(s.Sections)
	resolve := func(id string) string {
		if !strings.HasPrefix(id, "new:") {
			return id
		}
		if made[id] == "" {
			t.Fatalf("%q is used before it is created: %s", id, dump(plan))
		}
		return made[id]
	}
	create := func(id string) string {
		if !strings.HasPrefix(id, "new:") || made[id] != "" {
			t.Fatalf("bad or repeated placeholder %q", id)
		}
		next++
		made[id] = fmt.Sprint(next)
		return made[id]
	}
	section := func(id string) string {
		gid := resolve(id)
		if !slices.ContainsFunc(s.Sections, func(r asana.Ref) bool { return r.GID == gid }) {
			t.Fatalf("no section %q", id)
		}
		return gid
	}
	task := func(id string) *asana.Task {
		gid := resolve(id)
		i := slices.IndexFunc(s.Tasks, func(t asana.Task) bool { return t.GID == gid })
		if i < 0 {
			t.Fatalf("no task %q", id)
		}
		return &s.Tasks[i]
	}
	write := func(task *asana.Task, f *asana.TaskFields) {
		if f == nil || reflect.DeepEqual(*f, asana.TaskFields{}) {
			t.Fatalf("empty write: %s", dump(plan))
		}
		set(&task.Name, f.Name)
		set(&task.Completed, f.Completed)
		set(&task.DueOn, f.DueOn)
		set(&task.ResourceSubtype, f.ResourceSubtype)
		for gid, v := range f.CustomFields {
			i := slices.IndexFunc(s.CustomFields, func(f asana.CustomField) bool { return f.GID == gid })
			switch typ := s.CustomFields[i].Type; v := v.(type) {
			case nil:
				delete(task.CustomFields, gid)
			case float64:
				task.CustomFields[gid] = asana.Value{Number: &v}
			case []string:
				if typ != "multi_enum" {
					t.Fatalf("field %s of type %s got a list", gid, typ)
				}
				task.CustomFields[gid] = asana.Value{OptionGIDs: v}
			case string:
				switch typ {
				case "text":
					task.CustomFields[gid] = asana.Value{Text: v}
				case "enum":
					task.CustomFields[gid] = asana.Value{OptionGIDs: []string{v}}
				default:
					t.Fatalf("field %s of type %s got a string", gid, typ)
				}
			}
		}
	}
	for _, m := range plan {
		switch m.Op {
		case CreateSection:
			s.Sections = append(s.Sections, asana.Ref{GID: create(m.ID), Name: m.Name})
		case RenameSection:
			gid := section(m.ID)
			for i := range s.Sections {
				if s.Sections[i].GID == gid {
					s.Sections[i].Name = m.Name
				}
			}
		case CreateTask:
			n := asana.Task{ResourceSubtype: "default_task", CustomFields: map[string]asana.Value{}, SectionGID: s.Sections[0].GID}
			if m.Section != "" {
				n.SectionGID = section(m.Section)
			}
			n.GID = create(m.ID)
			write(&n, m.Fields)
			s.Tasks = append(s.Tasks, n)
		case UpdateTask:
			write(task(m.ID), m.Fields)
		case MoveTask:
			task(m.ID).SectionGID = section(m.Section)
		case RemoveDependencies:
			g := task(m.ID)
			for _, d := range m.Dependencies {
				i := slices.Index(g.DependencyGIDs, task(d).GID)
				if i < 0 {
					t.Fatalf("%s does not depend on %s", m.ID, d)
				}
				g.DependencyGIDs = slices.Delete(g.DependencyGIDs, i, i+1)
			}
		case AddDependencies:
			g := task(m.ID)
			for _, d := range m.Dependencies {
				if slices.Contains(g.DependencyGIDs, task(d).GID) {
					t.Fatalf("%s already depends on %s", m.ID, d)
				}
				g.DependencyGIDs = append(g.DependencyGIDs, task(d).GID)
			}
			for _, end := range append([]string{m.ID}, m.Dependencies...) {
				if n := links(s, resolve(end)); n > 30 {
					t.Fatalf("%s has %d links", end, n)
				}
			}
		default:
			t.Fatalf("unknown operation %q", m.Op)
		}
	}
	return s
}

// links counts a task's dependencies and its dependents in the project.
func links(s *asana.Snapshot, gid string) int {
	n := 0
	for _, t := range s.Tasks {
		if t.GID == gid {
			n += len(t.DependencyGIDs)
		}
		if slices.Contains(t.DependencyGIDs, gid) {
			n++
		}
	}
	return n
}

func set[T any](field *T, v *T) {
	if v != nil {
		*field = *v
	}
}

func clone(s *asana.Snapshot) *asana.Snapshot {
	out := &asana.Snapshot{Sections: slices.Clone(s.Sections), CustomFields: slices.Clone(s.CustomFields), Tasks: slices.Clone(s.Tasks)}
	for i := range out.Tasks {
		t := &out.Tasks[i]
		t.DependencyGIDs = slices.Clone(t.DependencyGIDs)
		fields := map[string]asana.Value{}
		for k, v := range t.CustomFields {
			fields[k] = v
		}
		t.CustomFields = fields
	}
	return out
}

// find returns the task with the key in repository 9.
func find(t *testing.T, s *asana.Snapshot, key string) *asana.Task {
	t.Helper()
	for i := range s.Tasks {
		if s.Tasks[i].CustomFields["1"].Text == "9#"+key {
			return &s.Tasks[i]
		}
	}
	t.Fatalf("no task %s in %s", key, dump(s.Tasks))
	return nil
}

func has(s *asana.Snapshot, key string) bool {
	return slices.ContainsFunc(s.Tasks, func(t asana.Task) bool { return t.CustomFields["1"].Text == "9#"+key })
}

func sectionName(s *asana.Snapshot, gid string) string {
	for _, r := range s.Sections {
		if r.GID == gid {
			return r.Name
		}
	}
	return ""
}

// spec: planner / Deterministic plan without requests
// spec: planner / Milestone gates
// spec: planner / Issue tasks
func TestPlanFirstSyncJSON(t *testing.T) {
	state := repo(v1(), open(2, 1, "bug", "p1", "Doing"))
	const want = `[{"op":"create_section","id":"new:section:v1","name":"v1"},` +
		`{"op":"create_task","id":"new:9#milestone:1","name":"[Gate] app: v1","section":"new:section:v1","fields":{"name":"[Gate] app: v1","due_on":"2027-01-31","resource_subtype":"milestone","custom_fields":{"1":"9#milestone:1","2":"20","3":25,"4":"m1"}}},` +
		`{"op":"create_task","id":"new:9#issue:2","name":"Issue 2","section":"new:section:v1","fields":{"name":"Issue 2","custom_fields":{"1":"9#issue:2","2":"20","4":"i2","5":"52","6":"60","7":["70"]}}},` +
		`{"op":"add_dependencies","id":"new:9#milestone:1","name":"[Gate] app: v1","dependencies":["new:9#issue:2"]}]`
	for range 20 { // map order must not show
		got, err := json.Marshal(mustPlan(t, testConfig(), state, true, emptyProject()))
		if err != nil || string(got) != want {
			t.Fatalf("plan = %s, %v\nwant %s", got, err, want)
		}
	}
	sync(t, testConfig(), state, true, emptyProject())
}

// spec: planner / Permanent task identity
func TestPlanIdentity(t *testing.T) {
	state := repo(v1(), open(2, 1))
	snap, _ := sync(t, testConfig(), state, true, emptyProject())

	t.Run("renamed repository", func(t *testing.T) {
		moved := *state
		moved.Repo = "new-owner/web"
		after, plan := sync(t, testConfig(), &moved, true, snap)
		if len(plan) != 1 || find(t, after, "milestone:1").Name != "[Gate] web: v1" {
			t.Errorf("plan = %s", dump(plan))
		}
	})
	t.Run("another repository", func(t *testing.T) {
		other := *state
		other.RepoID = 99
		after, _ := sync(t, testConfig(), &other, true, snap)
		if len(after.Tasks) != 4 || !reflect.DeepEqual(after.Tasks[:2], snap.Tasks) {
			t.Errorf("tasks = %s", dump(after.Tasks))
		}
		if len(after.Sections) != 2 {
			t.Errorf("sections = %v; want v1 shared", after.Sections)
		}
	})
	t.Run("copied task", func(t *testing.T) {
		s := clone(snap)
		dup := *find(t, s, "issue:2")
		dup.GID = "99999"
		older := dup
		older.GID = "999" // lower than the original, though not as text
		s.Tasks = append([]asana.Task{dup}, append(s.Tasks, older)...)
		state := repo(v1(), open(2, 1))
		state.Issues[0].Title = "New"
		plan := mustPlan(t, testConfig(), state, true, s)
		if len(plan) == 0 || plan[0].Op != UpdateTask || plan[0].ID != "999" {
			t.Errorf("plan = %s; want the task with the lowest GID updated", dump(plan))
		}
	})
	t.Run("no repository ID", func(t *testing.T) {
		if plan, _, err := Plan(testConfig(), &github.RepoState{Repo: "o/app"}, true, emptyProject()); err == nil || plan != nil {
			t.Errorf("got %v, %v; want an error", plan, err)
		}
	})
	t.Run("item listed twice", func(t *testing.T) {
		after, _ := sync(t, testConfig(), repo(append(v1(), v1()...), open(2, 1), open(2, 1)), true, emptyProject())
		if len(after.Tasks) != 2 {
			t.Errorf("tasks = %s", dump(after.Tasks))
		}
	})
}

// spec: planner / Milestone gates
func TestPlanProgress(t *testing.T) {
	for _, tt := range []struct {
		format       string
		open, closed int
		want         float64
	}{
		{"none", 3, 1, 25}, {"custom", 3, 1, 25}, {"percentage", 3, 1, 0.25}, {"none", 2, 1, 33}, {"percentage", 1, 2, 0.67},
		{"none", 0, 0, 0}, {"percentage", 0, 4, 1}, {"none", 0, 4, 100}, {"percentage", 71, 29, 0.29},
	} {
		t.Run(fmt.Sprint(tt), func(t *testing.T) {
			snap := emptyProject()
			snap.CustomFields[2].Format = tt.format
			m := v1()
			m[0].OpenIssues, m[0].ClosedIssues = tt.open, tt.closed
			after, _ := sync(t, testConfig(), repo(m), true, snap)
			if got := find(t, after, "milestone:1").CustomFields["3"].Number; got == nil || *got != tt.want {
				t.Errorf("progress = %v, want %v", got, tt.want)
			}
		})
	}
}

// spec: planner / Milestone gates
func TestPlanGateFollowsMilestone(t *testing.T) {
	snap, _ := sync(t, testConfig(), repo(v1()), true, emptyProject())
	g := find(t, snap, "milestone:1")
	g.Name, g.SectionGID, g.ResourceSubtype, g.Completed = "Renamed by hand", "100", "default_task", true
	g.DueOn = "2020-01-01"
	g.CustomFields["2"] = asana.Value{}
	m := v1()
	m[0].DueOn = ""
	after, _ := sync(t, testConfig(), repo(m), true, snap)
	g = find(t, after, "milestone:1")
	if g.Name != "[Gate] app: v1" || sectionName(after, g.SectionGID) != "v1" || g.ResourceSubtype != "milestone" ||
		g.Completed || g.DueOn != "" || !slices.Equal(g.CustomFields["2"].OptionGIDs, []string{"20"}) {
		t.Errorf("gate = %s", dump(g))
	}

	t.Run("two sections with the title", func(t *testing.T) {
		snap, _ := sync(t, testConfig(), repo(v1()), true, emptyProject())
		snap.Sections = append([]asana.Ref{{GID: "101", Name: "v1"}}, snap.Sections...)
		if _, plan := sync(t, testConfig(), repo(v1()), true, snap); len(plan) > 0 {
			t.Errorf("plan = %s", dump(plan))
		}
	})
	t.Run("closed at first sight", func(t *testing.T) {
		m := v1()
		m[0].Closed = true
		after, _ := sync(t, testConfig(), repo(m, open(2, 1)), true, emptyProject())
		if len(after.Tasks) != 1 || len(after.Sections) != 1 || !has(after, "issue:2") {
			t.Errorf("got %s", dump(after))
		}
	})
}

// spec: planner / Milestone gates
func TestPlanRenamedMilestone(t *testing.T) {
	state := repo(v1(), open(2, 1))
	renamed := func() *github.RepoState {
		m := v1()
		m[0].Title = "v2"
		return repo(m, open(2, 1))
	}
	tests := []struct {
		name     string
		change   func(t *testing.T, s *asana.Snapshot)
		complete bool
		sections string
	}{
		{"alone", func(*testing.T, *asana.Snapshot) {}, true, "Backlog,v2"},
		{"event", func(*testing.T, *asana.Snapshot) {}, false, "Backlog,v2"},
		{"section shared with another repository", func(t *testing.T, s *asana.Snapshot) {
			g := *find(t, s, "milestone:1")
			g.GID, g.CustomFields = "5000", map[string]asana.Value{"1": {Text: "8#milestone:4"}}
			s.Tasks = append(s.Tasks, g)
		}, true, "Backlog,v1,v2"},
		{"gate moved by hand", func(t *testing.T, s *asana.Snapshot) {
			find(t, s, "milestone:1").SectionGID = "100"
		}, true, "Backlog,v1,v2"},
		{"section with the new title exists", func(_ *testing.T, s *asana.Snapshot) {
			s.Sections = append(s.Sections, asana.Ref{GID: "101", Name: "v2"})
		}, true, "Backlog,v1,v2"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			snap, _ := sync(t, testConfig(), state, true, emptyProject())
			tt.change(t, snap)
			after, _ := sync(t, testConfig(), renamed(), tt.complete, snap)
			var names []string
			for _, s := range after.Sections {
				names = append(names, s.Name)
			}
			if got := strings.Join(names, ","); got != tt.sections {
				t.Errorf("sections = %s, want %s", got, tt.sections)
			}
			g, i := find(t, after, "milestone:1"), find(t, after, "issue:2")
			if g.Name != "[Gate] app: v2" || sectionName(after, g.SectionGID) != "v2" || i.SectionGID != g.SectionGID {
				t.Errorf("gate = %s\nissue = %s", dump(g), dump(i))
			}
		})
	}

	t.Run("titles swapped", func(t *testing.T) {
		two := func(a, b string) *github.RepoState {
			return repo([]github.Milestone{{Number: 1, Title: a}, {Number: 2, Title: b}}, open(3, 1), open(4, 2))
		}
		snap, _ := sync(t, testConfig(), two("a", "b"), true, emptyProject())
		after, _ := sync(t, testConfig(), two("b", "a"), true, snap)
		if got := sectionName(after, find(t, after, "issue:3").SectionGID); got != "b" || len(after.Sections) != 3 {
			t.Errorf("issue 3 is in %q; sections %v", got, after.Sections)
		}
	})
}

// spec: planner / Gate completion
func TestPlanGateCompletion(t *testing.T) {
	release := func(tag string, pre bool) []github.Release {
		return []github.Release{{Tag: tag, Name: "v1.2.0", Prerelease: pre}}
	}
	tests := []struct {
		name          string
		title         string
		closed        bool
		releases      []github.Release
		syncReleases  bool
		complete, was bool
		want          bool
	}{
		{"open", "v1.2.0", false, nil, true, true, false, false},
		{"milestone closed", "v1.2.0", true, nil, true, true, false, true},
		{"milestone closed, event", "v1.2.0", true, nil, true, false, false, true},
		{"same tag", "v1.2.0", false, release("v1.2.0", false), true, true, false, true},
		{"tag without v", "v1.2.0", false, release("1.2.0", false), true, true, false, true},
		{"title without v", "1.2.0-RC", false, release("V1.2.0-rc", false), true, true, false, true},
		{"longer tag", "v1.2.0", false, release("v1.2.0.1", false), true, true, false, false},
		{"only the name matches", "v1.2.0", false, release("x", false), true, true, false, false},
		{"pre-release", "v1.2.0", false, release("v1.2.0", true), true, true, false, false},
		{"releases switched off", "v1.2.0", false, release("v1.2.0", false), false, true, false, false},
		{"reopened, full sync", "v1.2.0", false, nil, true, true, true, false},
		{"reopened, event", "v1.2.0", false, nil, true, false, true, true},
		{"reopened, event, releases off", "v1.2.0", false, nil, false, false, true, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cfg := testConfig()
			m := []github.Milestone{{Number: 1, Title: tt.title}}
			snap, _ := sync(t, cfg, repo(m), true, emptyProject())
			find(t, snap, "milestone:1").Completed = tt.was
			cfg.Filters.SyncReleases = tt.syncReleases
			m[0].Closed = tt.closed
			state := repo(m)
			state.Releases = tt.releases
			after, _ := sync(t, cfg, state, tt.complete, snap)
			if got := find(t, after, "milestone:1").Completed; got != tt.want {
				t.Errorf("completed = %v, want %v", got, tt.want)
			}
		})
	}
	t.Run("released at first sight", func(t *testing.T) {
		state := repo([]github.Milestone{{Number: 1, Title: "v1.2.0"}})
		state.Releases = release("v1.2.0", false)
		after, _ := sync(t, testConfig(), state, true, emptyProject())
		if !find(t, after, "milestone:1").Completed {
			t.Error("gate is not completed")
		}
	})
}

// spec: planner / Issue tasks
func TestPlanEligibility(t *testing.T) {
	closed := open(1, 1)
	closed.Closed = true
	tests := []struct {
		name   string
		filter *config.IssueFilter
		issue  github.Issue
		want   bool
	}{
		{"no filter", nil, open(1, 1), false},
		{"empty filter", &config.IssueFilter{}, open(1, 0), true},
		{"closed", &config.IssueFilter{}, closed, false},
		{"needs a milestone", &config.IssueFilter{RequireMilestone: true}, open(1, 0), false},
		{"has a milestone", &config.IssueFilter{RequireMilestone: true}, open(1, 1), true},
		{"included in another case", &config.IssueFilter{IncludeLabels: []string{"a", "Sync"}}, open(1, 1, "x", "sync"), true},
		{"not included", &config.IssueFilter{IncludeLabels: []string{"Sync"}}, open(1, 1, "x"), false},
		{"excluded in another case", &config.IssueFilter{IncludeLabels: []string{"Sync"}, ExcludeLabels: []string{"Dup"}}, open(1, 1, "sync", "dup"), false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cfg := testConfig()
			cfg.Filters.Issues = tt.filter
			after, _ := sync(t, cfg, repo(v1(), tt.issue), true, emptyProject())
			if got := has(after, "issue:1"); got != tt.want {
				t.Errorf("task exists = %v, want %v", got, tt.want)
			}
		})
	}
}

// spec: planner / Issue tasks
func TestPlanIssueFollows(t *testing.T) {
	// The task starts with option 62 or 72 chosen by a person where given.
	tests := []struct {
		name           string
		before, after  []string // labels
		person         bool
		status         string
		single, listed []string
	}{
		{"label added", nil, []string{"p2", "docs"}, false, "50", []string{"61"}, []string{"71"}},
		{"label removed", []string{"P1", "bug"}, nil, false, "50", nil, nil},
		{"label swapped", []string{"P1", "bug"}, []string{"P2", "docs"}, false, "50", []string{"61"}, []string{"71"}},
		{"two for one choice", nil, []string{"P2", "P1"}, false, "50", []string{"60"}, nil},
		{"two labels, one option", nil, []string{"bug", "defect"}, false, "50", nil, []string{"70"}},
		{"in progress", nil, []string{"DOING"}, false, "52", nil, nil},
		{"no longer in progress", []string{"doing"}, nil, false, "50", nil, nil},
		{"people's options stay", nil, nil, true, "50", []string{"62"}, []string{"72"}},
		{"people's options beside labels", nil, []string{"P1", "bug"}, true, "50", []string{"60"}, []string{"70", "72"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			snap, _ := sync(t, testConfig(), repo(v1(), open(2, 1, tt.before...)), true, emptyProject())
			if tt.person {
				f := find(t, snap, "issue:2").CustomFields
				f["6"], f["7"] = option("62"), option("72")
			}
			after, _ := sync(t, testConfig(), repo(v1(), open(2, 1, tt.after...)), true, snap)
			f := find(t, after, "issue:2").CustomFields
			if !slices.Equal(f["5"].OptionGIDs, []string{tt.status}) || !slices.Equal(f["6"].OptionGIDs, tt.single) || !slices.Equal(f["7"].OptionGIDs, tt.listed) {
				t.Errorf("status %v, single %v, list %v", f["5"], f["6"], f["7"])
			}
		})
	}

	t.Run("closed and reopened", func(t *testing.T) {
		snap, _ := sync(t, testConfig(), repo(v1(), open(2, 1, "doing")), true, emptyProject())
		done := open(2, 1, "doing")
		done.Closed, done.Title = true, " New title "
		after, _ := sync(t, testConfig(), repo(v1(), done), false, snap)
		i := find(t, after, "issue:2")
		if !i.Completed || i.Name != "New title" || i.CustomFields["5"].OptionGIDs[0] != "51" || len(find(t, after, "milestone:1").DependencyGIDs) != 0 {
			t.Errorf("closed: %s", dump(i))
		}
		after, _ = sync(t, testConfig(), repo(v1(), open(2, 1)), false, after)
		if i := find(t, after, "issue:2"); i.Completed || len(find(t, after, "milestone:1").DependencyGIDs) != 1 {
			t.Errorf("reopened: %s", dump(i))
		}
	})
}

// spec: planner / Issue tasks
// spec: planner / Nothing to do when in step
func TestPlanSwitchedOff(t *testing.T) {
	snap, _ := sync(t, testConfig(), repo(v1(), open(2, 1), open(3, 1)), true, emptyProject())
	changed := repo(nil, open(2, 0, "bug"))

	t.Run("issues", func(t *testing.T) {
		cfg := testConfig()
		cfg.Filters.Issues = nil
		plan := mustPlan(t, cfg, changed, true, snap)
		if len(plan) != 1 || plan[0].ID != find(t, snap, "milestone:1").GID {
			t.Errorf("plan = %s; want only the gate of the deleted milestone completed", dump(plan))
		}
	})
	t.Run("milestones", func(t *testing.T) {
		cfg := testConfig()
		cfg.Filters.SyncMilestones = false
		after, _ := sync(t, cfg, changed, true, snap)
		if !reflect.DeepEqual(find(t, after, "milestone:1"), find(t, snap, "milestone:1")) ||
			find(t, after, "issue:2").SectionGID != find(t, snap, "issue:2").SectionGID {
			t.Errorf("gate or section changed: %s", dump(after))
		}
	})
}

// numbers returns the issues that block milestone 1's gate, and how many other
// tasks do.
// Field 6 allows one option and field 7 several. No label maps to 62 or 72.
//
// spec: planner / Options chosen by hand
func TestPlanOptionsChosenByHand(t *testing.T) {
	snap, _ := sync(t, testConfig(), repo(v1(), open(2, 1)), true, emptyProject())
	f := find(t, snap, "issue:2").CustomFields
	f["6"], f["7"] = option("62"), option("72")
	for _, step := range []struct {
		name           string
		labels         []string
		single, listed []string
	}{
		{"no mapped label", nil, []string{"62"}, []string{"72"}},
		{"mapped labels added", []string{"P1", "bug"}, []string{"60"}, []string{"70", "72"}},
		{"mapped labels removed", nil, nil, []string{"72"}},
	} {
		snap, _ = sync(t, testConfig(), repo(v1(), open(2, 1, step.labels...)), false, snap)
		f := find(t, snap, "issue:2").CustomFields
		if !slices.Equal(f["6"].OptionGIDs, step.single) || !slices.Equal(f["7"].OptionGIDs, step.listed) {
			t.Errorf("%s: single %v, list %v", step.name, f["6"], f["7"])
		}
	}
}

// spec: planner / Links made by hand
func TestPlanLinksMadeByHand(t *testing.T) {
	two := append(v1(), github.Milestone{Number: 2, Title: "v2"})
	snap, _ := sync(t, testConfig(), repo(two, open(1, 1)), true, emptyProject())
	issue := find(t, snap, "issue:1").GID
	snap.Tasks = append(snap.Tasks, asana.Task{GID: "5000", Name: "Someone's own"})
	g := find(t, snap, "milestone:2")
	g.DependencyGIDs = []string{issue, "5000"}
	for name, tt := range map[string]struct {
		state    *github.RepoState
		complete bool
	}{
		"full sync":   {repo(two, open(1, 1)), true},
		"issue event": {repo(v1(), open(1, 1)), false},
	} {
		t.Run(name, func(t *testing.T) {
			after, _ := sync(t, testConfig(), tt.state, tt.complete, snap)
			if got := find(t, after, "milestone:1").DependencyGIDs; !slices.Equal(got, []string{issue}) {
				t.Errorf("the issue's own gate is blocked by %v", got)
			}
			if got := find(t, after, "milestone:2").DependencyGIDs; !slices.Equal(got, []string{"5000"}) {
				t.Errorf("the other gate is blocked by %v", got)
			}
		})
	}
}

func blocking(t *testing.T, s *asana.Snapshot) (issues []int, others int) {
	t.Helper()
	for _, d := range find(t, s, "milestone:1").DependencyGIDs {
		n := 0
		for _, task := range s.Tasks {
			if task.GID == d {
				fmt.Sscanf(task.CustomFields["1"].Text, "9#issue:%d", &n)
			}
		}
		if n == 0 {
			others++
		} else {
			issues = append(issues, n)
		}
	}
	slices.Sort(issues)
	return issues, others
}

func upTo(from, to int) []int {
	var out []int
	for ; from <= to; from++ {
		out = append(out, from)
	}
	return out
}

// spec: planner / Blocking links within Asana's limit
func TestPlanLimit(t *testing.T) {
	var issues []github.Issue
	for n := 45; n >= 1; n-- {
		issues = append(issues, open(n, 1))
	}
	state := repo(v1(), issues...)
	snap, _ := sync(t, testConfig(), state, true, emptyProject())
	if got, _ := blocking(t, snap); len(snap.Tasks) != 46 || !slices.Equal(got, upTo(1, 20)) {
		t.Fatalf("%d tasks, blocked by %v", len(snap.Tasks), got)
	}

	closed := open(3, 1)
	closed.Closed = true
	t.Run("one closes, full sync", func(t *testing.T) {
		s := repo(v1(), append([]github.Issue{closed}, slices.DeleteFunc(slices.Clone(issues), func(i github.Issue) bool { return i.Number == 3 })...)...)
		after, plan := sync(t, testConfig(), s, true, snap)
		if got, _ := blocking(t, after); !slices.Equal(got, append([]int{1, 2}, upTo(4, 21)...)) {
			t.Errorf("blocked by %v", got)
		}
		if n := len(plan); plan[n-2].Op != RemoveDependencies || plan[n-1].Op != AddDependencies {
			t.Errorf("plan = %s; want links removed before others are added", dump(plan))
		}
		// Existing links stay when issue 3 reopens.
		after, _ = sync(t, testConfig(), state, true, after)
		if got, _ := blocking(t, after); !slices.Equal(got, append([]int{1, 2}, upTo(4, 21)...)) {
			t.Errorf("after reopening, blocked by %v", got)
		}
	})
	t.Run("one closes, event", func(t *testing.T) {
		after, _ := sync(t, testConfig(), repo(v1(), closed), false, snap)
		if got, _ := blocking(t, after); !slices.Equal(got, append([]int{1, 2}, upTo(4, 20)...)) {
			t.Errorf("blocked by %v", got)
		}
	})
	t.Run("new issue at the limit, event", func(t *testing.T) {
		after, _ := sync(t, testConfig(), repo(v1(), open(46, 1)), false, snap)
		if got, _ := blocking(t, after); !slices.Equal(got, upTo(1, 20)) {
			t.Errorf("blocked by %v", got)
		}
	})
	for _, tt := range []struct{ people, want int }{{10, 20}, {11, 19}, {30, 0}} {
		t.Run(fmt.Sprint(tt.people, " links by people"), func(t *testing.T) {
			first, _ := sync(t, testConfig(), repo(v1()), true, emptyProject())
			for n := range tt.people {
				gid := fmt.Sprint(5000 + n)
				first.Tasks = append(first.Tasks, asana.Task{GID: gid})
			}
			g := find(t, first, "milestone:1")
			for n := range tt.people {
				g.DependencyGIDs = append(g.DependencyGIDs, fmt.Sprint(5000+n))
			}
			after, _ := sync(t, testConfig(), state, true, first)
			if got, others := blocking(t, after); len(got) != tt.want || others != tt.people {
				t.Errorf("%d issues and %d others block the gate", len(got), others)
			}
		})
	}
	t.Run("too many linked by hand", func(t *testing.T) {
		s := clone(snap)
		g := find(t, s, "milestone:1")
		for n := 21; n <= 25; n++ {
			g.DependencyGIDs = append(g.DependencyGIDs, find(t, s, fmt.Sprint("issue:", n)).GID)
		}
		slices.Reverse(g.DependencyGIDs)
		after, _ := sync(t, testConfig(), state, true, s)
		if got, _ := blocking(t, after); !slices.Equal(got, upTo(1, 20)) {
			t.Errorf("blocked by %v", got)
		}
	})
}

// An event must not touch links to issues it does not show, even above the cap.
//
// spec: planner / Items missing from GitHub
// spec: planner / Blocking links within Asana's limit
func TestPlanEventKeepsOtherLinks(t *testing.T) {
	two := append(v1(), github.Milestone{Number: 2, Title: "v2"})
	var issues []github.Issue
	for _, n := range upTo(1, 21) {
		issues = append(issues, open(n, 1))
	}
	snap, _ := sync(t, testConfig(), repo(v1(), issues...), true, emptyProject())
	g := find(t, snap, "milestone:1")
	g.DependencyGIDs = append(g.DependencyGIDs, find(t, snap, "issue:21").GID)

	closed := open(3, 1)
	closed.Closed = true
	for _, tt := range []struct {
		name  string
		event *github.RepoState
		want  []int
	}{
		{"pull request in another milestone", repo(two[1:]), upTo(1, 21)},
		{"issue in another milestone", repo(two[1:], open(30, 2)), upTo(1, 21)},
		{"new issue in this milestone", repo(v1(), open(30, 1)), upTo(1, 21)},
		{"linked issue edited", repo(v1(), open(3, 1, "bug")), upTo(1, 21)},
		{"linked issue closed", repo(v1(), closed), append([]int{1, 2}, upTo(4, 21)...)},
	} {
		t.Run(tt.name, func(t *testing.T) {
			after, _ := sync(t, testConfig(), tt.event, false, snap)
			if got, _ := blocking(t, after); !slices.Equal(got, tt.want) {
				t.Errorf("blocked by %v, want %v", got, tt.want)
			}
			after, _ = sync(t, testConfig(), repo(two, issues...), true, after)
			if got, _ := blocking(t, after); len(got) != 20 {
				t.Errorf("after a full sync, blocked by %v", got)
			}
		})
	}
}

// spec: planner / Permanent task identity
func TestPlanIgnoresMalformedKeys(t *testing.T) {
	keys := []string{"9#milestone:0", "9#milestone:-1", "9#milestone:01", "9#milestone:", "9#issue:0", "9#issue:-2", "9#issue:+2", "9#issue:x", "9#", "0#milestone:1", "8#milestone:0"}
	for _, complete := range []bool{true, false} {
		t.Run(fmt.Sprint("complete ", complete), func(t *testing.T) {
			snap := emptyProject()
			for i, k := range keys {
				snap.Tasks = append(snap.Tasks, asana.Task{GID: fmt.Sprint(5000 + i), Name: k, SectionGID: "100",
					CustomFields: map[string]asana.Value{"1": {Text: k}}})
			}
			after, _ := sync(t, testConfig(), repo(v1(), open(2, 0), open(3, 1)), complete, snap)
			if !reflect.DeepEqual(after.Tasks[:len(keys)], snap.Tasks) {
				t.Errorf("tasks changed: %s", dump(after.Tasks[:len(keys)]))
			}
			if got := sectionName(after, find(t, after, "issue:2").SectionGID); got != "Backlog" {
				t.Errorf("issue 2 is in %q; malformed gate keys claimed its section", got)
			}
		})
	}
}

// external returns n GIDs of tasks outside the project.
func external(n int) []string {
	var out []string
	for i := range n {
		out = append(out, fmt.Sprint(70000+i))
	}
	return out
}

// spec: planner / Links at both ends
func TestPlanLinksAtBothEnds(t *testing.T) {
	two := append(v1(), github.Milestone{Number: 2, Title: "v2"})
	blocks := func(t *testing.T, s *asana.Snapshot, milestone, issue int) bool {
		return slices.Contains(find(t, s, fmt.Sprint("milestone:", milestone)).DependencyGIDs, find(t, s, fmt.Sprint("issue:", issue)).GID)
	}
	check := func(t *testing.T, snap *asana.Snapshot, state *github.RepoState, complete bool, warn string) *asana.Snapshot {
		t.Helper()
		after, _ := sync(t, testConfig(), state, complete, snap)
		w := warnings(t, testConfig(), state, complete, snap)
		if warn == "" && len(w) > 0 || warn != "" && (len(w) != 1 || !strings.Contains(w[0], warn)) {
			t.Errorf("warnings = %q, want one naming %q", w, warn)
		}
		return after
	}
	for _, complete := range []bool{true, false} {
		for _, tt := range []struct {
			name       string
			own, other int // the issue task's dependencies, and project tasks that depend on it
			linked     bool
		}{
			{"29 dependencies", 29, 0, true},
			{"30 dependencies", 30, 0, false},
			{"29 both ways", 20, 9, true},
			{"30 both ways", 20, 10, false},
			{"30 dependents", 0, 30, false},
		} {
			t.Run(fmt.Sprint(tt.name, ", complete ", complete), func(t *testing.T) {
				snap, _ := sync(t, testConfig(), repo(two, open(5, 0)), true, emptyProject())
				i := find(t, snap, "issue:5")
				i.DependencyGIDs = external(tt.own)
				gid := i.GID
				for n := range tt.other {
					snap.Tasks = append(snap.Tasks, asana.Task{GID: fmt.Sprint(5000 + n), DependencyGIDs: []string{gid}})
				}
				warn := ""
				if !tt.linked {
					warn = fmt.Sprintf("task %s \"Issue 5\" cannot block", gid)
				}
				after := check(t, snap, repo(two, open(5, 1)), complete, warn)
				if blocks(t, after, 1, 5) != tt.linked {
					t.Errorf("blocks the gate: %v", !tt.linked)
				}
				if sectionName(after, find(t, after, "issue:5").SectionGID) != "v1" {
					t.Error("the task was not moved")
				}

				// With a link to one gate, moving to another frees what it needs.
				if tt.linked {
					after = check(t, after, repo(two, open(5, 2)), complete, "")
					if blocks(t, after, 1, 5) || !blocks(t, after, 2, 5) {
						t.Error("the link did not follow the issue")
					}
				}
			})
		}
	}

	t.Run("another issue takes the place", func(t *testing.T) {
		var issues []github.Issue
		for _, n := range upTo(1, 25) {
			issues = append(issues, open(n, 0))
		}
		snap, _ := sync(t, testConfig(), repo(v1(), issues...), true, emptyProject())
		find(t, snap, "issue:3").DependencyGIDs = external(30)
		for i := range issues {
			issues[i].Milestone = 1
		}
		after := check(t, snap, repo(v1(), issues...), true, `"Issue 3" cannot block`)
		if got, _ := blocking(t, after); !slices.Equal(got, append([]int{1, 2}, upTo(4, 21)...)) {
			t.Errorf("blocked by %v", got)
		}
	})
	for _, tt := range []struct{ own, dependents, want int }{{5, 5, 20}, {6, 5, 19}, {10, 19, 1}, {10, 20, 0}, {0, 30, 0}} {
		t.Run(fmt.Sprintf("gate with %d and %d links", tt.own, tt.dependents), func(t *testing.T) {
			snap, _ := sync(t, testConfig(), repo(v1()), true, emptyProject())
			g := find(t, snap, "milestone:1")
			g.DependencyGIDs = external(tt.own)
			gid := g.GID
			for n := range tt.dependents {
				snap.Tasks = append(snap.Tasks, asana.Task{GID: fmt.Sprint(5000 + n), DependencyGIDs: []string{gid}})
			}
			var issues []github.Issue
			for _, n := range upTo(1, 25) {
				issues = append(issues, open(n, 1))
			}
			warn := ""
			if tt.want < 20 {
				warn = "task " + gid + ` "[Gate] app: v1" is not blocked by all`
			}
			after := check(t, snap, repo(v1(), issues...), true, warn)
			if got, _ := blocking(t, after); !slices.Equal(got, upTo(1, tt.want)) {
				t.Errorf("blocked by %v, want %d", got, tt.want)
			}
		})
	}
}

// spec: planner / Field settings are checked first
func TestPlanSharedFields(t *testing.T) {
	// Each setting that writes a field, with a field of the same type as another.
	set := map[string]func(m *config.Mappings, gid string){
		"mappings.correlation_field_gid":        func(m *config.Mappings, gid string) { m.CorrelationFieldGID = gid },
		"mappings.repo_field":                   func(m *config.Mappings, gid string) { m.RepoField.CustomFieldGID = gid },
		"mappings.milestone_progress_field_gid": func(m *config.Mappings, gid string) { m.MilestoneProgressFieldGID = &gid },
		"mappings.gh_url_field_gid":             func(m *config.Mappings, gid string) { m.GHURLFieldGID = &gid },
		"mappings.status_field":                 func(m *config.Mappings, gid string) { m.StatusField.CustomFieldGID = gid },
		"mappings.label_fields[0]":              func(m *config.Mappings, gid string) { m.LabelFields[0].CustomFieldGID = gid },
		"mappings.label_fields[1]":              func(m *config.Mappings, gid string) { m.LabelFields[1].CustomFieldGID = gid },
	}
	existing, _ := sync(t, testConfig(), repo(v1(), open(2, 1)), true, emptyProject())
	for a := range set {
		for b := range set {
			if a >= b {
				continue
			}
			for name, snap := range map[string]*asana.Snapshot{"new": emptyProject(), "existing": existing} {
				t.Run(a+" and "+b+", "+name, func(t *testing.T) {
					snap := clone(snap)
					snap.CustomFields = append(snap.CustomFields, asana.CustomField{Ref: asana.Ref{GID: "8"}, Type: "enum"})
					cfg := testConfig()
					set[a](&cfg.Mappings, "8")
					set[b](&cfg.Mappings, "8")
					plan, _, err := Plan(cfg, repo(v1(), open(2, 1)), true, snap)
					if err == nil || plan != nil {
						t.Fatalf("got %s, %v; want only an error", dump(plan), err)
					}
					if !slices.ContainsFunc(strings.Split(err.Error(), "\n"), func(l string) bool {
						return strings.Contains(l, "already used by") && strings.Contains(l, a) && strings.Contains(l, b)
					}) {
						t.Errorf("no problem names both: %v", err)
					}
				})
			}
		}
	}

	t.Run("status and labels on a multiple-choice field", func(t *testing.T) {
		cfg := testConfig()
		cfg.Mappings.StatusField.CustomFieldGID = "7"
		if _, _, err := Plan(cfg, repo(v1()), true, emptyProject()); err == nil || !strings.Contains(err.Error(), "already used by mappings.status_field") {
			t.Errorf("err = %v", err)
		}
	})
	t.Run("labels sharing a multiple-choice field", func(t *testing.T) {
		cfg := testConfig()
		cfg.Mappings.LabelFields = []config.LabelField{
			{CustomFieldGID: "7", Labels: map[string]string{"bug": "70"}},
			{CustomFieldGID: "7", Labels: map[string]string{"defect": "70", "docs": "71"}},
		}
		snap := emptyProject()
		for _, step := range []struct{ labels, want []string }{
			{[]string{"bug"}, []string{"70"}}, {[]string{"bug", "docs"}, []string{"70", "71"}}, {[]string{"defect"}, []string{"70"}}, {nil, nil},
		} {
			snap, _ = sync(t, cfg, repo(v1(), open(2, 1, step.labels...)), true, snap)
			if got := find(t, snap, "issue:2").CustomFields["7"].OptionGIDs; !slices.Equal(got, step.want) {
				t.Errorf("labels %v give options %v, want %v", step.labels, got, step.want)
			}
		}
	})
}

// spec: planner / Issues that leave
func TestPlanIssueLeaves(t *testing.T) {
	cfg := testConfig()
	cfg.Filters.Issues.IncludeLabels = []string{"sync"}
	two := append(v1(), github.Milestone{Number: 2, Title: "v2"})
	tests := []struct {
		name      string
		issue     github.Issue
		complete  bool
		section   string
		completed bool
		blocks    int // milestone
	}{
		{"no change", open(5, 1, "sync"), true, "v1", false, 1},
		{"demilestoned", open(5, 0, "sync"), true, "Backlog", false, 0},
		{"demilestoned, event", open(5, 0, "sync"), false, "Backlog", false, 0},
		{"other milestone", open(5, 2, "sync"), true, "v2", false, 2},
		{"included label lost", open(5, 1), true, "v1", false, 0},
		{"excluded label", open(5, 1, "sync", "WontFix"), true, "v1", true, 0},
		{"unknown milestone, event", open(5, 7, "sync"), false, "v1", false, 0},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			snap, _ := sync(t, cfg, repo(two, open(5, 1, "sync")), true, emptyProject())
			state := repo(two, tt.issue)
			if !tt.complete {
				state.Milestones = nil
			}
			after, _ := sync(t, cfg, state, tt.complete, snap)
			i := find(t, after, "issue:5")
			if got := sectionName(after, i.SectionGID); got != tt.section || i.Completed != tt.completed {
				t.Errorf("in %q, completed %v", got, i.Completed)
			}
			for m := 1; m <= 2; m++ {
				if got := slices.Contains(find(t, after, fmt.Sprint("milestone:", m)).DependencyGIDs, i.GID); got != (m == tt.blocks) {
					t.Errorf("blocks milestone %d: %v", m, got)
				}
			}
		})
	}

	t.Run("placed by a person", func(t *testing.T) {
		snap, _ := sync(t, cfg, repo(v1(), open(5, 0, "sync")), true, emptyProject())
		snap.Sections = append(snap.Sections, asana.Ref{GID: "101", Name: "Next"})
		find(t, snap, "issue:5").SectionGID = "101"
		if _, plan := sync(t, cfg, repo(v1(), open(5, 0, "sync")), true, snap); len(plan) > 0 {
			t.Errorf("plan = %s", dump(plan))
		}
	})
	t.Run("first section is a milestone's", func(t *testing.T) {
		snap := emptyProject()
		snap.Sections = []asana.Ref{{GID: "100", Name: "v1"}, {GID: "101", Name: "Inbox"}}
		after, _ := sync(t, cfg, repo(v1(), open(5, 0, "sync")), true, snap)
		if got := sectionName(after, find(t, after, "issue:5").SectionGID); got != "Inbox" {
			t.Errorf("issue is in %q", got)
		}
	})
	t.Run("first section is another repository's milestone", func(t *testing.T) {
		snap := emptyProject()
		snap.Sections = append(snap.Sections, asana.Ref{GID: "101", Name: "Inbox"})
		snap.Tasks = []asana.Task{{GID: "5000", SectionGID: "100", CustomFields: map[string]asana.Value{"1": {Text: "8#milestone:4"}}}}
		after, _ := sync(t, cfg, repo(nil, open(5, 0, "sync")), true, snap)
		if got := sectionName(after, find(t, after, "issue:5").SectionGID); got != "Inbox" {
			t.Errorf("issue is in %q", got)
		}
	})
	t.Run("gate parked in the first section", func(t *testing.T) {
		snap, _ := sync(t, cfg, repo(v1(), open(5, 1, "sync")), true, emptyProject())
		find(t, snap, "milestone:1").SectionGID = "100"
		after, _ := sync(t, cfg, repo(v1(), open(5, 0, "sync")), true, snap)
		if got := sectionName(after, find(t, after, "issue:5").SectionGID); got != "Backlog" {
			t.Errorf("issue is in %q", got)
		}
	})
	closedMilestone := append(v1(), github.Milestone{Number: 2, Title: "v2", Closed: true}) // never gets a gate
	for _, tt := range []struct {
		name     string
		existing bool // the task is in v1's section
		issue    github.Issue
		complete bool
		section  string
	}{
		{"moved, full sync", true, open(5, 0, "sync"), true, "No milestone"},
		{"moved, event", true, open(5, 0, "sync"), false, "No milestone"},
		{"moved, label lost too", true, open(5, 0), true, "No milestone"},
		{"new, full sync", false, open(5, 0, "sync"), true, "No milestone"},
		{"new, event", false, open(5, 0, "sync"), false, "No milestone"},
		{"moved to a milestone without a gate, full sync", true, open(5, 2, "sync"), true, "No milestone"},
		{"moved to a milestone the event lacks", true, open(5, 2, "sync"), false, "v1"},
		{"new in a milestone without a gate", false, open(5, 2, "sync"), true, "No milestone"},
		{"still in the milestone", true, open(5, 1, "sync"), true, "v1"},
	} {
		t.Run("only milestone sections: "+tt.name, func(t *testing.T) {
			snap := emptyProject()
			snap.Sections[0].Name = "v1"
			before := repo(v1())
			if tt.existing {
				before.Issues = []github.Issue{open(5, 1, "sync")}
			}
			snap, _ = sync(t, cfg, before, true, snap)
			state := repo(closedMilestone, tt.issue)
			if !tt.complete {
				state.Milestones = nil
			}
			after, _ := sync(t, cfg, state, tt.complete, snap)
			if got := sectionName(after, find(t, after, "issue:5").SectionGID); got != tt.section {
				t.Errorf("issue is in %q, want %q", got, tt.section)
			}
			want := 1
			if tt.section == "No milestone" {
				want = 2
			}
			if len(after.Sections) != want {
				t.Errorf("sections = %v", after.Sections)
			}
			// The section is found again under another name, and used, not repeated.
			after.Sections[want-1].Name += "!"
			if tt.section == "No milestone" {
				state.Issues = append(state.Issues, open(6, 0, "sync"))
				after, _ = sync(t, cfg, state, tt.complete, after)
				if len(after.Sections) != 2 || find(t, after, "issue:6").SectionGID != after.Sections[1].GID {
					t.Errorf("sections = %v", after.Sections)
				}
			}
		})
	}
	t.Run("only milestone sections, two issues", func(t *testing.T) {
		snap := emptyProject()
		snap.Sections[0].Name = "v1"
		after, _ := sync(t, cfg, repo(v1(), open(5, 0, "sync"), open(6, 0, "sync")), true, snap)
		if len(after.Sections) != 2 || find(t, after, "issue:5").SectionGID != find(t, after, "issue:6").SectionGID {
			t.Errorf("got %s", dump(after))
		}
	})
	t.Run("only milestone sections, milestones off", func(t *testing.T) {
		snap := emptyProject()
		snap.Sections[0].Name = "v1"
		snap, _ = sync(t, cfg, repo(v1()), true, snap)
		off := testConfig()
		off.Filters.SyncMilestones = false
		if after, _ := sync(t, off, repo(nil, open(5, 0)), true, snap); len(after.Sections) != 1 {
			t.Errorf("sections = %v", after.Sections)
		}
	})
}

// spec: planner / Items missing from GitHub
func TestPlanMissing(t *testing.T) {
	snap, _ := sync(t, testConfig(), repo(v1(), open(1, 1), open(2, 1)), true, emptyProject())

	t.Run("full sync", func(t *testing.T) {
		after, _ := sync(t, testConfig(), repo(v1(), open(2, 1)), true, snap)
		i := find(t, after, "issue:1")
		if got, _ := blocking(t, after); !i.Completed || i.CustomFields["5"].OptionGIDs[0] != "51" || !slices.Equal(got, []int{2}) {
			t.Errorf("issue 1 = %s; blocked by %v", dump(i), got)
		}
	})
	t.Run("everything gone", func(t *testing.T) {
		after, _ := sync(t, testConfig(), repo(nil), true, snap)
		for _, task := range after.Tasks {
			if !task.Completed || len(task.DependencyGIDs) > 0 {
				t.Errorf("task = %s", dump(task))
			}
		}
	})
	t.Run("event", func(t *testing.T) {
		after, _ := sync(t, testConfig(), repo(nil, open(2, 0)), false, snap)
		if !reflect.DeepEqual(find(t, after, "issue:1"), find(t, snap, "issue:1")) || find(t, after, "milestone:1").Completed {
			t.Errorf("got %s", dump(after))
		}
	})
	t.Run("pull request event", func(t *testing.T) {
		m := v1()
		m[0].ClosedIssues = 3
		plan := mustPlan(t, testConfig(), repo(m), false, snap)
		if len(plan) != 1 || plan[0].Op != UpdateTask || !reflect.DeepEqual(plan[0].Fields.CustomFields, map[string]any{"3": 50.0}) {
			t.Errorf("plan = %s", dump(plan))
		}
	})
}

// spec: planner / Field settings are checked first
func TestPlanChecksFields(t *testing.T) {
	tests := []struct {
		name   string
		change func(*asana.Snapshot, *config.Config)
		want   []string // one per problem
	}{
		{"two wrong settings", func(s *asana.Snapshot, _ *config.Config) {
			s.CustomFields[2].Type = "text"
			s.CustomFields = slices.Delete(s.CustomFields, 4, 5)
		}, []string{"mappings.milestone_progress_field_gid: field 3", "mappings.status_field: the project has no field 5"}},
		{"every type", func(s *asana.Snapshot, _ *config.Config) {
			for i := range s.CustomFields {
				s.CustomFields[i].Type = "date"
			}
		}, []string{"correlation_field_gid", "repo_field", "progress_field_gid", "gh_url_field_gid", "status_field", "label_fields[0]", "label_fields[1]"}},
		{"disabled option", func(s *asana.Snapshot, _ *config.Config) { s.CustomFields[1].EnumOptions[0].Enabled = false }, []string{"repo_field: field 2 has no enabled option 20"}},
		{"unknown options", func(_ *asana.Snapshot, c *config.Config) {
			c.Mappings.StatusField.InProgressOptionGID = ptr("59")
			c.Mappings.LabelFields[1].Labels["new"] = "79"
		}, []string{"status_field: field 5 has no enabled option 59", "label_fields[1]: field 7 has no enabled option 79"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			snap, cfg := emptyProject(), testConfig()
			tt.change(snap, cfg)
			plan, _, err := Plan(cfg, repo(v1()), true, snap)
			if err == nil || plan != nil {
				t.Fatalf("got %v, %v; want only an error", plan, err)
			}
			lines := strings.Split(err.Error(), "\n")[1:]
			if len(lines) != len(tt.want) {
				t.Fatalf("problems = %q, want %d", lines, len(tt.want))
			}
			for i, w := range tt.want {
				if !strings.Contains(lines[i], w) {
					t.Errorf("problem %q does not say %q", lines[i], w)
				}
			}
		})
	}
	t.Run("only the required field", func(t *testing.T) {
		cfg := testConfig()
		cfg.Mappings = config.Mappings{CorrelationFieldGID: "1"}
		snap := emptyProject()
		snap.CustomFields = snap.CustomFields[:1]
		sync(t, cfg, repo(v1(), open(1, 1, "bug")), true, snap)
	})
}

// FuzzPlan runs histories of GitHub changes, event and full syncs, and edits by
// people. What must hold after a full sync is counted from the GitHub state.
//
// spec: planner / Nothing to do when in step
// spec: planner / Blocking links within Asana's limit
// spec: planner / Items missing from GitHub
func FuzzPlan(f *testing.F) {
	for seed := range uint64(300) {
		f.Add(seed)
	}
	f.Fuzz(func(t *testing.T, seed uint64) {
		r := rand.New(rand.NewPCG(seed, 1))
		pick := func(s ...string) string { return s[r.IntN(len(s))] }
		cfg := testConfig()
		cfg.Filters.SyncReleases = r.IntN(2) == 0
		cfg.Filters.Issues.RequireMilestone = r.IntN(3) == 0
		snap := emptyProject()
		snap.CustomFields[2].Format = pick("none", "percentage")
		person := asana.Task{GID: "900", Name: "By a person", SectionGID: "100"}
		malformed := asana.Task{GID: "901", Name: "Bad key", SectionGID: "100", CustomFields: map[string]asana.Value{"1": {Text: pick("9#milestone:0", "9#issue:0", "9#issue:-1")}}}
		snap.Tasks = append(snap.Tasks, person, malformed)
		if r.IntN(3) == 0 {
			snap.Sections[0].Name = "0a" // so that every section may hold a gate
		}

		outside := 70000
		for range 6 {
			state := repo(nil)
			for n := range r.IntN(4) {
				if r.IntN(4) > 0 {
					state.Milestones = append(state.Milestones, github.Milestone{Number: n + 1, Title: fmt.Sprint(n, pick("a", "b")), Closed: r.IntN(4) == 0,
						OpenIssues: r.IntN(9), ClosedIssues: r.IntN(9)})
				}
			}
			slices.Reverse(state.Milestones)
			if len(state.Milestones) > 1 && r.IntN(3) == 0 { // titles change places
				state.Milestones[0].Title, state.Milestones[1].Title = state.Milestones[1].Title, state.Milestones[0].Title
			}
			for n := range r.IntN(60) {
				i := open(100+n, 0)
				if len(state.Milestones) > 0 && r.IntN(5) > 0 {
					i.Milestone = state.Milestones[r.IntN(1+r.IntN(len(state.Milestones)))].Number
				}
				i.Closed = r.IntN(5) == 0
				for _, l := range []string{"Bug", "p1", "P2", "wontfix", "doing"} {
					if r.IntN(6) == 0 {
						i.Labels = append(i.Labels, l)
					}
				}
				state.Issues = append(state.Issues, i)
			}
			state.Releases = []github.Release{{Tag: pick("0a", "v1b", "2a"), Prerelease: r.IntN(2) == 0}}

			// People edit what the sync made.
			for i := range snap.Tasks {
				task := &snap.Tasks[i]
				if task.GID == person.GID || task.GID == malformed.GID || r.IntN(4) > 0 {
					continue
				}
				free := 30 - links(snap, task.GID)
				switch r.IntN(7) {
				case 0:
					task.Name = "Edited"
				case 1:
					task.Completed = !task.Completed
				case 2:
					task.SectionGID = snap.Sections[r.IntN(len(snap.Sections))].GID
				case 3:
					if free > 0 && links(snap, person.GID) < 30 && !slices.Contains(task.DependencyGIDs, person.GID) {
						task.DependencyGIDs = append(task.DependencyGIDs, person.GID)
					}
				case 4:
					task.CustomFields["7"] = option("72")
				case 5: // use up all but at most 2 links
					for range free - r.IntN(3) {
						outside++
						task.DependencyGIDs = append(task.DependencyGIDs, fmt.Sprint(outside))
					}
				case 6: // block a gate by hand
					g := &snap.Tasks[r.IntN(len(snap.Tasks))]
					if strings.Contains(g.CustomFields["1"].Text, "#milestone:") && g.GID != task.GID && g.GID != malformed.GID &&
						free > 0 && links(snap, g.GID) < 30 && !slices.Contains(g.DependencyGIDs, task.GID) {
						g.DependencyGIDs = append(g.DependencyGIDs, task.GID)
					}
				}
			}

			if r.IntN(2) == 0 { // an event about one issue, or a pull request's milestone
				event := repo(nil)
				if len(state.Issues) > 0 && r.IntN(3) > 0 {
					event.Issues = state.Issues[:1]
				}
				for _, m := range state.Milestones {
					if len(event.Issues) == 0 || event.Issues[0].Milestone == m.Number {
						event.Milestones = []github.Milestone{m}
					}
				}
				before := clone(snap)
				snap, _ = sync(t, cfg, event, false, snap)
				checkEvent(t, event, before, snap)
			}
			before := clone(snap)
			snap, _ = sync(t, cfg, state, true, snap)
			checkFullSync(t, cfg, state, before, snap)
		}
	})
}

// checkEvent requires that an event changes no task and no link of an item that
// it does not show.
func checkEvent(t *testing.T, event *github.RepoState, before, after *asana.Snapshot) {
	t.Helper()
	shown := map[string]bool{}
	for _, m := range event.Milestones {
		shown[fmt.Sprint("9#milestone:", m.Number)] = true
	}
	for _, i := range event.Issues {
		shown[fmt.Sprint("9#issue:", i.Number)] = true
	}
	hidden := func(s *asana.Snapshot, deps []string) []string {
		return slices.DeleteFunc(slices.Clone(deps), func(d string) bool {
			return slices.ContainsFunc(s.Tasks, func(t asana.Task) bool { return t.GID == d && shown[t.CustomFields["1"].Text] })
		})
	}
	for n, old := range before.Tasks {
		now := after.Tasks[n] // tasks are only ever appended
		was, is := hidden(before, old.DependencyGIDs), hidden(after, now.DependencyGIDs)
		if !slices.Equal(was, is) {
			t.Fatalf("event changed links of %s to items it does not show: %v, was %v", old.GID, is, was)
		}
		old.DependencyGIDs, now.DependencyGIDs = nil, nil
		if !shown[old.CustomFields["1"].Text] && !reflect.DeepEqual(old, now) {
			t.Fatalf("event changed a task it does not show: %s", dump(now))
		}
	}
}

func checkFullSync(t *testing.T, cfg *config.Config, state *github.RepoState, before, after *asana.Snapshot) {
	t.Helper()
	tasks := map[string]*asana.Task{}
	for i := range after.Tasks {
		key := after.Tasks[i].CustomFields["1"].Text
		if key != "" && tasks[key] != nil {
			t.Fatalf("two tasks for %s", key)
		}
		tasks[key] = &after.Tasks[i]
	}
	for _, old := range before.Tasks {
		i := slices.IndexFunc(after.Tasks, func(t asana.Task) bool { return t.GID == old.GID })
		if i < 0 {
			t.Fatalf("task %s was removed", old.GID)
		}
		now := after.Tasks[i]
		if slices.Contains(old.DependencyGIDs, "900") && !slices.Contains(now.DependencyGIDs, "900") {
			t.Fatalf("a person's link was removed from %s", old.GID)
		}
		if slices.Contains(old.CustomFields["7"].OptionGIDs, "72") && !slices.Contains(now.CustomFields["7"].OptionGIDs, "72") {
			t.Fatalf("a person's option was removed from %s", old.GID)
		}
		if (old.GID == "900" || old.GID == "901") && !reflect.DeepEqual(old, now) {
			t.Fatalf("a person's task changed: %s", dump(now))
		}
	}
	isIssue, gateSections := map[string]bool{}, map[string]bool{}
	for key, task := range tasks {
		var n int
		if c, _ := fmt.Sscanf(key, "9#issue:%d", &n); c == 1 && n > 0 {
			isIssue[task.GID] = true
		}
		if c, _ := fmt.Sscanf(key, "9#milestone:%d", &n); c == 1 && n > 0 {
			gateSections[task.SectionGID] = true
		}
	}
	blockers := map[int]map[string]bool{}
	alive := map[string]bool{}
	for _, i := range state.Issues {
		key := fmt.Sprint("9#issue:", i.Number)
		alive[key] = true
		excluded := slices.Contains(i.Labels, "wontfix")
		wanted := !i.Closed && !excluded && (i.Milestone > 0 || !cfg.Filters.Issues.RequireMilestone)
		task := tasks[key]
		if task == nil {
			if wanted {
				t.Fatalf("no task for issue %d", i.Number)
			}
			continue
		}
		if task.Completed != (i.Closed || excluded) || task.Name != i.Title {
			t.Fatalf("issue %+v has task %s", i, dump(task))
		}
		if tasks[fmt.Sprint("9#milestone:", i.Milestone)] == nil && gateSections[task.SectionGID] || i.Milestone == 0 && gateSections[task.SectionGID] {
			t.Fatalf("issue %+v is in a milestone's section", i)
		}
		if wanted && i.Milestone > 0 {
			if blockers[i.Milestone] == nil {
				blockers[i.Milestone] = map[string]bool{}
			}
			blockers[i.Milestone][task.GID] = true
		}
	}
	for _, m := range state.Milestones {
		key := fmt.Sprint("9#milestone:", m.Number)
		alive[key] = true
		g := tasks[key]
		if g == nil {
			if !m.Closed {
				t.Fatalf("no gate for milestone %d", m.Number)
			}
			continue
		}
		if sectionName(after, g.SectionGID) != m.Title || g.Name != "[Gate] app: "+m.Title {
			t.Fatalf("milestone %+v has gate %s in %q", m, dump(g), sectionName(after, g.SectionGID))
		}
		linked := map[string]bool{}
		for _, d := range g.DependencyGIDs {
			if isIssue[d] {
				if !blockers[m.Number][d] {
					t.Fatalf("gate %d is blocked by %s", m.Number, d)
				}
				linked[d] = true
			}
		}
		if len(linked) > 20 {
			t.Fatalf("gate %d has %d links", m.Number, len(linked))
		}
		// Fewer than 20 needs a reason for each open issue left out.
		for d := range blockers[m.Number] {
			if len(linked) < 20 && !linked[d] && links(after, g.GID) < 30 && links(after, d) < 30 {
				t.Fatalf("gate %d has %d links and lacks %s", m.Number, len(linked), d)
			}
		}
		for _, i := range state.Issues {
			if task := tasks[fmt.Sprint("9#issue:", i.Number)]; task != nil && i.Milestone == m.Number && task.SectionGID != g.SectionGID {
				t.Fatalf("issue %d is not in the section of milestone %d", i.Number, m.Number)
			}
		}
	}
	for key, task := range tasks {
		if key != "" && task.GID != "901" && !alive[key] && !task.Completed {
			t.Fatalf("%s is gone from GitHub but its task is open", key)
		}
	}
}
