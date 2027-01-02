// Package action tests action.yml and the setup guide.
package action

import (
	"crypto/sha256"
	"debug/elf"
	"debug/macho"
	"encoding/json"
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
			"/octo/fork/releases/download/v1.2.3+build.1/",
			"/octo/fork/releases/download/v1.2.3-rc.1+build.1/",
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
		"used at a build":      {run{ref: "v1.2.3+build.1"}, fork + "download/v1.2.3+build.1/gh-asana-sync_linux_amd64"},
		"used at an rc build":  {run{ref: "v1.2.3-rc.1+build.1"}, fork + "download/v1.2.3-rc.1+build.1/gh-asana-sync_linux_amd64"},
		"build over commit":    {run{ref: "ef8c113", inputs: map[string]string{"version": "v1.2.3+build.1"}}, fork + "download/v1.2.3+build.1/gh-asana-sync_linux_amd64"},
		"rc build over commit": {run{ref: "ef8c113", inputs: map[string]string{"version": "v1.2.3-rc.1+build.1"}}, fork + "download/v1.2.3-rc.1+build.1/gh-asana-sync_linux_amd64"},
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
		"missing build":      {run{ref: "v0.1.0+build.2"}, "could not download"},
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

// versionTags are examples from semver.org and near misses.
var versionTags = map[string]bool{
	"v0.1.0": true, "v1.2.3": true, "v10.20.30": true, "v1.2.3-rc1": true, "v1.2.3-rc.1": true, "v1.0.0-0.3.7": true,
	"v1.0.0-alpha-a.b-c": true, "v1.0.0-0A.is.legal": true, "v1.2.3+build.1": true, "v1.2.3-rc.1+build.1": true,
	"v1.1.2+meta-valid": true, "v1.0.0+0.build.1-rc.10000": true,
	"vnext": false, "v1": false, "v1.2": false, "1.2.3": false, "xv1.2.3": false, "v1.2.3.4": false, "v1.2.3x": false,
	"v01.2.3": false, "v1.02.3": false, "v1.2.03": false, "v1.2.3-": false, "v1.2.3-01": false, "v1.2.3-a..b": false,
	"v1.2.3+": false, "v1.2.3+a+b": false, "v1.2.3+a..b": false, "v1.2.3-rc_1": false, "v1.2.3+b_1": false,
}

// The action and the release workflow must agree on what a version tag is.
// spec: action / Program version
// spec: action / Input checks
// spec: release / Release on a version tag
func TestVersionTags(t *testing.T) {
	t.Parallel()
	for tag, valid := range versionTags {
		t.Run(tag, func(t *testing.T) {
			t.Parallel()
			if got := use(t, run{ref: tag}); got.built == valid {
				t.Errorf("used at the tag: built from source is %v", got.built)
			}
			got := use(t, run{inputs: map[string]string{"version": tag}})
			if refused := strings.Contains(got.output, "version must be"); got.built || refused == valid {
				t.Errorf("as version: built is %v, refused is %v", got.built, refused)
			}
			if out, ok := checkTag(t, tag, true); ok != valid {
				t.Errorf("release workflow: accepted is %v\n%s", ok, out)
			}
		})
	}
	t.Run("not on main", func(t *testing.T) {
		t.Parallel()
		if out, ok := checkTag(t, "v1.2.3", false); ok || !strings.Contains(out, "is not on main") {
			t.Errorf("accepted is %v\n%s", ok, out)
		}
	})
}

// checkTag runs the tag check of the release workflow in a new repository.
func checkTag(t *testing.T, tag string, onMain bool) (output string, ok bool) {
	t.Helper()
	data, err := os.ReadFile(".github/workflows/release.yml")
	if err != nil {
		t.Fatal(err)
	}
	var w struct {
		Jobs map[string]struct {
			Steps []struct{ Name, Run, Uses string }
		}
	}
	if err := yaml.Unmarshal(data, &w); err != nil {
		t.Fatal(err)
	}
	steps := w.Jobs["release"].Steps
	if len(steps) != 4 || steps[1].Name != "Check the tag" || !strings.HasPrefix(steps[3].Uses, "goreleaser/") {
		t.Fatalf("steps %+v, want the tag checked before the release", steps)
	}
	dir := t.TempDir()
	setup := "git init -q . && git commit -q --allow-empty -m one && git update-ref refs/remotes/origin/main HEAD"
	if !onMain {
		setup += " && git commit -q --allow-empty -m two"
	}
	for _, script := range []string{setup, steps[1].Run} {
		cmd := exec.Command("bash", "--noprofile", "--norc", "-e", "-c", script)
		cmd.Dir = dir
		cmd.Env = append(os.Environ(), "GITHUB_REF_NAME="+tag, "GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_SYSTEM=/dev/null",
			"GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@example.com", "GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@example.com")
		out, err := cmd.CombinedOutput()
		if output, ok = string(out), err == nil; !ok && script == setup {
			t.Fatalf("setup: %s", out)
		}
	}
	return output, ok
}

// CI runs this on what GoReleaser built.
// spec: release / Release build
func TestReleaseFiles(t *testing.T) {
	t.Parallel()
	dist := os.Getenv("RELEASE_FILES")
	if dist == "" {
		t.Skip("RELEASE_FILES does not name a GoReleaser dist directory")
	}
	sums, err := os.ReadFile(filepath.Join(dist, "checksums.txt"))
	if err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(filepath.Join(dist, "artifacts.json"))
	if err != nil {
		t.Fatal(err)
	}
	var artifacts []struct{ Name, Path string }
	if err := json.Unmarshal(data, &artifacts); err != nil {
		t.Fatal(err)
	}
	paths := map[string]string{}
	for _, a := range artifacts {
		paths[a.Name] = filepath.Join(dist, strings.TrimPrefix(a.Path, "dist/"))
	}

	var names []string
	for line := range strings.Lines(string(sums)) {
		sum, name, _ := strings.Cut(strings.TrimSpace(line), "  ")
		names = append(names, name)
		program, err := os.ReadFile(paths[name])
		if err != nil {
			t.Fatal(err)
		}
		if got := fmt.Sprintf("%x", sha256.Sum256(program)); got != sum {
			t.Errorf("%s: checksum %s, want %s", name, got, sum)
		}
	}
	slices.Sort(names)
	if want := []string{"gh-asana-sync_darwin_amd64", "gh-asana-sync_darwin_arm64", "gh-asana-sync_linux_amd64", "gh-asana-sync_linux_arm64"}; !slices.Equal(names, want) {
		t.Fatalf("the release holds %q, want %q", names, want)
	}

	for name, machine := range map[string]elf.Machine{
		"gh-asana-sync_linux_amd64": elf.EM_X86_64, "gh-asana-sync_linux_arm64": elf.EM_AARCH64,
	} {
		f, err := elf.Open(paths[name])
		if err != nil {
			t.Fatal(err)
		}
		defer f.Close()
		if f.Machine != machine {
			t.Errorf("%s is for %v", name, f.Machine)
		}
		for _, p := range f.Progs {
			if p.Type == elf.PT_INTERP || p.Type == elf.PT_DYNAMIC {
				t.Errorf("%s is not static: it has a %v segment", name, p.Type)
			}
		}
	}
	for name, cpu := range map[string]macho.Cpu{
		"gh-asana-sync_darwin_amd64": macho.CpuAmd64, "gh-asana-sync_darwin_arm64": macho.CpuArm64,
	} {
		f, err := macho.Open(paths[name])
		if err != nil {
			t.Fatal(err)
		}
		defer f.Close()
		if f.Cpu != cpu {
			t.Errorf("%s is for %v", name, f.Cpu)
		}
		libs, err := f.ImportedLibraries()
		if err != nil || len(libs) == 0 {
			t.Fatalf("%s: libraries %q, %v", name, libs, err)
		}
		for _, lib := range libs {
			// Both folders are part of macOS.
			if !strings.HasPrefix(lib, "/usr/lib/") && !strings.HasPrefix(lib, "/System/Library/") {
				t.Errorf("%s needs %s, which is not part of macOS", name, lib)
			}
		}
	}
}

// spec: action / Tokens of the action
func TestTokens(t *testing.T) {
	t.Parallel()
	if got := use(t, run{}); got.tokens != "job-token asana-token" {
		t.Errorf("the program got %q\n%s", got.tokens, got.output)
	}
}

// spec: action / Setup guide says what is overwritten
func TestGuideWarnsFirst(t *testing.T) {
	t.Parallel()
	guide, err := os.ReadFile("README.md")
	if err != nil {
		t.Fatal(err)
	}
	before, _, found := strings.Cut(string(guide), "\n### 1. ")
	_, warning, warned := strings.Cut(before, "\n## What the sync overwrites\n")
	if !found || !warned || !strings.Contains(warning, "Links between synced issues and milestones") || !strings.Contains(warning, "single-select label field") {
		t.Error("the guide does not say what the sync overwrites before its first step")
	}
}

// The guide's commands run in an empty folder, with stand-ins for what they
// download and for gh-asana-sync itself.
//
// spec: action / Setup guide steps
func TestGuideCommands(t *testing.T) {
	t.Parallel()
	guide, err := os.ReadFile("README.md")
	if err != nil {
		t.Fatal(err)
	}
	var scripts []string
	for _, m := range regexp.MustCompile("(?s)```sh\n(.*?)```").FindAllSubmatch(guide, -1) {
		scripts = append(scripts, strings.NewReplacer("<project GID>", "12", "<system>", "linux", "<processor>", "arm64").Replace(string(m[1])))
	}
	if len(scripts) != 4 {
		t.Fatalf("the guide has %d command blocks, want 4: two ways to install, inspect, validate", len(scripts))
	}
	const tool = `#!/bin/sh
case "$*" in
"inspect --project 12") echo "a config" ;;
validate) grep -qx "a config" .github/asana-sync.yaml && echo valid ;;
*) exit 2 ;;
esac
`
	const url = "https://github.com/C360Studio/gh-asana-sync/releases/download/v0.1.0/gh-asana-sync_linux_arm64"
	for name, tt := range map[string]struct{ install, installer, source string }{
		// go install puts a program that can run on the PATH; curl writes a plain file.
		"with Go":    {scripts[0], "go", `[ "$*" = "install github.com/C360Studio/gh-asana-sync/cmd/gh-asana-sync@v0.1.0" ] && cp "$TOOL" "$BIN/gh-asana-sync" && chmod +x "$BIN/gh-asana-sync"`},
		"without Go": {scripts[1], "curl", `[ "$1 $3" = "-fLo ` + url + `" ] && cat "$TOOL" > "$2"`},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			dir := t.TempDir()
			path := func(name string) string { return filepath.Join(dir, name) }
			for _, name := range []string{"bin", "downloads", "repository"} {
				if err := os.Mkdir(path(name), 0o700); err != nil {
					t.Fatal(err)
				}
			}
			if err := os.WriteFile(path("tool"), []byte(tool), 0o600); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(path("bin/"+tt.installer), []byte("#!/bin/sh\n"+tt.source+"\n"), 0o700); err != nil {
				t.Fatal(err)
			}
			cmd := exec.Command("bash", "--noprofile", "--norc", "-euc", tt.install+"cd ../repository\n"+scripts[2]+scripts[3])
			cmd.Dir = path("downloads")
			cmd.Env = []string{"PATH=" + path("bin") + ":/usr/bin:/bin", "TOOL=" + path("tool"), "BIN=" + path("bin")}
			if out, err := cmd.CombinedOutput(); err != nil || string(out) != "valid\n" {
				t.Errorf("%v\n%s", err, out)
			}
			if _, err := os.Stat(path("repository/.github/workflows")); err != nil {
				t.Errorf("no folder for the workflow: %v", err)
			}
		})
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
