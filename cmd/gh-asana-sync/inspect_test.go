package main

import (
	"bytes"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/C360Studio/gh-asana-sync/internal/config"
)

const (
	projectBody  = `{"data":{"gid":"2","name":"Road \"map\"","workspace":{"gid":"1","name":"Acme"}}}`
	sectionsBody = `{"data":[{"gid":"3","name":"Next\nversion: 2"},{"gid":"4","name":"Done\u2028version: 2"}],"next_page":null}`
	fieldsBody   = `{"data":[
		{"custom_field":{"gid":"5","name":"GitHub <ID>","format":"none","resource_subtype":"text\u2028"}},
		{"custom_field":{"gid":"6","name":"Status","resource_subtype":"enum","enum_options":[
			{"gid":"7","name":"Open","enabled":true},{"gid":"8","name":"Old","enabled":false}]}}],"next_page":null}`
	emptyBody = `{"data":[],"next_page":null}`
)

// asanaServer answers project 2 with the given sections and fields, and 404 for
// everything else.
func asanaServer(t *testing.T, sections, fields string) string {
	t.Helper()
	return serve(t, map[string]string{
		"/projects/2": projectBody, "/projects/2/sections": sections, "/projects/2/custom_field_settings": fields,
	})
}

func serve(t *testing.T, bodies map[string]string) string {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body := bodies[r.URL.Path]
		if body == "" {
			w.WriteHeader(http.StatusNotFound)
			body = `{"errors":[{"message":"project: Unknown object: 404"}]}`
		}
		io.WriteString(w, body)
	}))
	t.Cleanup(srv.Close)
	return srv.URL
}

func mustInspect(t *testing.T, url string, args ...string) string {
	t.Helper()
	var stdout, stderr bytes.Buffer
	if code := inspect(append([]string{"--project", "2"}, args...), url, "pat", &stdout, &stderr); code != 0 || stderr.Len() > 0 {
		t.Fatalf("exit = %d, stderr = %q", code, stderr.String())
	}
	return stdout.String()
}

// spec: inspect / Config skeleton
func TestInspectSkeleton(t *testing.T) {
	got := mustInspect(t, asanaServer(t, sectionsBody, fieldsBody))
	const want = `# Replace the placeholder, then check the file with: gh-asana-sync validate
version: 1
asana:
  workspace_gid: "1" # "Acme"
  project_gid: "2" # "Road \"map\""
filters:
  sync_milestones: false
  sync_releases: false
  # No issues sync without this; an empty filter syncs all of them.
  # issues: {}
mappings:
  # Required: a text field that only this tool writes.
  correlation_field_gid: "<text field GID>"
  # Optional: fill in and uncomment the ones to sync.
  # repo_field: {custom_field_gid: "", option_gid: ""}
  # milestone_progress_field_gid: ""
  # gh_url_field_gid: ""
  # status_field: {custom_field_gid: "", open_option_gid: "", closed_option_gid: ""}
  # label_fields: [{custom_field_gid: "", labels: {bug: ""}}]

# Sections:
#   3 "Next\nversion: 2"
#   4 "Done\u2028version: 2"
# Custom fields and their options:
#   5 "GitHub <ID>" ("text\u2028")
#   6 "Status" ("enum")
#     7 "Open"
#     8 "Old" (disabled)
`
	if got != want {
		t.Errorf("skeleton:\n%s\nwant:\n%s", got, want)
	}

	load := func(src string) (*config.Config, []string) {
		path := filepath.Join(t.TempDir(), "c.yaml")
		if err := os.WriteFile(path, []byte(src), 0o600); err != nil {
			t.Fatal(err)
		}
		return config.Load(path)
	}
	wantProblem := []string{`mappings.correlation_field_gid: must contain only digits, got "<text field GID>"`}
	if _, problems := load(got); !slices.Equal(problems, wantProblem) {
		t.Errorf("unchanged skeleton: problems = %q", problems)
	}
	filled := strings.Replace(got, "<text field GID>", "5", 1)
	c, problems := load(filled)
	if len(problems) > 0 {
		t.Fatalf("filled skeleton: problems = %q", problems)
	}
	if c.Asana.WorkspaceGID != "1" || c.Asana.ProjectGID != "2" || c.Mappings.CorrelationFieldGID != "5" ||
		c.Filters.SyncMilestones || c.Filters.SyncReleases || c.Filters.Issues != nil {
		t.Errorf("filled skeleton = %+v", c)
	}

	// The commented examples must be real settings.
	all := regexp.MustCompile(`(?m)^  # (\w+: ?[{\["])`).ReplaceAllString(strings.ReplaceAll(filled, `""`, `"7"`), "  $1")
	c, problems = load(all)
	if len(problems) > 0 {
		t.Fatalf("uncommented skeleton: problems = %q", problems)
	}
	if m := c.Mappings; c.Filters.Issues == nil || m.RepoField == nil || m.MilestoneProgressFieldGID == nil ||
		m.GHURLFieldGID == nil || m.StatusField == nil || len(m.LabelFields) != 1 {
		t.Errorf("uncommented skeleton = %+v", c)
	}
}

// spec: inspect / JSON output
func TestInspectJSON(t *testing.T) {
	for _, tc := range []struct{ sections, fields, want string }{
		{sectionsBody, fieldsBody, `{"workspace":{"gid":"1","name":"Acme"},"project":{"gid":"2","name":"Road \"map\""},` +
			`"sections":[{"gid":"3","name":"Next\nversion: 2"},{"gid":"4","name":"Done\u2028version: 2"}],` +
			`"custom_fields":[{"gid":"5","name":"GitHub <ID>","type":"text\u2028","enum_options":[]},` +
			`{"gid":"6","name":"Status","type":"enum","enum_options":[{"gid":"7","name":"Open","enabled":true},{"gid":"8","name":"Old","enabled":false}]}]}` + "\n"},
		{emptyBody, emptyBody, `{"workspace":{"gid":"1","name":"Acme"},"project":{"gid":"2","name":"Road \"map\""},"sections":[],"custom_fields":[]}` + "\n"},
	} {
		if got := mustInspect(t, asanaServer(t, tc.sections, tc.fields), "--json"); got != tc.want {
			t.Errorf("got  %s\nwant %s", got, tc.want)
		}
	}
}

// spec: inspect / Inspect failures
func TestInspectFailures(t *testing.T) {
	url := asanaServer(t, sectionsBody, `{"data":null}`)
	for _, tc := range []struct {
		args, token string
		code        int
		stderr      string // prefix
	}{
		{"", "pat", 2, "--project is required\nUsage of inspect:"},
		{"--project 2/../3", "pat", 2, "--project must contain only digits, got \"2/../3\"\nUsage of inspect:"},
		{"--project 2 extra", "pat", 2, "unexpected argument \"extra\"\nUsage of inspect:"},
		{"--nope", "pat", 2, "flag provided but not defined: -nope\nUsage of inspect:"},
		{"-h", "pat", 0, "Usage of inspect:"},
		{"--project 2", " \n", 1, "ASANA_PAT is not set"},
		{"--project 9", "pat", 1, "asana: GET /projects/9: 404 Not Found: project: Unknown object: 404\n"},
		{"--project 9 --json", "pat", 1, "asana: GET /projects/9: 404 Not Found: project: Unknown object: 404\n"},
		{"--project 2", "pat", 1, "asana: GET /projects/2/custom_field_settings: unexpected response: no data\n"},
	} {
		t.Run(tc.args, func(t *testing.T) {
			var stdout, stderr bytes.Buffer
			if code := inspect(strings.Fields(tc.args), url, tc.token, &stdout, &stderr); code != tc.code {
				t.Errorf("exit = %d, want %d", code, tc.code)
			}
			if stdout.Len() > 0 {
				t.Errorf("stdout = %q, want nothing", stdout.String())
			}
			if !strings.HasPrefix(stderr.String(), tc.stderr) {
				t.Errorf("stderr = %q, want prefix %q", stderr.String(), tc.stderr)
			}
		})
	}
}

// spec: inspect / Inspect failures
func TestInspectRejectsDamagedAnswers(t *testing.T) {
	for name, tc := range map[string]struct{ project, sections, fields string }{
		"empty project":      {`{}`, emptyBody, emptyBody},
		"null":               {`null`, emptyBody, emptyBody},
		"project without ID": {`{"data":{"workspace":{"gid":"1"}}}`, emptyBody, emptyBody},
		"other project":      {`{"data":{"gid":"3","workspace":{"gid":"1"}}}`, emptyBody, emptyBody},
		"no workspace":       {`{"data":{"gid":"2","workspace":null}}`, emptyBody, emptyBody},
		"odd workspace ID":   {`{"data":{"gid":"2","workspace":{"gid":"1\nx: 2"}}}`, emptyBody, emptyBody},
		"null section":       {projectBody, `{"data":[null]}`, emptyBody},
		"odd section ID":     {projectBody, `{"data":[{"gid":"3\nx"}]}`, emptyBody},
		"null field":         {projectBody, emptyBody, `{"data":[{"custom_field":null}]}`},
		"option without ID":  {projectBody, emptyBody, `{"data":[{"custom_field":{"gid":"6","enum_options":[{"name":"Open"}]}}]}`},
	} {
		for _, args := range [][]string{{"--project", "2"}, {"--project", "2", "--json"}} {
			t.Run(name+" "+args[len(args)-1], func(t *testing.T) {
				var stdout, stderr bytes.Buffer
				url := serve(t, map[string]string{
					"/projects/2": tc.project, "/projects/2/sections": tc.sections, "/projects/2/custom_field_settings": tc.fields,
				})
				if code := inspect(args, url, "pat", &stdout, &stderr); code != 1 || stdout.Len() > 0 || !strings.Contains(stderr.String(), "unexpected response") {
					t.Errorf("exit = %d, stdout = %q, stderr = %q", code, stdout.String(), stderr.String())
				}
			})
		}
	}
}

// spec: asana-client / Token stays private
func TestInspectHidesEchoedToken(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		io.WriteString(w, `{"errors":[{"message":"bad header `+r.Header.Get("Authorization")+`"}]}`)
	}))
	t.Cleanup(srv.Close)
	var stdout, stderr bytes.Buffer
	code := inspect([]string{"--project", "2"}, srv.URL, "2/123:abc", &stdout, &stderr)
	const want = "asana: GET /projects/2: 401 Unauthorized: bad header Bearer [token]\n"
	if code != 1 || stdout.Len() > 0 || stderr.String() != want {
		t.Errorf("exit = %d, stdout = %q, stderr = %q", code, stdout.String(), stderr.String())
	}
}

// spec: inspect / Inspect failures
func TestInspectReadsTokenFromEnvironment(t *testing.T) {
	t.Setenv("ASANA_PAT", "")
	var stdout, stderr bytes.Buffer
	if code := run([]string{"inspect", "--project", "2"}, &stdout, &stderr); code != 1 || !strings.HasPrefix(stderr.String(), "ASANA_PAT is not set") {
		t.Errorf("exit = %d, stderr = %q", code, stderr.String())
	}
}
