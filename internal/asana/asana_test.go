package asana

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
)

const token = "secret-token"

// answer is one scripted response. A zero status drops the connection.
type answer struct {
	status     int
	retryAfter string
	body       string
}

// fake answers requests in the given order and records them.
type fake struct {
	*Client
	waits []time.Duration

	mu       sync.Mutex // a dropped connection does not order the handler before the test
	requests []string
}

// sent returns the requests so far, as "METHOD path?query body".
func (f *fake) sent() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.requests)
}

func newFake(t *testing.T, answers ...answer) *fake {
	t.Helper()
	f := &fake{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, err := io.ReadAll(r.Body)
		if err != nil {
			t.Error(err)
		}
		if got := r.Header.Get("Authorization"); got != "Bearer "+token {
			t.Errorf("Authorization = %q", got)
		}
		f.mu.Lock()
		defer f.mu.Unlock()
		f.requests = append(f.requests, strings.TrimSpace(r.Method+" "+r.URL.RequestURI()+" "+string(body)))
		if len(f.requests) > len(answers) {
			t.Errorf("unexpected request %d: %s", len(f.requests), f.requests[len(f.requests)-1])
			w.WriteHeader(http.StatusTeapot)
			return
		}
		a := answers[len(f.requests)-1]
		if a.status == 0 {
			panic(http.ErrAbortHandler)
		}
		if a.retryAfter != "" {
			w.Header().Set("Retry-After", a.retryAfter)
		}
		if a.status == http.StatusFound {
			w.Header().Set("Location", "/elsewhere")
		}
		w.WriteHeader(a.status)
		io.WriteString(w, a.body)
	}))
	t.Cleanup(srv.Close)
	f.Client = New(srv.URL, token+"\n")
	f.sleep = func(_ context.Context, d time.Duration) error {
		f.waits = append(f.waits, d)
		return nil
	}
	return f
}

var (
	okProject = answer{200, "", `{"data":{"gid":"1","name":"P","workspace":{"gid":"9","name":"W"}}}`}
	created   = answer{201, "", `{"data":{"gid":"77"}}`}
	limited   = answer{429, "30", `{"errors":[{"message":"slow\n down"}]}`}
	fault     = answer{503, "", ""}
	dropped   = answer{}
)

// spec: asana-client / Safe retries
func TestRetries(t *testing.T) {
	const s = time.Second
	read := func(f *fake) error { _, err := f.Project(t.Context(), "1"); return err }
	update := func(f *fake) error { return f.UpdateTask(t.Context(), "1", TaskFields{}) }
	createTask := func(f *fake) error { _, err := f.CreateTask(t.Context(), "1", "2", TaskFields{}); return err }
	createSection := func(f *fake) error { _, err := f.CreateSection(t.Context(), "1", "S"); return err }

	for _, tc := range []struct {
		name    string
		call    func(*fake) error
		answers []answer        // all of them must be used
		waits   []time.Duration // for a backoff, the shortest allowed
		exact   bool            // the waits come from Retry-After
		err     string          // substring; empty means success
	}{
		{"rate limited read", read, []answer{limited, okProject}, []time.Duration{30 * s}, true, ""},
		{"rate limited create", createTask, []answer{limited, created}, []time.Duration{30 * s}, true, ""},
		{"longest allowed wait", read, []answer{{429, "120", ""}, okProject}, []time.Duration{120 * s}, true, ""},
		{"no wait asked", read, []answer{{429, "0", ""}, okProject}, []time.Duration{0}, true, ""},
		{"wait too long", read, []answer{{429, "121", ""}}, nil, true, "asked to wait 121 seconds"},
		{"wait too long to create", createTask, []answer{{429, "121", ""}}, nil, true, "asked to wait 121 seconds"},
		{"no Retry-After", read, []answer{{429, "", ""}, okProject}, []time.Duration{s}, false, ""},
		{"unusable Retry-After", read, []answer{{429, "-5", ""}, okProject}, []time.Duration{s}, false, ""},
		{"fault on read", read, []answer{fault, okProject}, []time.Duration{s}, false, ""},
		{"fault on update", update, []answer{{500, "", ""}, {200, "", ""}}, []time.Duration{s}, false, ""},
		{"dropped read", read, []answer{dropped, okProject}, []time.Duration{s}, false, ""},
		{"never recovers", read, []answer{fault, fault, fault, fault, fault}, []time.Duration{s, 2 * s, 4 * s, 8 * s}, false, "gave up after 5 attempts"},
		{"always limited", createTask, []answer{limited, limited, limited, limited, limited}, []time.Duration{30 * s, 30 * s, 30 * s, 30 * s}, true, "slow down (gave up after 5 attempts)"},
		{"fault on task create", createTask, []answer{{502, "", ""}}, nil, true, "502 Bad Gateway (it may have been created"},
		{"fault on section create", createSection, []answer{{500, "", ""}}, nil, true, "it may have been created"},
		{"dropped create", createTask, []answer{dropped}, nil, true, "it may have been created"},
		{"unreadable create", createTask, []answer{{201, "", "{"}}, nil, true, "it may have been created"},
		{"create without GID", createTask, []answer{{201, "", "{}"}}, nil, true, "it may have been created"},
		{"unreadable read", read, []answer{{200, "", "<html>"}}, nil, true, "unreadable response"},
		{"redirect", read, []answer{{302, "", ""}}, nil, true, "302 Found"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newFake(t, tc.answers...)
			err := tc.call(f)
			if tc.err == "" && err != nil || tc.err != "" && (err == nil || !strings.Contains(err.Error(), tc.err)) {
				t.Errorf("error = %v, want %q", err, tc.err)
			}
			if len(f.sent()) != len(tc.answers) {
				t.Errorf("%d requests, want %d", len(f.sent()), len(tc.answers))
			}
			if len(f.waits) != len(tc.waits) {
				t.Fatalf("waits = %v, want %v", f.waits, tc.waits)
			}
			for i, w := range tc.waits {
				longest := w
				if !tc.exact {
					longest += w / 2
				}
				if f.waits[i] < w || f.waits[i] > longest {
					t.Errorf("wait %d = %v, want %v to %v", i, f.waits[i], w, longest)
				}
			}
		})
	}
}

// spec: asana-client / Safe retries
func TestRejectedCreateIsNotCalledAmbiguous(t *testing.T) {
	for _, a := range []answer{{400, "", ""}, {429, "121", ""}} {
		_, err := newFake(t, a).CreateTask(t.Context(), "1", "", TaskFields{})
		if err == nil || strings.Contains(err.Error(), "may have been created") {
			t.Errorf("status %d: error = %v", a.status, err)
		}
	}
}

// spec: asana-client / Safe retries
func TestCancelDuringWait(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	f := newFake(t, answer{429, "100", ""})
	f.sleep = func(ctx context.Context, d time.Duration) error {
		cancel()
		return sleep(ctx, d)
	}
	start := time.Now()
	if _, err := f.Project(ctx, "1"); !errors.Is(err, context.Canceled) {
		t.Errorf("error = %v, want context.Canceled", err)
	}
	if d := time.Since(start); d > 50*time.Second {
		t.Errorf("returned after %v", d)
	}
	if len(f.sent()) != 1 {
		t.Errorf("%d requests, want 1", len(f.sent()))
	}
}

// spec: asana-client / Safe retries
func TestSleepWaits(t *testing.T) {
	start := time.Now()
	if err := sleep(t.Context(), 20*time.Millisecond); err != nil {
		t.Fatal(err)
	}
	if d := time.Since(start); d < 20*time.Millisecond {
		t.Errorf("slept %v", d)
	}
}

// spec: asana-client / Token stays private
func TestErrorHidesToken(t *testing.T) {
	_, err := newFake(t, answer{401, "", `{"errors":[{"message":"Not Authorized"}]}`}).Project(t.Context(), "1")
	const want = "asana: GET /projects/1: 401 Unauthorized: Not Authorized"
	if err == nil || err.Error() != want {
		t.Errorf("error = %v, want %s", err, want)
	}
	// A line break inside the token cannot be sent.
	_, _, err = New("http://127.0.0.1:0", "bad\nsecret").send(t.Context(), "GET", "/", nil)
	if err == nil || strings.Contains(err.Error(), "secret") {
		t.Errorf("error = %v", err)
	}
}

func page(offset string, items ...string) answer {
	next := "null"
	if offset != "" {
		next = fmt.Sprintf(`{"offset":%q}`, offset)
	}
	return answer{200, "", fmt.Sprintf(`{"data":[%s],"next_page":%s}`, strings.Join(items, ","), next)}
}

// spec: asana-client / Complete project snapshot
func TestSnapshot(t *testing.T) {
	half := 0.5
	f := newFake(t,
		page("s+2", `{"gid":"10","name":"Backlog"}`), page("", `{"gid":"11","name":"Done"}`),
		page("f2", `{"custom_field":{"gid":"20","name":"Status","type":"old","resource_subtype":"enum","enum_options":[{"gid":"21","name":"Open","enabled":true},{"gid":"22","name":"Old","enabled":false}]}}`),
		page("", `{"custom_field":{"gid":"23","name":"URL","resource_subtype":"text"}}`),
		page("t2", `{"gid":"30","name":"A","notes":"n","completed":true,"due_on":"2026-12-31","resource_subtype":"milestone",
			"dependencies":[{"gid":"31"},{"gid":"32"}],
			"memberships":[{"project":{"gid":"1"},"section":{"gid":"11"}},{"project":{"gid":"2"},"section":{"gid":"99"}}],
			"custom_fields":[
				{"gid":"20","enum_value":{"gid":"21","name":"Open"}},
				{"gid":"23","text_value":"x"},
				{"gid":"24","number_value":0.5},
				{"gid":"25","multi_enum_values":[{"gid":"26"},{"gid":"27"}]},
				{"gid":"28","text_value":null,"number_value":null,"enum_value":null}]}`),
		page("t3", `{"gid":"31","name":"B","due_on":null,"resource_subtype":"default_task","memberships":[{"project":{"gid":"1"},"section":null}]}`),
		page("", `{"gid":"32","name":"C"}`),
	)
	got, err := f.Snapshot(t.Context(), "1")
	if err != nil {
		t.Fatal(err)
	}
	want := &Snapshot{
		Sections: []Ref{{"10", "Backlog"}, {"11", "Done"}},
		CustomFields: []CustomField{
			{Ref{"20", "Status"}, "enum", []EnumOption{{Ref{"21", "Open"}, true}, {Ref{"22", "Old"}, false}}},
			{Ref{"23", "URL"}, "text", []EnumOption{}},
		},
		Tasks: []Task{
			{
				GID: "30", Name: "A", Notes: "n", Completed: true, DueOn: "2026-12-31", ResourceSubtype: "milestone",
				SectionGID: "11", DependencyGIDs: []string{"31", "32"},
				CustomFields: map[string]Value{
					"20": {OptionGIDs: []string{"21"}}, "23": {Text: "x"}, "24": {Number: &half}, "25": {OptionGIDs: []string{"26", "27"}},
				},
			},
			{GID: "31", Name: "B", ResourceSubtype: "default_task", CustomFields: map[string]Value{}},
			{GID: "32", Name: "C", CustomFields: map[string]Value{}},
		},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("snapshot = %+v\nwant %+v", got, want)
	}

	// The fields asked for are part of the contract: Asana leaves out the rest.
	const (
		fieldOpts = "custom_field.name%2Ccustom_field.resource_subtype%2Ccustom_field.enum_options.name%2Ccustom_field.enum_options.enabled"
		taskOpts  = "name%2Cnotes%2Ccompleted%2Cdue_on%2Cresource_subtype%2Cdependencies%2Cmemberships.project%2Cmemberships.section" +
			"%2Ccustom_fields.text_value%2Ccustom_fields.number_value%2Ccustom_fields.enum_value%2Ccustom_fields.multi_enum_values"
	)
	wantRequests := []string{
		"GET /projects/1/sections?limit=100&opt_fields=name",
		"GET /projects/1/sections?limit=100&offset=s%2B2&opt_fields=name",
		"GET /projects/1/custom_field_settings?limit=100&opt_fields=" + fieldOpts,
		"GET /projects/1/custom_field_settings?limit=100&offset=f2&opt_fields=" + fieldOpts,
		"GET /projects/1/tasks?limit=100&opt_fields=" + taskOpts,
		"GET /projects/1/tasks?limit=100&offset=t2&opt_fields=" + taskOpts,
		"GET /projects/1/tasks?limit=100&offset=t3&opt_fields=" + taskOpts,
	}
	if !slices.Equal(f.sent(), wantRequests) {
		t.Errorf("requests:\n%s\nwant:\n%s", strings.Join(f.sent(), "\n"), strings.Join(wantRequests, "\n"))
	}
}

// spec: asana-client / Complete project snapshot
func TestSnapshotFailsWhole(t *testing.T) {
	bad := answer{400, "", `{"errors":[{"message":"truncated"}]}`}
	for name, answers := range map[string][]answer{
		"sections":            {bad},
		"fields":              {page(""), bad},
		"second page":         {page(""), page(""), page("t2", `{"gid":"30"}`), bad},
		"answer without data": {page(""), page(""), {200, "", "{}"}},
	} {
		t.Run(name, func(t *testing.T) {
			f := newFake(t, answers...)
			if s, err := f.Snapshot(t.Context(), "1"); err == nil || s != nil {
				t.Errorf("snapshot = %+v, error = %v; want only an error", s, err)
			}
			if len(f.sent()) != len(answers) {
				t.Errorf("%d requests, want %d", len(f.sent()), len(answers))
			}
		})
	}
}

// spec: asana-client / Project writes
func TestWrites(t *testing.T) {
	for _, tc := range []struct {
		name string
		call func(*fake) (string, error)
		want string
	}{
		{"create section", func(f *fake) (string, error) { return f.CreateSection(t.Context(), "1", "v1") },
			`POST /projects/1/sections {"data":{"name":"v1"}}`},
		{"rename section", func(f *fake) (string, error) { return "77", f.RenameSection(t.Context(), "2", "v2") },
			`PUT /sections/2 {"data":{"name":"v2"}}`},
		{"create milestone", func(f *fake) (string, error) {
			return f.CreateTask(t.Context(), "1", "2", TaskFields{
				Name: new("Gate"), Notes: new("n"), DueOn: new("2026-12-31"), ResourceSubtype: new("milestone"),
				CustomFields: map[string]any{"5": "text", "6": 50},
			})
		}, `POST /tasks {"data":{"custom_fields":{"5":"text","6":50},"due_on":"2026-12-31","memberships":[{"project":"1","section":"2"}],"name":"Gate","notes":"n","projects":["1"],"resource_subtype":"milestone"}}`},
		{"create without section", func(f *fake) (string, error) {
			return f.CreateTask(t.Context(), "1", "", TaskFields{Name: new("T"), ResourceSubtype: new("default_task")})
		}, `POST /tasks {"data":{"name":"T","projects":["1"],"resource_subtype":"default_task"}}`},
		{"partial update", func(f *fake) (string, error) {
			return "77", f.UpdateTask(t.Context(), "3", TaskFields{Completed: new(false)})
		}, `PUT /tasks/3 {"data":{"completed":false}}`},
		{"clear values", func(f *fake) (string, error) {
			return "77", f.UpdateTask(t.Context(), "3", TaskFields{Notes: new(""), DueOn: new(""), CustomFields: map[string]any{"5": nil}})
		}, `PUT /tasks/3 {"data":{"custom_fields":{"5":null},"due_on":null,"notes":""}}`},
		{"move", func(f *fake) (string, error) { return "77", f.MoveTask(t.Context(), "3", "2") },
			`POST /sections/2/addTask {"data":{"task":"3"}}`},
		{"add dependencies", func(f *fake) (string, error) { return "77", f.AddDependencies(t.Context(), "3", []string{"4", "5"}) },
			`POST /tasks/3/addDependencies {"data":{"dependencies":["4","5"]}}`},
		{"remove dependencies", func(f *fake) (string, error) { return "77", f.RemoveDependencies(t.Context(), "3", []string{"4"}) },
			`POST /tasks/3/removeDependencies {"data":{"dependencies":["4"]}}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newFake(t, created)
			gid, err := tc.call(f)
			if err != nil || gid != "77" {
				t.Errorf("gid = %q, error = %v", gid, err)
			}
			if !slices.Equal(f.sent(), []string{tc.want}) {
				t.Errorf("requests = %v\nwant %s", f.sent(), tc.want)
			}
		})
	}
}

// spec: asana-client / Safe retries
func TestLinkAndMoveRepeatAfterFault(t *testing.T) {
	for name, call := range map[string]func(*fake) error{
		"rename": func(f *fake) error { return f.RenameSection(t.Context(), "2", "v2") },
		"move":   func(f *fake) error { return f.MoveTask(t.Context(), "3", "2") },
		"add":    func(f *fake) error { return f.AddDependencies(t.Context(), "3", []string{"4"}) },
		"remove": func(f *fake) error { return f.RemoveDependencies(t.Context(), "3", []string{"4"}) },
	} {
		t.Run(name, func(t *testing.T) {
			f := newFake(t, fault, answer{200, "", `{"data":{}}`})
			if err := call(f); err != nil {
				t.Fatal(err)
			}
			if len(f.sent()) != 2 || f.sent()[0] != f.sent()[1] {
				t.Errorf("requests = %v, want the same one twice", f.sent())
			}
		})
	}
}
