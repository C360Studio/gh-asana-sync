// Command gh-asana-sync syncs GitHub milestones, releases and issues to Asana.
package main

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"

	"github.com/C360Studio/gh-asana-sync/internal/asana"
	"github.com/C360Studio/gh-asana-sync/internal/config"
)

const usage = `usage: gh-asana-sync <command> [flags]

commands:
  event       sync what a GitHub Actions event is about
  inspect     print a config for an Asana project, with the IDs to fill in
  reconcile   sync a whole repository
  validate    check a config file
`

// Exit codes: a script can tell a bad config from a mistyped command.
const (
	exitOK      = 0
	exitInvalid = 1
	exitUsage   = 2
)

func main() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr))
}

func run(args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		fmt.Fprint(stderr, usage)
		return exitUsage
	}
	switch args[0] {
	case "event", "reconcile":
		return syncProject(args[0], args[1:], asana.DefaultBaseURL, os.Getenv, stdout, stderr)
	case "inspect":
		return inspect(args[1:], asana.DefaultBaseURL, os.Getenv("ASANA_PAT"), stdout, stderr)
	case "validate":
		return validate(args[1:], stdout, stderr)
	default:
		fmt.Fprintf(stderr, "unknown command %q\n%s", args[0], usage)
		return exitUsage
	}
}

func validate(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("validate", flag.ContinueOnError)
	fs.SetOutput(stderr)
	path := fs.String("config", ".github/asana-sync.yaml", "config file to check")
	asJSON := fs.Bool("json", false, "print the result as JSON")
	if err := fs.Parse(args); errors.Is(err, flag.ErrHelp) {
		return exitOK
	} else if err != nil {
		return exitUsage
	}
	if fs.NArg() > 0 {
		fmt.Fprintf(stderr, "unexpected argument %q\n", fs.Arg(0))
		fs.Usage()
		return exitUsage
	}

	_, problems := config.Load(*path)
	if *asJSON {
		enc := json.NewEncoder(stdout)
		enc.SetEscapeHTML(false)
		if err := enc.Encode(struct {
			Valid  bool     `json:"valid"`
			Errors []string `json:"errors"`
		}{len(problems) == 0, append([]string{}, problems...)}); err != nil {
			fmt.Fprintln(stderr, err)
			return exitInvalid
		}
	} else if len(problems) == 0 {
		fmt.Fprintf(stdout, "%s: valid\n", *path)
	} else {
		for _, p := range problems {
			fmt.Fprintln(stderr, p)
		}
	}
	if len(problems) > 0 {
		return exitInvalid
	}
	return exitOK
}
