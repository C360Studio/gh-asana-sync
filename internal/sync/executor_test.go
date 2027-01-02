package sync

import (
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/C360Studio/gh-asana-sync/internal/asana"
)

// recorder is an Asana that gives what is created the GIDs 501, 502 and so on.
// It refuses the requests in refuse, keyed by "METHOD path", with the status given
// and a message that repeats the token.
func recorder(t *testing.T, refuse map[string]int) (*asana.Client, *[]string) {
	t.Helper()
	var sent []string
	next := 500
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, err := io.ReadAll(r.Body)
		if err != nil {
			t.Error(err)
		}
		request := r.Method + " " + r.URL.Path
		sent = append(sent, request+" "+string(body))
		if status := refuse[request]; status != 0 {
			w.Header().Set("Retry-After", "1000") // more than the client waits
			w.WriteHeader(status)
			io.WriteString(w, `{"errors":[{"message":"refused asana-pat"}]}`)
			return
		}
		if request == "POST /tasks" || request == "POST /projects/2/sections" {
			next++
			io.WriteString(w, `{"data":{"gid":"`+strconv.Itoa(next)+`"}}`)
			return
		}
		io.WriteString(w, `{"data":{}}`)
	}))
	t.Cleanup(srv.Close)
	return asana.New(srv.URL, "asana-pat"), &sent
}

func task(id, name string) Mutation {
	return Mutation{Op: CreateTask, ID: id, Name: name, Section: "new:s", Fields: &asana.TaskFields{Name: &name}}
}

// spec: sync-commands / Changes are made in one pass
func TestExecute(t *testing.T) {
	c, sent := recorder(t, nil)
	plan := []Mutation{
		{Op: CreateSection, ID: "new:s", Name: "v1"},
		{Op: RenameSection, ID: "11", Name: "v2"},
		task("new:gate", "Gate"),
		task("new:issue", "Issue"),
		{Op: CreateTask, ID: "new:loose", Name: "Loose", Fields: &asana.TaskFields{Completed: ptr(false)}},
		{Op: UpdateTask, ID: "12", Name: "T", Fields: &asana.TaskFields{Completed: ptr(true)}},
		{Op: MoveTask, ID: "12", Name: "T", Section: "new:s"},
		{Op: RemoveDependencies, ID: "13", Name: "G", Dependencies: []string{"12"}},
		{Op: AddDependencies, ID: "new:gate", Name: "Gate", Dependencies: []string{"new:issue", "12"}},
	}
	before := dump(plan)
	done, err := Execute(t.Context(), c, "2", plan)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{
		`POST /projects/2/sections {"data":{"name":"v1"}}`,
		`PUT /sections/11 {"data":{"name":"v2"}}`,
		`POST /tasks {"data":{"memberships":[{"project":"2","section":"501"}],"name":"Gate","projects":["2"]}}`,
		`POST /tasks {"data":{"memberships":[{"project":"2","section":"501"}],"name":"Issue","projects":["2"]}}`,
		`POST /tasks {"data":{"completed":false,"projects":["2"]}}`,
		`PUT /tasks/12 {"data":{"completed":true}}`,
		`POST /sections/501/addTask {"data":{"task":"12"}}`,
		`POST /tasks/13/removeDependencies {"data":{"dependencies":["12"]}}`,
		`POST /tasks/502/addDependencies {"data":{"dependencies":["503","12"]}}`,
	}
	if !slices.Equal(*sent, want) {
		t.Errorf("sent\n%s\nwant\n%s", strings.Join(*sent, "\n"), strings.Join(want, "\n"))
	}
	if len(done) != len(plan) || strings.Contains(dump(done), "new:") {
		t.Errorf("done = %s", dump(done))
	}
	if dump(plan) != before {
		t.Errorf("the plan was changed to %s", dump(plan))
	}
}

// spec: sync-commands / Failed changes
func TestExecuteFailures(t *testing.T) {
	section := Mutation{Op: CreateSection, ID: "new:s", Name: "v1"}
	link := func(op Op, gate string) Mutation {
		return Mutation{Op: op, ID: gate, Name: "G" + gate, Dependencies: []string{"30"}}
	}
	update := func(id string) Mutation {
		return Mutation{Op: UpdateTask, ID: id, Name: "T" + id, Fields: &asana.TaskFields{Completed: ptr(true)}}
	}
	for _, tc := range []struct {
		name   string
		plan   []Mutation
		refuse map[string]int
		sent   int
		done   []string // names
		err    string   // parts of the error, separated by |
	}{
		{"create", []Mutation{section, task("new:a", "A"), task("new:b", "B")}, map[string]int{"POST /tasks": 400}, 2, []string{"v1"}, `create_task "A": |refused`},
		{"update", []Mutation{update("1"), update("2"), update("3")}, map[string]int{"PUT /tasks/2": 400}, 2, []string{"T1"}, `update_task "T2": |refused`},
		{"rejected links", []Mutation{link(RemoveDependencies, "1"), link(RemoveDependencies, "2"), link(AddDependencies, "3"), link(AddDependencies, "4")},
			map[string]int{"POST /tasks/1/removeDependencies": 400, "POST /tasks/3/addDependencies": 403}, 4, []string{"G2", "G4"}, `remove_dependencies "G1": |add_dependencies "G3": `},
		{"outage while linking", []Mutation{link(AddDependencies, "1"), link(AddDependencies, "2")}, map[string]int{"POST /tasks/1/addDependencies": 429}, 1, nil, `add_dependencies "G1": |429`},
		{"placeholder never created", []Mutation{link(AddDependencies, "new:x"), update("1")}, nil, 0, nil, `"new:x"`},
		{"unknown operation", []Mutation{{Op: "paint", ID: "1"}, update("1")}, nil, 0, nil, "unknown operation"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c, sent := recorder(t, tc.refuse)
			done, err := Execute(t.Context(), c, "2", tc.plan)
			if len(*sent) != tc.sent {
				t.Errorf("sent %d requests, want %d: %q", len(*sent), tc.sent, *sent)
			}
			var names []string
			for _, m := range done {
				names = append(names, m.Name)
			}
			if !slices.Equal(names, tc.done) {
				t.Errorf("done = %q, want %q", names, tc.done)
			}
			if err == nil {
				t.Fatal("no error")
			}
			for part := range strings.SplitSeq(tc.err, "|") {
				if !strings.Contains(err.Error(), part) {
					t.Errorf("error = %q, want it to contain %q", err, part)
				}
			}
			if strings.Contains(err.Error(), "asana-pat") {
				t.Errorf("error = %q holds the token", err)
			}
			if tc.name == "rejected links" && !errors.Is(err, asana.ErrRejected) {
				t.Error("the cause is lost")
			}
		})
	}
}

// spec: sync-commands / Step summary
func TestCount(t *testing.T) {
	keyed := func(gid, key string) asana.Task {
		return asana.Task{GID: gid, CustomFields: map[string]asana.Value{"1": {Text: key}}}
	}
	snap := &asana.Snapshot{Tasks: []asana.Task{
		keyed("10", "9#milestone:1"), keyed("11", "9#milestone:2"), keyed("20", "9#issue:1"), keyed("21", "9#issue:2"), keyed("22", "9#issue:3"),
		keyed("23", "9#issue:3"),                                // a copy someone made
		keyed("30", "99#issue:1"), keyed("31", ""), {GID: "32"}, // not this repository's
		// Keys the planner ignores.
		keyed("40", "9#milestone:0"), keyed("41", "9#milestone:abc"), keyed("42", "9#milestone:01"), keyed("43", "9#milestone:-1"),
		keyed("50", "9#issue:0"), keyed("51", "9#issue:abc"), keyed("52", "9#issue:01"), keyed("53", "9#issue:"), keyed("54", "9#issue:1 "),
	}}
	create := func(id, key string) Mutation {
		return Mutation{Op: CreateTask, ID: id, Fields: &asana.TaskFields{CustomFields: map[string]any{"1": key}}}
	}
	gates, issues := Count(testConfig(), repo(nil), snap, []Mutation{
		{Op: CreateSection, ID: "900"},
		create("new:m", "9#milestone:3"), create("new:i", "9#issue:4"), create("new:j", "9#issue:5"),
		{Op: UpdateTask, ID: "20"}, {Op: MoveTask, ID: "20"}, {Op: MoveTask, ID: "21"},
		{Op: AddDependencies, ID: "11"}, {Op: AddDependencies, ID: "new:m"},
	})
	if want := (Counts{Created: 1, Updated: 1, Unchanged: 1}); gates != want {
		t.Errorf("gates = %+v, want %+v", gates, want)
	}
	if want := (Counts{Created: 2, Updated: 2, Unchanged: 1}); issues != want {
		t.Errorf("issues = %+v, want %+v", issues, want)
	}
}
