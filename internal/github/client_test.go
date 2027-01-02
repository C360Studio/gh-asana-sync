package github

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"reflect"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// fakeGitHub answers "path" or "path?page=n" with a JSON body, linking to the
// next page while there is one. A body that is a number is a bare status code.
func fakeGitHub(t *testing.T, replies map[string]string) *Client {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if got := r.Header.Get("Authorization"); got != "Bearer secret" {
			t.Errorf("%s: Authorization = %q", r.URL, got)
		}
		q := r.URL.Query()
		if strings.HasSuffix(r.URL.Path, "/issues") || strings.HasSuffix(r.URL.Path, "/milestones") {
			if q.Get("state") != "all" {
				t.Errorf("%s: lists only some states", r.URL)
			}
		}
		page := 1
		fmt.Sscan(q.Get("page"), &page)
		key := func(p int) string {
			if p == 1 {
				return r.URL.Path
			}
			return fmt.Sprintf("%s?page=%d", r.URL.Path, p)
		}
		body, ok := replies[key(page)]
		if !ok {
			t.Errorf("unexpected request %s", r.URL)
			w.WriteHeader(http.StatusTeapot)
			return
		}
		if _, ok := replies[key(page+1)]; ok {
			q.Set("page", fmt.Sprint(page+1))
			next := "http://" + r.Host + r.URL.Path + "?" + q.Encode()
			q.Set("page", "1")
			first := "http://" + r.Host + r.URL.Path + "?" + q.Encode()
			w.Header().Set("Link", fmt.Sprintf(`<%s>; rel="first", <%s>; rel="next"`, first, next))
		}
		var status int
		if n, _ := fmt.Sscanf(body, "%d", &status); n == 1 {
			w.WriteHeader(status)
			return
		}
		fmt.Fprint(w, body)
	}))
	t.Cleanup(srv.Close)
	return &Client{BaseURL: srv.URL, Token: "secret"}
}

// What completes an issue or a milestone that has a number, and a release that
// has a tag.
const (
	issueRest     = `,"title":"T","html_url":"u","state":"open","labels":[],"milestone":null`
	milestoneRest = `,"title":"T","html_url":"u","state":"open","due_on":null,"open_issues":0,"closed_issues":0`
	releaseRest   = `,"draft":false,"prerelease":false`
)

func snapshotReplies() map[string]string {
	return map[string]string{
		"/repos/octocat/hello-world": `{"id":42,"full_name":"octocat/Hello-World"}`,
		"/repositories/42/issues": `[
			{"number":1,"title":"One","html_url":"u1","state":"closed","labels":[{"name":"Bug"},{"name":"p1"}],"milestone":{"number":7}},
			{"number":2,"title":"PR","state":"open","pull_request":{"url":"x"}}]`,
		"/repositories/42/issues?page=2":     `[{"number":3,"title":"PR","state":"closed","pull_request":{"url":"x"}}]`,
		"/repositories/42/issues?page=3":     `[{"number":4,"title":"Four","html_url":"u4","state":"open","labels":[],"milestone":null}]`,
		"/repositories/42/milestones":        `[{"number":7,"title":"v1","html_url":"m7","state":"open","due_on":"2026-01-31T08:00:00Z","open_issues":2,"closed_issues":3}]`,
		"/repositories/42/milestones?page=2": `[{"number":8,"title":"v2","html_url":"m8","state":"closed","due_on":null,"open_issues":0,"closed_issues":0}]`,
		"/repositories/42/releases":          `[{"tag_name":"v3","draft":true,"prerelease":false},{"tag_name":"v2-rc1","name":"RC","html_url":"r2","draft":false,"prerelease":true}]`,
		"/repositories/42/releases?page=2":   `[{"tag_name":"v1","name":"First","html_url":"r1","draft":false,"prerelease":false}]`,
	}
}

// spec: github / Complete repository snapshot
// spec: github / Normalized GitHub state
// spec: github / Permanent repository ID
func TestState(t *testing.T) {
	c := fakeGitHub(t, snapshotReplies())
	c.BaseURL += "/" // as someone may well type it
	got, err := c.State(context.Background(), "octocat/hello-world")
	if err != nil {
		t.Fatal(err)
	}
	want := &RepoState{
		RepoID: 42, Repo: "octocat/Hello-World",
		Issues: []Issue{
			{Number: 1, Title: "One", URL: "u1", Closed: true, Labels: []string{"Bug", "p1"}, Milestone: 7},
			{Number: 4, Title: "Four", URL: "u4"},
		},
		Milestones: []Milestone{
			{Number: 7, Title: "v1", URL: "m7", DueOn: "2026-01-31", OpenIssues: 2, ClosedIssues: 3},
			{Number: 8, Title: "v2", URL: "m8", Closed: true},
		},
		Releases: []Release{
			{Tag: "v2-rc1", Name: "RC", URL: "r2", Prerelease: true},
			{Tag: "v1", Name: "First", URL: "r1"},
		},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got  %+v\nwant %+v", got, want)
	}
}

// spec: github / Complete repository snapshot
func TestStateIsAllOrNothing(t *testing.T) {
	// Each request in turn fails, or succeeds with a damaged reply.
	for path := range snapshotReplies() {
		for _, reply := range []string{"502", `[{"number":`, ``, `null`, `[]junk`, `[][]`, `[{}]`, `[null]`, `{}`} {
			t.Run(path+" "+reply, func(t *testing.T) {
				replies := snapshotReplies()
				replies[path] = reply
				got, err := fakeGitHub(t, replies).State(context.Background(), "octocat/hello-world")
				if err == nil || got != nil {
					t.Errorf("got %+v, %v; want only an error", got, err)
				}
			})
		}
	}
	const base = "/repositories/42"
	for path, reply := range map[string]string{
		"/repos/octocat/hello-world": `{"id":42,"full_name":"octocat/Hello-World"}junk`,
		base + "/issues":             `[{"number":1` + issueRest + `},{"title":"no number","pull_request":{}}]`,
		base + "/issues?page=2":      `[{"number":1,"title":"T","html_url":"u","state":"open","labels":[],"milestone":{"title":"no number"}}]`,
		base + "/milestones?page=2":  `[{"number":-1` + milestoneRest + `}]`,
		base + "/releases?page=2":    `[{"tag_name":"v1"` + releaseRest + `},{"name":"no tag"` + releaseRest + `}]`,
	} {
		t.Run(path+" "+reply, func(t *testing.T) {
			replies := snapshotReplies()
			replies[path] = reply
			got, err := fakeGitHub(t, replies).State(context.Background(), "octocat/hello-world")
			if err == nil || got != nil {
				t.Errorf("got %+v, %v; want only an error", got, err)
			}
		})
	}
	for _, reply := range []string{`{"id":42}`, `{"full_name":"o/r"}`} {
		t.Run("repository "+reply, func(t *testing.T) {
			got, err := fakeGitHub(t, map[string]string{"/repos/o/r": reply}).State(context.Background(), "o/r")
			if err == nil || got != nil {
				t.Errorf("got %+v, %v; want only an error", got, err)
			}
		})
	}
}

// spec: github / Complete repository snapshot
func TestStateEmptyRepository(t *testing.T) {
	got, err := fakeGitHub(t, map[string]string{
		"/repos/o/r":                  `{"id":42,"full_name":"o/r"}`,
		"/repositories/42/issues":     `[]`,
		"/repositories/42/milestones": ` [ ] `,
		"/repositories/42/releases":   `[{"tag_name":"","draft":true,"prerelease":false}]`, // a draft may lack a tag
	}).State(context.Background(), "o/r")
	if want := (&RepoState{RepoID: 42, Repo: "o/r"}); err != nil || !reflect.DeepEqual(got, want) {
		t.Errorf("got %+v, %v; want %+v", got, err, want)
	}
}

// A Link header may be split over several fields, and written in several ways.
//
// spec: github / Complete repository snapshot
func TestNextPageLink(t *testing.T) {
	rows := map[string][2]string{
		"issues":     {`[{"number":1` + issueRest + `}]`, `[{"number":2` + issueRest + `}]`},
		"milestones": {`[{"number":1` + milestoneRest + `}]`, `[{"number":2` + milestoneRest + `}]`},
		"releases":   {`[{"tag_name":"1"` + releaseRest + `}]`, `[{"tag_name":"2"` + releaseRest + `}]`},
	}
	for desc, links := range map[string][]string{
		"one field":        {`<?page=9>; rel="last", <?page=2>; rel="next"`},
		"second field":     {`<?page=9>; rel="last"`, `<?page=2>; rel="next"`},
		"first field":      {`<?page=2>; rel="next"`, `<?page=9>; rel="last"`},
		"unquoted":         {`<?page=9>; rel=last, <?page=2>; rel=next`},
		"another param":    {`<?page=2>; title="x"; rel="next"`},
		"comma in address": {`<?page=9&l=a,b>; rel="last", <?page=2&l=a,b>; rel="next"`},
	} {
		t.Run(desc, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				pages, ok := rows[strings.TrimPrefix(r.URL.Path, "/repositories/42/")]
				switch {
				case !ok:
					fmt.Fprint(w, `{"id":42,"full_name":"o/r"}`)
				case r.URL.Query().Get("page") == "":
					for _, l := range links {
						w.Header().Add("Link", l)
					}
					fmt.Fprint(w, pages[0])
				case r.URL.Query().Get("page") == "2":
					w.Header().Set("Link", `<?page=1>; rel="prev"`)
					fmt.Fprint(w, pages[1])
				default:
					t.Errorf("unexpected request %s", r.URL)
				}
			}))
			defer srv.Close()
			got, err := (&Client{BaseURL: srv.URL}).State(context.Background(), "o/r")
			want := &RepoState{
				RepoID: 42, Repo: "o/r",
				Issues:     []Issue{{Number: 1, Title: "T", URL: "u"}, {Number: 2, Title: "T", URL: "u"}},
				Milestones: []Milestone{{Number: 1, Title: "T", URL: "u"}, {Number: 2, Title: "T", URL: "u"}},
				Releases:   []Release{{Tag: "1"}, {Tag: "2"}},
			}
			if err != nil || !reflect.DeepEqual(got, want) {
				t.Errorf("got %+v, %v; want %+v", got, err, want)
			}
		})
	}
}

// spec: github / Current milestone counts
func TestMilestone(t *testing.T) {
	c := fakeGitHub(t, map[string]string{
		"/repositories/42/milestones/7": `{"number":7,"title":"v1","html_url":"m7","state":"open","due_on":null,"open_issues":0,"closed_issues":1}`,
		"/repositories/42/milestones/8": "404",
		"/repositories/42/milestones/9": "500",
	})
	got, err := c.Milestone(context.Background(), 42, 7)
	want := &Milestone{Number: 7, Title: "v1", URL: "m7", ClosedIssues: 1}
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Errorf("got %+v, %v; want %+v", got, err, want)
	}
	if got, err := c.Milestone(context.Background(), 42, 8); !errors.Is(err, ErrNotFound) || got != nil {
		t.Errorf("deleted milestone: got %+v, %v; want ErrNotFound", got, err)
	}
	if got, err := c.Milestone(context.Background(), 42, 9); err == nil || errors.Is(err, ErrNotFound) || got != nil {
		t.Errorf("server error: got %+v, %v; want an error other than ErrNotFound", got, err)
	}
	for _, reply := range []string{`null`, `{}`, ``, `{"number":7` + milestoneRest + `}junk`, `{"number":8` + milestoneRest + `}`} {
		c := fakeGitHub(t, map[string]string{"/repositories/42/milestones/7": reply})
		if got, err := c.Milestone(context.Background(), 42, 7); err == nil || errors.Is(err, ErrNotFound) || got != nil {
			t.Errorf("reply %q: got %+v, %v; want an error other than ErrNotFound", reply, got, err)
		}
	}
}

// Each field the sync uses is taken out of a complete item, set to null, or
// damaged, wherever GitHub sends such an item.
//
// spec: github / Incomplete items
// spec: github / Complete items without a value
func TestIncompleteItems(t *testing.T) {
	const base = "/repositories/42"
	listed := func(path string) func(*testing.T, string) error {
		return func(t *testing.T, item string) error {
			replies := snapshotReplies()
			replies[path] = "[" + item + "]"
			got, err := fakeGitHub(t, replies).State(t.Context(), "octocat/hello-world")
			if (got == nil) != (err != nil) {
				t.Errorf("got %+v with error %v", got, err)
			}
			return err
		}
	}
	event := func(name, action, key string) func(*testing.T, string) error {
		return func(t *testing.T, item string) error {
			env, handled, err := ParseEvent(name, []byte(`{"action":"`+action+`","repository":{"id":42,"full_name":"o/r"},"`+key+`":`+item+`}`))
			if handled == (err != nil) || err != nil && env != (EventEnvelope{}) {
				t.Errorf("got %+v, %v with error %v", env, handled, err)
			}
			return err
		}
	}
	single := func(t *testing.T, item string) error {
		got, err := fakeGitHub(t, map[string]string{base + "/milestones/7": item}).Milestone(t.Context(), 42, 7)
		if (got == nil) != (err != nil) {
			t.Errorf("got %+v with error %v", got, err)
		}
		return err
	}
	const gone = "" // the field is left out
	for _, kind := range []struct {
		name     string
		complete map[string]string // JSON of each field the sync uses
		nullable string            // the field that may be null
		damaged  [][2]string       // other values that must fail
		read     map[string]func(*testing.T, string) error
	}{
		{"issue", map[string]string{"number": `7`, "title": `"T"`, "html_url": `"u"`, "state": `"open"`, "labels": `[]`, "milestone": `{"number":1}`}, "milestone",
			[][2]string{{"title", `""`}, {"state", `"OPEN"`}, {"labels", `[{"name":"bug"},{}]`}},
			map[string]func(*testing.T, string) error{"list": listed(base + "/issues"), "event": event("issues", "edited", "issue")}},
		{"milestone", map[string]string{"number": `7`, "title": `"T"`, "html_url": `"u"`, "state": `"open"`, "due_on": `"2026-01-31T08:00:00Z"`, "open_issues": `0`, "closed_issues": `0`}, "due_on",
			[][2]string{{"title", `""`}, {"state", `"OPEN"`}},
			map[string]func(*testing.T, string) error{"list": listed(base + "/milestones"), "single": single,
				"event": event("milestone", "edited", "milestone"), "deleted event": event("milestone", "deleted", "milestone")}},
		{"release", map[string]string{"tag_name": `"v1"`, "draft": `false`, "prerelease": `false`}, "", nil,
			map[string]func(*testing.T, string) error{"list": listed(base + "/releases"), "event": event("release", "published", "release")}},
	} {
		with := func(field, value string) string {
			var parts []string
			for k, v := range kind.complete {
				if k == field {
					v = value
				}
				if v != gone {
					parts = append(parts, fmt.Sprintf("%q:%s", k, v))
				}
			}
			return "{" + strings.Join(parts, ",") + "}"
		}
		for where, read := range kind.read {
			t.Run(kind.name+" "+where, func(t *testing.T) {
				if err := read(t, with("", "")); err != nil {
					t.Errorf("complete: %v", err)
				}
				bad := slices.Clone(kind.damaged)
				for field := range kind.complete {
					bad = append(bad, [2]string{field, gone})
					if field != kind.nullable {
						bad = append(bad, [2]string{field, "null"})
					} else if err := read(t, with(field, "null")); err != nil {
						t.Errorf("%s is null: %v", field, err)
					}
				}
				for _, b := range bad {
					// The message names the field in its own words.
					name := strings.NewReplacer("tag_name", "tag", "labels", "label").Replace(b[0])
					if b[0] == "number" && where == "single" {
						name = "milestone 0" // not the one that was asked for
					}
					if err := read(t, with(b[0], b[1])); err == nil || !strings.Contains(err.Error(), name) {
						t.Errorf("%s = %q: err = %v; want one that names it", b[0], b[1], err)
					}
				}
			})
		}
	}
}

// spec: github / Safe API requests
func TestRepositoryName(t *testing.T) {
	c := fakeGitHub(t, nil) // reports any request
	for _, repo := range []string{"", "r", "o/", "/r", "o/r/x", "https://github.com/o/r", "o/r?x=1", "o/r\n"} {
		if _, err := c.State(context.Background(), repo); err == nil {
			t.Errorf("State accepted %q", repo)
		}
	}
}

// spec: github / Safe API requests
func TestTokenStaysOnHost(t *testing.T) {
	var reached atomic.Int32
	other := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		reached.Add(1)
		fmt.Fprint(w, `{"id":42,"full_name":"o/r"}`)
	}))
	defer other.Close()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/repos/o/linked":
			fmt.Fprint(w, `{"id":42,"full_name":"o/linked"}`)
		case "/repositories/42/issues":
			w.Header().Set("Link", `<`+other.URL+`/x>; rel="next"`)
			fmt.Fprint(w, `[]`)
		case "/repos/o/redirected":
			http.Redirect(w, r, other.URL, http.StatusMovedPermanently)
		case "/repos/o/https":
			http.Redirect(w, r, "https://"+r.Host, http.StatusMovedPermanently)
		}
	}))
	defer srv.Close()
	c := &Client{BaseURL: srv.URL, Token: "secret"}
	for _, repo := range []string{"o/linked", "o/redirected", "o/https"} {
		got, err := c.State(context.Background(), repo)
		if err == nil || !strings.Contains(err.Error(), "refusing") || got != nil {
			t.Errorf("%s: got %+v, %v; want a refusal", repo, got, err)
		}
	}
	if n := reached.Load(); n != 0 {
		t.Errorf("the other host got %d requests", n)
	}
}

// GitHub redirects the old name of a renamed repository on the same host.
//
// spec: github / Complete repository snapshot
func TestRenamedRepository(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/repos/o/old":
			http.Redirect(w, r, "/repositories/1", http.StatusMovedPermanently)
		case "/repositories/1":
			fmt.Fprint(w, `{"id":42,"full_name":"o/new"}`)
		case "/repositories/42/issues", "/repositories/42/milestones", "/repositories/42/releases":
			fmt.Fprint(w, `[]`)
		default:
			t.Errorf("unexpected request %s", r.URL)
		}
	}))
	defer srv.Close()
	got, err := (&Client{BaseURL: srv.URL}).State(context.Background(), "o/old")
	if err != nil || got.Repo != "o/new" {
		t.Errorf("got %+v, %v; want o/new", got, err)
	}
}

// spec: github / Permanent repository ID
func TestReadByID(t *testing.T) {
	replies := snapshotReplies()
	replies["/repositories/42"] = `{"id":42,"full_name":"octocat/Renamed"}`
	got, err := fakeGitHub(t, replies).StateByID(t.Context(), 42)
	if err != nil || got.RepoID != 42 || got.Repo != "octocat/Renamed" || len(got.Issues) != 2 || len(got.Milestones) != 2 || len(got.Releases) != 2 {
		t.Errorf("got %+v, %v", got, err)
	}
	for _, reply := range []string{`{"id":43,"full_name":"o/r"}`, `{"id":42}`, "404"} {
		got, err := fakeGitHub(t, map[string]string{"/repositories/42": reply}).StateByID(t.Context(), 42)
		if err == nil || got != nil {
			t.Errorf("reply %q: got %+v, %v; want only an error", reply, got, err)
		}
	}
}

// spec: github / Safe API requests
func TestErrorMessages(t *testing.T) {
	const limit = `{"message":"API rate limit exceeded"}`
	tests := []struct {
		desc    string
		status  int
		headers map[string]string
		body    string
		want    string
	}{
		// 1700000000 is 2023-11-14 22:13:20 UTC.
		{"hourly limit", 403, map[string]string{"X-RateLimit-Remaining": "0", "X-RateLimit-Reset": "1700000000"}, limit,
			"403 Forbidden: API rate limit exceeded (rate limited; try again after 2023-11-14T22:13:20Z)"},
		{"short limit", 429, map[string]string{"Retry-After": "60", "X-RateLimit-Remaining": "0", "X-RateLimit-Reset": "1700000000"}, limit,
			"429 Too Many Requests: API rate limit exceeded (rate limited; Retry-After: 60)"},
		{"no permission", 403, map[string]string{"X-RateLimit-Remaining": "42", "X-RateLimit-Reset": "1700000000"}, `{"message":"Resource not accessible by integration"}`,
			"403 Forbidden: Resource not accessible by integration"},
		{"bad token", 401, nil, `{"message":"Bad credentials"}`, "401 Unauthorized: Bad credentials"},
		{"proxy page", 502, nil, `<html>`, "502 Bad Gateway"},
	}
	for _, tt := range tests {
		t.Run(tt.desc, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				for k, v := range tt.headers {
					w.Header().Set(k, v)
				}
				w.WriteHeader(tt.status)
				fmt.Fprint(w, tt.body)
			}))
			defer srv.Close()
			_, err := (&Client{BaseURL: srv.URL, Token: "secret"}).Milestone(context.Background(), 42, 7)
			want := "GET " + srv.URL + "/repositories/42/milestones/7: " + tt.want
			if err == nil || err.Error() != want {
				t.Errorf("got  %v\nwant %s", err, want)
			}
		})
	}
}

// spec: github / Safe API requests
func TestStopsWaiting(t *testing.T) {
	arrived := make(chan struct{}, 1)
	srv := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		arrived <- struct{}{}
		select {
		case <-r.Context().Done():
		case <-time.After(5 * time.Second): // fail the test instead of hanging it
		}
	}))
	defer srv.Close()
	c := &Client{BaseURL: srv.URL}

	ctx, cancel := context.WithCancel(context.Background())
	go func() {
		<-arrived
		cancel()
	}()
	if _, err := c.State(ctx, "o/r"); !errors.Is(err, context.Canceled) {
		t.Errorf("cancelled: err = %v", err)
	}

	defer func(d time.Duration) { requestTimeout = d }(requestTimeout)
	requestTimeout = 10 * time.Millisecond
	var timeout interface{ Timeout() bool }
	if _, err := c.State(context.Background(), "o/r"); !errors.As(err, &timeout) || !timeout.Timeout() {
		t.Errorf("slow reply: err = %v", err)
	}
}
