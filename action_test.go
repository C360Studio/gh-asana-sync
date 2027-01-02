// Package action tests action.yml and the workflow in the setup guide.
package action

import (
	"crypto/sha256"
	"fmt"
	"maps"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"testing"

	"go.yaml.in/yaml/v3"
)

// program stands in for gh-asana-sync: it records how it was called.
const program = `#!/bin/sh
{ printf '[%s]' "$@"; echo; echo "$GITHUB_TOKEN $ASANA_PAT"; } > "$RECORD"
exit "${PROGRAM_EXIT:-0}"
`

// goTool stands in for go: it writes the program where -o says.
const goTool = `#!/bin/sh
pwd -P > "$BUILT"
while [ "$1" != -o ]; do shift; done
cp "$PROGRAM" "$2" && chmod +x "$2"
`

const defaultConfig = ".github/asana-sync.yaml"

// run is one use of the action.
type run struct {
	inputs     map[string]string // the others keep their defaults
	event      string            // schedule if empty
	ref        string            // that the action is used at
	local      bool              // uses: ./
	system     string            // Linux/X64 if empty
	badSum     bool
	noSum      bool
	programErr bool
}

// result is what a run did.
type result struct {
	ok     bool
	called string   // the program's arguments, each in brackets; empty if it did not run
	tokens string   // GITHUB_TOKEN and ASANA_PAT as the program got them
	built  bool     // from source
	paths  []string // requested from GitHub
	output string
}

// use runs the scripts of action.yml as GitHub would.
func use(t *testing.T, r run) result {
	t.Helper()
	data, err := os.ReadFile("action.yml")
	if err != nil {
		t.Fatal(err)
	}
	var action struct {
		Inputs map[string]struct{ Default string }
		Runs   struct {
			Steps []struct {
				ID, If, Run, Uses string
				Env               map[string]string
			}
		}
	}
	if err := yaml.Unmarshal(data, &action); err != nil {
		t.Fatal(err)
	}

	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	path := func(name string) string { return filepath.Join(dir, name) }
	for name, src := range map[string]string{"program": program, "go": goTool} {
		if err := os.WriteFile(path(name), []byte(src), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	for _, name := range []string{"temp", "source", "workspace"} {
		if err := os.Mkdir(path(name), 0o700); err != nil {
			t.Fatal(err)
		}
	}

	var res result
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		res.paths = append(res.paths, req.URL.Path)
		release, file := filepath.Split(req.URL.Path)
		if !slices.Contains([]string{
			"/octo/fork/releases/download/v0.1.0/",
			"/octo/fork/releases/latest/download/",
			"/C360Studio/gh-asana-sync/releases/download/v0.1.0/",
		}, release) {
			http.NotFound(w, req)
			return
		}
		sum := sha256.Sum256([]byte(program))
		if r.badSum {
			sum[0]++
		}
		switch {
		case file != "checksums.txt":
			w.Write([]byte(program))
		case r.noSum:
			fmt.Fprintf(w, "%x  gh-asana-sync_other\n", sum)
		default:
			for _, system := range []string{"linux_amd64", "linux_arm64", "darwin_amd64", "darwin_arm64"} {
				fmt.Fprintf(w, "%x  gh-asana-sync_%s\n", sum, system)
			}
		}
	}))
	defer srv.Close()

	event, system := r.event, r.system
	if event == "" {
		event = "schedule"
	}
	if system == "" {
		system = "Linux/X64"
	}
	runnerOS, arch, _ := strings.Cut(system, "/")
	programExit := "0"
	if r.programErr {
		programExit = "1"
	}
	values := map[string]string{
		"github.action_ref":        r.ref,
		"github.action_repository": "octo/fork",
		"github.token":             "job-token",
	}
	if r.local {
		values["github.action_repository"] = ""
	}
	for name, in := range action.Inputs {
		values["inputs."+name] = in.Default
	}
	for name, v := range r.inputs {
		if _, ok := action.Inputs[name]; !ok {
			t.Fatalf("no input %q", name)
		}
		values["inputs."+name] = v
	}

	for _, step := range action.Runs.Steps {
		if step.Run == "" {
			if step.If != "steps.resolve.outputs.release == ''" {
				t.Fatalf("step %s runs if %q", step.Uses, step.If)
			}
			continue
		}
		if strings.Contains(step.Run, "${{") {
			t.Fatalf("step %s puts an expression into its script", step.ID)
		}
		output := path("output-" + step.ID)
		cmd := exec.Command("bash", "--noprofile", "--norc", "-eo", "pipefail", "-c", step.Run)
		cmd.Dir = path("workspace")
		cmd.Env = []string{
			"PATH=" + dir + ":" + os.Getenv("PATH"),
			"ASANA_PAT=asana-token", "GITHUB_EVENT_NAME=" + event, "GITHUB_OUTPUT=" + output,
			"GITHUB_SERVER_URL=" + srv.URL, "GITHUB_ACTION_PATH=" + path("source"), "RUNNER_TEMP=" + path("temp"),
			"RUNNER_OS=" + runnerOS, "RUNNER_ARCH=" + arch,
			"RECORD=" + path("record"), "BUILT=" + path("built"), "PROGRAM=" + path("program"), "PROGRAM_EXIT=" + programExit,
		}
		for name, expr := range step.Env {
			key := strings.TrimSuffix(strings.TrimPrefix(expr, "${{ "), " }}")
			v, ok := values[key]
			if !ok {
				t.Fatalf("step %s: no value for %s", step.ID, expr)
			}
			cmd.Env = append(cmd.Env, name+"="+v)
		}
		out, err := cmd.CombinedOutput()
		res.output += string(out)
		if res.ok = err == nil; !res.ok {
			break
		}
		written, _ := os.ReadFile(output) // only some steps write one
		for line := range strings.Lines(string(written)) {
			name, v, _ := strings.Cut(strings.TrimSuffix(line, "\n"), "=")
			values["steps."+step.ID+".outputs."+name] = v
		}
	}

	if record, err := os.ReadFile(path("record")); err == nil {
		res.called, res.tokens, _ = strings.Cut(strings.TrimSuffix(string(record), "\n"), "\n")
	}
	if built, err := os.ReadFile(path("built")); err == nil {
		res.built = true
		if got := strings.TrimSpace(string(built)); got != path("source") {
			t.Errorf("built in %s, want the action's own source", got)
		}
	}
	if left, _ := os.ReadDir(path("workspace")); len(left) > 0 {
		t.Errorf("the workspace now holds %v", left)
	}
	return res
}

// spec: action / Sync mode
func TestMode(t *testing.T) {
	t.Parallel()
	for _, tt := range []struct{ mode, event, want string }{
		{"auto", "issues", "event"},
		{"auto", "milestone", "event"},
		{"auto", "release", "event"},
		{"auto", "schedule", "reconcile"},
		{"auto", "workflow_dispatch", "reconcile"},
		{"auto", "push", "reconcile"},
		{"event", "schedule", "event"},
		{"reconcile", "issues", "reconcile"},
	} {
		t.Run(tt.mode+" "+tt.event, func(t *testing.T) {
			t.Parallel()
			got := use(t, run{event: tt.event, inputs: map[string]string{"mode": tt.mode}})
			if want := "[" + tt.want + "][--config][" + defaultConfig + "]"; !got.ok || got.called != want {
				t.Errorf("called %q, want %q\n%s", got.called, want, got.output)
			}
		})
	}
	t.Run("defaults", func(t *testing.T) {
		t.Parallel()
		if got := use(t, run{event: "issues"}); got.called != "[event][--config]["+defaultConfig+"]" {
			t.Errorf("called %q\n%s", got.called, got.output)
		}
	})
	t.Run("failed sync", func(t *testing.T) {
		t.Parallel()
		if got := use(t, run{programErr: true}); got.ok || got.called == "" {
			t.Errorf("ok %v, called %q; want a failure of the program", got.ok, got.called)
		}
	})
}

// spec: action / Input checks
func TestInputs(t *testing.T) {
	t.Parallel()
	for _, tt := range []struct{ name, value string }{
		{"mode", ""}, {"mode", "Event"}, {"mode", "validate"}, {"mode", "$(touch x)"},
		{"dry_run", ""}, {"dry_run", "yes"}, {"dry_run", "True"}, {"dry_run", "true "},
		{"version", "0.1.0"}, {"version", "xv0.1.0"}, {"version", "v0.1"}, {"version", "main"}, {"version", "v0.1.0/../../x"}, {"version", "v0.1.0\nrelease="},
	} {
		t.Run(fmt.Sprintf("%s %q", tt.name, tt.value), func(t *testing.T) {
			t.Parallel()
			got := use(t, run{inputs: map[string]string{tt.name: tt.value}})
			if got.ok || got.called != "" || got.built || len(got.paths) > 0 {
				t.Errorf("got %+v, want a failure before anything is fetched or run", got)
			}
			if want := "::error::gh-asana-sync: " + tt.name + " must be "; !strings.HasPrefix(got.output, want) {
				t.Errorf("output %q, want it to start with %q", got.output, want)
			}
		})
	}
	// The workspace check in use sees it when one of these runs touch.
	for _, config := range []string{"my config.yaml", `"; touch x; "`, "$(touch x)", "`touch x`", "--json"} {
		t.Run("config "+config, func(t *testing.T) {
			t.Parallel()
			got := use(t, run{inputs: map[string]string{"config": config, "dry_run": "true"}})
			if want := "[reconcile][--config][" + config + "][--dry-run]"; !got.ok || got.called != want {
				t.Errorf("called %q, want %q\n%s", got.called, want, got.output)
			}
		})
	}
}

// spec: action / Program version
// spec: action / Checked download
// spec: release / Release build
func TestVersion(t *testing.T) {
	t.Parallel()
	const fork = "/octo/fork/releases/"
	for name, tt := range map[string]struct {
		run
		from string // where the program was downloaded; empty if it was built
	}{
		"used at a tag":        {run{ref: "v0.1.0"}, fork + "download/v0.1.0/gh-asana-sync_linux_amd64"},
		"used at a branch":     {run{ref: "main"}, ""},
		"used at a commit":     {run{ref: "ef8c1130315e8110d2074a806105843a0d381adc"}, ""},
		"used at a major tag":  {run{ref: "v0"}, ""},
		"local":                {run{local: true}, ""},
		"tag over commit":      {run{ref: "ef8c113", inputs: map[string]string{"version": "v0.1.0"}}, fork + "download/v0.1.0/gh-asana-sync_linux_amd64"},
		"latest over tag":      {run{ref: "v9.9.9", inputs: map[string]string{"version": "latest"}}, fork + "latest/download/gh-asana-sync_linux_amd64"},
		"local with a version": {run{local: true, inputs: map[string]string{"version": "v0.1.0"}}, "/C360Studio/gh-asana-sync/releases/download/v0.1.0/gh-asana-sync_linux_amd64"},
		"Linux on ARM":         {run{ref: "v0.1.0", system: "Linux/ARM64"}, fork + "download/v0.1.0/gh-asana-sync_linux_arm64"},
		"macOS on Intel":       {run{ref: "v0.1.0", system: "macOS/X64"}, fork + "download/v0.1.0/gh-asana-sync_darwin_amd64"},
		"macOS on ARM":         {run{ref: "v0.1.0", system: "macOS/ARM64"}, fork + "download/v0.1.0/gh-asana-sync_darwin_arm64"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			got := use(t, tt.run)
			if !got.ok || got.called == "" || got.built != (tt.from == "") {
				t.Errorf("got %+v", got)
			}
			var want []string
			if tt.from != "" {
				want = []string{tt.from, tt.from[:strings.LastIndex(tt.from, "/")] + "/checksums.txt"}
			}
			if !slices.Equal(got.paths, want) {
				t.Errorf("requested %q, want %q", got.paths, want)
			}
		})
	}
	for name, tt := range map[string]struct {
		run
		want string
	}{
		"damaged":            {run{ref: "v0.1.0", badSum: true}, "the checksum of"},
		"no checksum":        {run{ref: "v0.1.0", noSum: true}, "the checksum of"},
		"missing release":    {run{ref: "v0.2.0"}, "could not download"},
		"missing prerelease": {run{inputs: map[string]string{"version": "v0.1.0-rc1"}}, "could not download"},
		"unknown system":     {run{ref: "v0.1.0", system: "Windows/X64"}, "releases have no program for"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			got := use(t, tt.run)
			if got.ok || got.called != "" || got.built || !strings.Contains(got.output, "::error::gh-asana-sync: "+tt.want) {
				t.Errorf("got %+v, want the error %q and nothing run or built", got, tt.want)
			}
		})
	}
}

// spec: action / Tokens of the action
func TestTokens(t *testing.T) {
	t.Parallel()
	if got := use(t, run{}); got.tokens != "job-token asana-token" {
		t.Errorf("the program got %q\n%s", got.tokens, got.output)
	}
}

// spec: action / Example workflow
func TestGuideWorkflow(t *testing.T) {
	t.Parallel()
	guide, err := os.ReadFile("README.md")
	if err != nil {
		t.Fatal(err)
	}
	blocks := regexp.MustCompile("(?s)```yaml\n(.*?)```").FindAllSubmatch(guide, -1)
	if len(blocks) != 1 {
		t.Fatalf("the guide has %d YAML blocks, want only the workflow", len(blocks))
	}
	var w struct {
		On struct {
			Issues, Milestone, Release struct{ Types []string }
			Schedule                   []struct{ Cron string }
			Dispatch                   struct {
				Inputs map[string]struct {
					Type    string
					Default any
				}
			} `yaml:"workflow_dispatch"`
		}
		Concurrency map[string]any
		Permissions map[string]string
		Jobs        map[string]struct {
			Steps []struct {
				Uses      string
				With, Env map[string]string
			}
		}
	}
	if err := yaml.Unmarshal(blocks[0][1], &w); err != nil {
		t.Fatal(err)
	}
	equal := func(name string, got, want any) {
		t.Helper()
		if !reflect.DeepEqual(got, want) {
			t.Errorf("%s: got %v, want %v", name, got, want)
		}
	}
	equal("issues", w.On.Issues.Types, []string{"opened", "edited", "closed", "reopened", "labeled", "unlabeled", "milestoned", "demilestoned"})
	equal("milestone", w.On.Milestone.Types, []string{"created", "edited", "closed", "opened", "deleted"})
	equal("release", w.On.Release.Types, []string{"published"})
	if len(w.On.Schedule) != 1 || !regexp.MustCompile(`^[1-9]\d* \d+ \* \* \*$`).MatchString(w.On.Schedule[0].Cron) {
		t.Errorf("schedule %v, want one a day and not on the hour", w.On.Schedule)
	}
	equal("dry_run by hand", w.On.Dispatch.Inputs["dry_run"].Default, true)
	// No cancel-in-progress: GitHub refuses it beside queue: max.
	equal("concurrency", w.Concurrency, map[string]any{"group": "asana-sync-1200000000000002", "queue": "max"})
	equal("permissions", w.Permissions, map[string]string{"contents": "read", "issues": "read"})
	equal("jobs", slices.Collect(maps.Keys(w.Jobs)), []string{"sync"})
	steps := w.Jobs["sync"].Steps
	if len(steps) != 2 {
		t.Fatalf("%d steps, want 2", len(steps))
	}
	equal("checkout", steps[0].With["ref"], "${{ github.event.repository.default_branch }}")
	equal("dry_run", steps[1].With, map[string]string{"dry_run": "${{ inputs.dry_run || false }}"})
	equal("env", steps[1].Env, map[string]string{"ASANA_PAT": "${{ secrets.ASANA_PAT }}"})
}
