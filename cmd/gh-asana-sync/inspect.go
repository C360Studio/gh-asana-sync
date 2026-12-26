package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"strings"

	"github.com/C360Studio/gh-asana-sync/internal/asana"
)

// inspection is what inspect --json prints.
type inspection struct {
	Workspace    asana.Ref           `json:"workspace"`
	Project      asana.Ref           `json:"project"`
	Sections     []asana.Ref         `json:"sections"`
	CustomFields []asana.CustomField `json:"custom_fields"`
}

func inspect(args []string, baseURL, token string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("inspect", flag.ContinueOnError)
	fs.SetOutput(stderr)
	project := fs.String("project", "", "GID of the Asana project to read (required)")
	asJSON := fs.Bool("json", false, "print the result as JSON")
	if err := fs.Parse(args); errors.Is(err, flag.ErrHelp) {
		return exitOK
	} else if err != nil {
		return exitUsage
	}
	misuse := ""
	if fs.NArg() > 0 {
		misuse = fmt.Sprintf("unexpected argument %q", fs.Arg(0))
	} else if *project == "" {
		misuse = "--project is required"
	} else if strings.Trim(*project, "0123456789") != "" {
		misuse = fmt.Sprintf("--project must contain only digits, got %q", *project)
	}
	if misuse != "" {
		fmt.Fprintln(stderr, misuse)
		fs.Usage()
		return exitUsage
	}
	if strings.TrimSpace(token) == "" {
		fmt.Fprintln(stderr, "ASANA_PAT is not set; it must hold an Asana personal access token")
		return exitInvalid
	}

	in, err := readProject(context.Background(), asana.New(baseURL, token), *project)
	if err != nil {
		fmt.Fprintln(stderr, err)
		return exitInvalid
	}
	// Written in one go, so a failure never leaves part of a config in a file.
	var out bytes.Buffer
	if *asJSON {
		enc := json.NewEncoder(&out)
		enc.SetEscapeHTML(false)
		err = enc.Encode(in)
	} else {
		writeSkeleton(&out, in)
	}
	if err == nil {
		_, err = stdout.Write(out.Bytes())
	}
	if err != nil {
		fmt.Fprintln(stderr, err)
		return exitInvalid
	}
	return exitOK
}

func readProject(ctx context.Context, c *asana.Client, gid string) (inspection, error) {
	p, err := c.Project(ctx, gid)
	if err != nil {
		return inspection{}, err
	}
	in := inspection{Workspace: p.Workspace, Project: p.Ref}
	if in.Sections, err = c.Sections(ctx, gid); err != nil {
		return inspection{}, err
	}
	in.CustomFields, err = c.CustomFields(ctx, gid)
	return in, err
}

// writeSkeleton prints a config that syncs nothing and fails validation until
// its placeholder is replaced. Text from Asana is printed with %q because
// a line break in it would end its comment and become config.
func writeSkeleton(w *bytes.Buffer, in inspection) {
	fmt.Fprintf(w, `# Replace the placeholder, then check the file with: gh-asana-sync validate
version: 1
asana:
  workspace_gid: %q # %q
  project_gid: %q # %q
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
`, in.Workspace.GID, in.Workspace.Name, in.Project.GID, in.Project.Name)
	for _, s := range in.Sections {
		fmt.Fprintf(w, "#   %s %q\n", s.GID, s.Name)
	}
	fmt.Fprint(w, "# Custom fields and their options:\n")
	for _, f := range in.CustomFields {
		fmt.Fprintf(w, "#   %s %q (%q)\n", f.GID, f.Name, f.Type)
		for _, o := range f.EnumOptions {
			disabled := ""
			if !o.Enabled {
				disabled = " (disabled)"
			}
			fmt.Fprintf(w, "#     %s %q%s\n", o.GID, o.Name, disabled)
		}
	}
}
