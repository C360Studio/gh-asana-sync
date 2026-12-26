package main

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/C360Studio/gh-asana-sync/internal/asana"
	"github.com/C360Studio/gh-asana-sync/internal/config"
	"github.com/C360Studio/gh-asana-sync/internal/github"
	"github.com/C360Studio/gh-asana-sync/internal/sync"
)

// report is what event and reconcile print with --json.
type report struct {
	DryRun   bool            `json:"dry_run"`
	Changes  []sync.Mutation `json:"changes"` // made, or planned in a dry run
	Warnings []string        `json:"warnings"`
	Errors   []string        `json:"errors"`
}

// syncProject runs the event or the reconcile command.
func syncProject(command string, args []string, asanaURL string, getenv func(string) string, stdout, stderr io.Writer) int {
	token := strings.TrimSpace(getenv("ASANA_PAT"))
	stdout, stderr = redactor{stdout, token}, redactor{stderr, token}

	fs := flag.NewFlagSet(command, flag.ContinueOnError)
	fs.SetOutput(stderr)
	path := fs.String("config", ".github/asana-sync.yaml", "config file to use")
	dryRun := fs.Bool("dry-run", false, "show what would change and write nothing to Asana")
	asJSON := fs.Bool("json", false, "print the result as JSON")
	var repo string
	if command == "reconcile" {
		fs.StringVar(&repo, "repo", getenv("GITHUB_REPOSITORY"), "repository to sync, as owner/name")
	}
	if err := fs.Parse(args); errors.Is(err, flag.ErrHelp) {
		return exitOK
	} else if err != nil {
		return exitUsage
	}
	eventName, eventPath := getenv("GITHUB_EVENT_NAME"), getenv("GITHUB_EVENT_PATH")
	misuse := ""
	switch {
	case fs.NArg() > 0:
		misuse = fmt.Sprintf("unexpected argument %q", fs.Arg(0))
	case command == "reconcile" && repo == "":
		misuse = "--repo is required when GITHUB_REPOSITORY is not set"
	case command == "event" && (eventName == "" || eventPath == ""):
		misuse = "GITHUB_EVENT_NAME and GITHUB_EVENT_PATH must be set, as they are in GitHub Actions"
	}
	if misuse != "" {
		fmt.Fprintln(stderr, misuse)
		fs.Usage()
		return exitUsage
	}
	fail := func(err error) int {
		fmt.Fprintln(stderr, err)
		return exitInvalid
	}

	cfg, problems := config.Load(*path)
	if len(problems) > 0 {
		return fail(errors.New(strings.Join(problems, "\n")))
	}
	if token == "" {
		return fail(errors.New("ASANA_PAT is not set; it must hold an Asana personal access token"))
	}
	r := report{DryRun: *dryRun, Changes: []sync.Mutation{}, Warnings: []string{}, Errors: []string{}}

	ctx := context.Background()
	gh := &github.Client{BaseURL: cmp.Or(getenv("GITHUB_API_URL"), "https://api.github.com"), Token: getenv("GITHUB_TOKEN")}
	var state *github.RepoState
	complete := true
	var err error
	if command == "event" {
		payload, readErr := os.ReadFile(eventPath)
		if readErr != nil {
			return fail(readErr)
		}
		event, handled, parseErr := github.ParseEvent(eventName, payload)
		if parseErr != nil {
			return fail(parseErr)
		}
		if !handled {
			return r.print(*asJSON, stdout, stderr)
		}
		state, complete, err = eventState(ctx, gh, event)
	} else {
		state, err = gh.State(ctx, repo)
	}
	if err != nil {
		return fail(err)
	}

	client := asana.New(asanaURL, token)
	snap, err := client.Snapshot(ctx, cfg.Asana.ProjectGID)
	if err != nil {
		return fail(err)
	}
	plan, warnings, err := sync.Plan(cfg, state, complete, snap)
	if err != nil {
		return fail(err)
	}
	r.Warnings = append(r.Warnings, warnings...)
	if *dryRun {
		r.Changes = append(r.Changes, plan...)
	} else {
		done, err := sync.Execute(ctx, client, cfg.Asana.ProjectGID, plan)
		r.Changes = append(r.Changes, done...)
		if err != nil {
			r.Errors = strings.Split(err.Error(), "\n") // each error is one line
		}
	}

	if path := getenv("GITHUB_STEP_SUMMARY"); path != "" {
		gates, issues := sync.Count(cfg, state, snap, r.Changes)
		if err := r.appendSummary(path, token, gates, issues); err != nil {
			r.Warnings = append(r.Warnings, fmt.Sprintf("the step summary was not written: %v", err))
		}
	}
	return r.print(*asJSON, stdout, stderr)
}

// eventState returns the state an event is about, and whether that is the whole
// repository. An event can wait while its repository is renamed and another takes
// the name, so nothing is read by name without comparing the ID.
func eventState(ctx context.Context, gh *github.Client, e github.EventEnvelope) (state *github.RepoState, complete bool, err error) {
	state = &github.RepoState{RepoID: e.RepoID, Repo: e.Repo}
	if e.Issue != nil {
		state.Issues = []github.Issue{*e.Issue}
	}
	full := e.Release != nil // its event does not say which milestones there are
	switch {
	case e.Milestone == nil:
	case e.Name == "milestone" && e.Action == "deleted":
		m := *e.Milestone
		m.Closed = true
		state.Milestones = []github.Milestone{m}
	default:
		id, name, err := gh.Repo(ctx, e.Repo)
		if err != nil {
			return nil, false, err
		}
		if id != e.RepoID {
			return nil, false, otherRepo(e, id)
		}
		state.Repo = name
		m, err := gh.Milestone(ctx, name, e.Milestone.Number)
		if errors.Is(err, github.ErrNotFound) {
			// Deleted, or hidden from the token. Reading everything tells which:
			// it fails without access.
			full = true
		} else if err != nil {
			return nil, false, err
		} else {
			state.Milestones = []github.Milestone{*m}
		}
	}
	if full {
		if state, err = gh.State(ctx, e.Repo); err != nil {
			return nil, false, err
		}
		if state.RepoID != e.RepoID {
			return nil, false, otherRepo(e, state.RepoID)
		}
	}
	return state, full, nil
}

func otherRepo(e github.EventEnvelope, id int64) error {
	return fmt.Errorf("the event is about repository %d, but %s is now repository %d; nothing was synced", e.RepoID, e.Repo, id)
}

// print writes the report and returns the exit code.
func (r report) print(asJSON bool, stdout, stderr io.Writer) int {
	var out bytes.Buffer
	var err error
	if asJSON {
		enc := json.NewEncoder(&out)
		enc.SetEscapeHTML(false)
		err = enc.Encode(r)
	} else {
		for _, m := range r.Changes {
			fmt.Fprintf(&out, "%s %q\n", m.Op, m.Name)
		}
		if r.DryRun {
			fmt.Fprintf(&out, "Dry run: %d changes planned, nothing written.\n", len(r.Changes))
		} else {
			fmt.Fprintf(&out, "%d changes made.\n", len(r.Changes))
		}
	}
	if err == nil {
		_, err = stdout.Write(out.Bytes())
	}
	io.WriteString(stderr, r.notes())
	if err != nil {
		fmt.Fprintln(stderr, err)
	}
	if err != nil || len(r.Errors) > 0 {
		return exitInvalid
	}
	return exitOK
}

// notes lists the warnings and errors, one on each line.
func (r report) notes() string {
	var b strings.Builder
	for _, w := range r.Warnings {
		fmt.Fprintf(&b, "warning: %s\n", w)
	}
	for _, e := range r.Errors {
		fmt.Fprintf(&b, "error: %s\n", e)
	}
	return b.String()
}

// appendSummary adds a table to the run page on GitHub.
func (r report) appendSummary(path, token string, gates, issues sync.Counts) (err error) {
	var b bytes.Buffer
	b.WriteString("### Asana sync\n\n")
	if r.DryRun {
		b.WriteString("**Dry run:** these changes are planned, and nothing was written.\n\n")
	}
	b.WriteString("| | Created | Updated | Unchanged |\n| --- | ---: | ---: | ---: |\n")
	fmt.Fprintf(&b, "| Milestones | %d | %d | %d |\n", gates.Created, gates.Updated, gates.Unchanged)
	fmt.Fprintf(&b, "| Issue tasks | %d | %d | %d |\n\n", issues.Created, issues.Updated, issues.Unchanged)
	if notes := r.notes(); notes != "" {
		// Every line starts with a word of ours, so none can end the block.
		fmt.Fprintf(&b, "```text\n%s```\n\n", notes)
	}
	f, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, f.Close()) }()
	_, err = redactor{f, token}.Write(b.Bytes())
	return err
}

// redactor removes the Asana token from what is written through it. The token
// must not be split between writes.
type redactor struct {
	w     io.Writer
	token string
}

func (r redactor) Write(p []byte) (int, error) {
	out := p
	if r.token != "" {
		out = bytes.ReplaceAll(p, []byte(r.token), []byte("[token]"))
	}
	if _, err := r.w.Write(out); err != nil {
		return 0, err
	}
	return len(p), nil
}
