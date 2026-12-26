package main

import (
	"bytes"
	"os"
	"strings"
	"testing"
)

// spec: config / Validate command
func TestRun(t *testing.T) {
	t.Chdir(t.TempDir())
	if err := os.Mkdir(".github", 0o700); err != nil {
		t.Fatal(err)
	}
	for name, src := range map[string]string{
		".github/asana-sync.yaml": "version: 1\nasana: {workspace_gid: 1, project_gid: 2}\nmappings: {correlation_field_gid: 3}\n",
		"bad.yaml":                "version: 1\nasana: {project_gid: <p>}\nmappings: {correlation_field_gid: 3}\n",
	} {
		if err := os.WriteFile(name, []byte(src), 0o600); err != nil {
			t.Fatal(err)
		}
	}

	const (
		missing = "asana.workspace_gid: is required"
		digits  = "asana.project_gid: must contain only digits, got "
	)
	for _, tc := range []struct {
		args           string
		code           int
		stdout, stderr string // exact, unless stderr ends in "..." (prefix)
	}{
		{"validate", 0, ".github/asana-sync.yaml: valid\n", ""},
		{"validate --json", 0, `{"valid":true,"errors":[]}` + "\n", ""},
		{"validate --config bad.yaml", 1, "", missing + "\n" + digits + `"<p>"` + "\n"},
		{"validate --config bad.yaml --json", 1, `{"valid":false,"errors":["` + missing + `","` + digits + `\"<p>\""]}` + "\n", ""},
		{"validate --config none.yaml", 1, "", "open none.yaml: no such file or directory\n"},
		{"validate --config none.yaml --json", 1, `{"valid":false,"errors":["open none.yaml: no such file or directory"]}` + "\n", ""},
		{"validate --nope", 2, "", "flag provided but not defined: -nope\nUsage of validate:..."},
		{"validate extra", 2, "", "unexpected argument \"extra\"\nUsage of validate:..."},
		{"validate -h", 0, "", "Usage of validate:..."},
		{"nope", 2, "", "unknown command \"nope\"\nusage: gh-asana-sync..."},
		{"", 2, "", "usage: gh-asana-sync..."},
	} {
		t.Run(tc.args, func(t *testing.T) {
			var stdout, stderr bytes.Buffer
			if code := run(strings.Fields(tc.args), &stdout, &stderr); code != tc.code {
				t.Errorf("exit = %d, want %d", code, tc.code)
			}
			if stdout.String() != tc.stdout {
				t.Errorf("stdout = %q, want %q", stdout.String(), tc.stdout)
			}
			prefix, isPrefix := strings.CutSuffix(tc.stderr, "...")
			if got := stderr.String(); got != tc.stderr && !(isPrefix && strings.HasPrefix(got, prefix)) {
				t.Errorf("stderr = %q, want %q", got, tc.stderr)
			}
		})
	}
}
