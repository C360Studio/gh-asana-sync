package config

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

const minimal = `version: 1
asana: {workspace_gid: 11, project_gid: 1200000000000001}
mappings: {correlation_field_gid: 33}
`

const full = `version: 1
asana:
  workspace_gid: "11"
  project_gid: 1200000000000001
filters:
  sync_milestones: true
  sync_releases: true
  issues:
    require_milestone: true
    include_labels: [bug, feature]
    exclude_labels: [wontfix]
mappings:
  repo_field: {custom_field_gid: 21, option_gid: 22}
  correlation_field_gid: 33
  milestone_progress_field_gid: 34
  gh_url_field_gid: 35
  status_field:
    custom_field_gid: 41
    open_option_gid: 42
    in_progress_label: doing
    in_progress_option_gid: 43
    closed_option_gid: 44
  label_fields:
    - custom_field_gid: 51
      labels: {P1: 52, P2: 53}
`

// check parses src and compares every reported problem with want, in order.
func check(t *testing.T, src string, want ...string) {
	t.Helper()
	c, got := parse([]byte(src))
	if len(got) != len(want) || (len(want) > 0 && !reflect.DeepEqual(got, want)) {
		t.Errorf("problems:\n got %q\nwant %q", got, want)
	}
	if (c == nil) != (len(want) > 0) {
		t.Errorf("config returned = %v with %d problems expected", c != nil, len(want))
	}
}

// spec: config / Strict version 1 config loading
// spec: config / Required and complete GIDs
// spec: config / Filters are opt-in
func TestLoadFull(t *testing.T) {
	path := filepath.Join(t.TempDir(), "c.yaml")
	if err := os.WriteFile(path, []byte(full), 0o600); err != nil {
		t.Fatal(err)
	}
	got, problems := Load(path)
	if len(problems) > 0 {
		t.Fatalf("problems: %q", problems)
	}
	want := &Config{
		Version: 1,
		Asana:   Asana{WorkspaceGID: "11", ProjectGID: "1200000000000001"},
		Filters: Filters{SyncMilestones: true, SyncReleases: true, Issues: &IssueFilter{
			RequireMilestone: true, IncludeLabels: []string{"bug", "feature"}, ExcludeLabels: []string{"wontfix"},
		}},
		Mappings: Mappings{
			RepoField:                 &RepoField{CustomFieldGID: "21", OptionGID: "22"},
			CorrelationFieldGID:       "33",
			MilestoneProgressFieldGID: new("34"),
			GHURLFieldGID:             new("35"),
			StatusField: &StatusField{
				CustomFieldGID: "41", OpenOptionGID: "42", InProgressLabel: new("doing"),
				InProgressOptionGID: new("43"), ClosedOptionGID: "44",
			},
			LabelFields: []LabelField{{CustomFieldGID: "51", Labels: map[string]string{"P1": "52", "P2": "53"}}},
		},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %+v\nwant %+v", got, want)
	}
}

// spec: config / Strict version 1 config loading
func TestStrictLoading(t *testing.T) {
	for _, tc := range []struct {
		name, src string
		want      []string
	}{
		{"unknown version hides later keys", "version: 2\nnew_key: 1\n", []string{`version: must be the number 1, got int "2"`}},
		{"quoted version", "version: \"1\"\n", []string{`version: must be the number 1, got str "1"`}},
		{"unknown version hides duplicate keys", "version: 2\na: 1\na: 2\n", []string{`version: must be the number 1, got int "2"`}},
		{"missing version hides duplicate keys", "a: 1\na: 2\n", []string{"version: is required"}},
		{"unknown version hides second document", "version: 2\n---\nversion: 1\n", []string{`version: must be the number 1, got int "2"`}},
		{"duplicate version", "version: 1\n" + minimal, []string{`line 2: mapping key "version" already defined at line 1`}},
		{"blank key", minimal + "~: 5\n", []string{"line 4: setting name must not be blank"}},
		{"blank nested key", minimal + "filters:\n  issues: {~: 5}\n", []string{"line 5: setting name must not be blank"}},
		{"missing version", "asana: {}\n", []string{"version: is required"}},
		{"blank version", "version:\n", []string{"version: is required"}},
		{"empty file", "", []string{"config: file is empty"}},
		{"only comments", "# nothing\n", []string{"config: file is empty"}},
		{"not a mapping", "- version: 1\n", []string{"config: must be a mapping of settings"}},
		{"second document", minimal + "---\nversion: 1\n", []string{"config: file must hold only one YAML document"}},
		{"mistyped key", minimal + "filters:\n  issues:\n    exclude_label: [x]\n",
			[]string{"line 6: field exclude_label not found in type config.IssueFilter"}},
		{"duplicate key", minimal + "asana: {}\n", []string{`line 4: mapping key "asana" already defined at line 2`}},
		{"line break in key stays on one line", minimal + "\"a\\nb\": 1\n",
			[]string{"line 4: field a b not found in type config.Config"}},
	} {
		t.Run(tc.name, func(t *testing.T) { check(t, tc.src, tc.want...) })
	}
	t.Run("syntax error", func(t *testing.T) {
		if _, got := parse([]byte("version: [1\n")); len(got) != 1 || !strings.Contains(got[0], "line") {
			t.Errorf("problems = %q, want one naming a line", got)
		}
	})
	t.Run("broken second document", func(t *testing.T) {
		if c, got := parse([]byte(minimal + "---\na: [1\n")); c != nil || len(got) != 1 {
			t.Errorf("config = %v, problems = %q, want one problem", c, got)
		}
	})
}

// spec: config / Required and complete GIDs
func TestGIDs(t *testing.T) {
	// Removing or spoiling one line of a complete config must report exactly that setting.
	for _, tc := range []struct{ line, path string }{
		{`  workspace_gid: "11"`, "asana.workspace_gid"},
		{`  project_gid: 1200000000000001`, "asana.project_gid"},
		{`  correlation_field_gid: 33`, "mappings.correlation_field_gid"},
		{`    custom_field_gid: 41`, "mappings.status_field.custom_field_gid"},
		{`    open_option_gid: 42`, "mappings.status_field.open_option_gid"},
		{`    in_progress_option_gid: 43`, "mappings.status_field.in_progress_option_gid"},
		{`    closed_option_gid: 44`, "mappings.status_field.closed_option_gid"},
	} {
		if strings.Count(full, tc.line+"\n") != 1 {
			t.Fatalf("fixture must hold %q once", tc.line)
		}
		key, _, _ := strings.Cut(tc.line, ":")
		t.Run("missing "+tc.path, func(t *testing.T) {
			check(t, strings.Replace(full, tc.line+"\n", "", 1), tc.path+": is required")
		})
		t.Run("not digits "+tc.path, func(t *testing.T) {
			check(t, strings.Replace(full, tc.line, key+": <gid>", 1), tc.path+`: must contain only digits, got "<gid>"`)
		})
	}

	const m = "version: 1\nasana: {workspace_gid: 11, project_gid: 22}\nmappings:\n  correlation_field_gid: 33\n"
	for _, tc := range []struct {
		name, src string
		want      []string
	}{
		{"minimal", minimal, nil},
		{"several problems at once", "version: 1\nasana: {workspace_gid: 11}\nmappings: {correlation_field_gid: 33, repo_field: {custom_field_gid: 21}}\n",
			[]string{"asana.project_gid: is required", "mappings.repo_field.option_gid: is required"}},
		{"empty repo field", m + "  repo_field: {}\n",
			[]string{"mappings.repo_field.custom_field_gid: is required", "mappings.repo_field.option_gid: is required"}},
		{"optional GIDs not digits", m + "  milestone_progress_field_gid: 3x\n  gh_url_field_gid: ٣\n",
			[]string{`mappings.milestone_progress_field_gid: must contain only digits, got "3x"`, `mappings.gh_url_field_gid: must contain only digits, got "٣"`}},
		{"blank optional GIDs", m + "  milestone_progress_field_gid:\n  gh_url_field_gid: ''\n",
			[]string{"mappings.milestone_progress_field_gid: must not be blank; remove the setting to leave it out", "mappings.gh_url_field_gid: must not be blank; remove the setting to leave it out"}},
		{"blank required GID", "version: 1\nasana: {workspace_gid: 11, project_gid: }\nmappings: {correlation_field_gid: 33}\n",
			[]string{"asana.project_gid: is required"}},
		{"blank label field", m + "  label_fields: [null, {custom_field_gid: x, labels: {P1: 52}}]\n",
			[]string{"mappings.label_fields[0].custom_field_gid: is required", "mappings.label_fields[0].labels: needs at least one label", `mappings.label_fields[1].custom_field_gid: must contain only digits, got "x"`}},
		{"blank sections are absent", m + "  repo_field:\n  status_field:\n  label_fields:\nfilters:\n", nil},
		{"status without in-progress pair", m + "  status_field: {custom_field_gid: 41, open_option_gid: 42, closed_option_gid: 44}\n", nil},
		{"in-progress option without label", m + "  status_field: {custom_field_gid: 41, open_option_gid: 42, closed_option_gid: 44, in_progress_option_gid: 43}\n",
			[]string{"mappings.status_field.in_progress_label: must not be blank"}},
		{"empty label field", m + "  label_fields: [{}]\n",
			[]string{"mappings.label_fields[0].custom_field_gid: is required", "mappings.label_fields[0].labels: needs at least one label"}},
		{"label options", m + "  label_fields: [{custom_field_gid: 51, labels: {P2: x, P1: }}]\n",
			[]string{`mappings.label_fields[0].labels["P1"]: is required`, `mappings.label_fields[0].labels["P2"]: must contain only digits, got "x"`}},
	} {
		t.Run(tc.name, func(t *testing.T) { check(t, tc.src, tc.want...) })
	}
}

// spec: config / Filters are opt-in
func TestFiltersOptIn(t *testing.T) {
	for _, tc := range []struct {
		name, filters string
		want          Filters
	}{
		{"no filters", "", Filters{}},
		{"blank issues", "filters: {issues: }\n", Filters{}},
		{"empty issues", "filters: {issues: {}}\n", Filters{Issues: &IssueFilter{}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c, problems := parse([]byte(minimal + tc.filters))
			if len(problems) > 0 {
				t.Fatalf("problems: %q", problems)
			}
			if !reflect.DeepEqual(c.Filters, tc.want) {
				t.Errorf("filters = %+v, want %+v", c.Filters, tc.want)
			}
		})
	}
}

// spec: config / Unambiguous labels
func TestLabels(t *testing.T) {
	const labels = "version: 1\nasana: {workspace_gid: 11, project_gid: 22}\nmappings:\n  correlation_field_gid: 33\n  label_fields:\n"
	for _, tc := range []struct {
		name, src string
		want      []string
	}{
		{"overlap ignores case", minimal + "filters: {issues: {include_labels: [ok, Bug], exclude_labels: [no, BUG]}}\n",
			[]string{`filters.issues.exclude_labels[1]: label "BUG" is also in include_labels`}},
		{"blank filter labels", minimal + "filters: {issues: {include_labels: [' '], exclude_labels: [' ']}}\n",
			[]string{"filters.issues.include_labels[0]: must not be blank", "filters.issues.exclude_labels[0]: must not be blank"}},
		{"one label mapped twice", labels + "    - {custom_field_gid: 51, labels: {P1: 52, p1: 53}}\n",
			[]string{`mappings.label_fields[0].labels["p1"]: repeats another label; labels ignore case`}},
		{"overlap in Greek sigma forms", minimal + "filters: {issues: {include_labels: [Σ], exclude_labels: [ς]}}\n",
			[]string{`filters.issues.exclude_labels[0]: label "ς" is also in include_labels`}},
		{"Greek sigma mapped twice", labels + "    - {custom_field_gid: 51, labels: {Σ: 5, ς: 6}}\n",
			[]string{`mappings.label_fields[0].labels["ς"]: repeats another label; labels ignore case`}},
		{"null include item", minimal + "filters:\n  issues:\n    include_labels:\n      -\n",
			[]string{"filters.issues.include_labels[0]: must not be blank"}},
		{"null items keep later indexes", minimal + "filters: {issues: {include_labels: [a], exclude_labels: [~, A]}}\n",
			[]string{"filters.issues.exclude_labels[0]: must not be blank", `filters.issues.exclude_labels[1]: label "A" is also in include_labels`}},
		{"aliased null item", minimal + "filters: {issues: {include_labels: [&n ~, *n]}}\n",
			[]string{"filters.issues.include_labels[0]: must not be blank", "filters.issues.include_labels[1]: must not be blank"}},
		{"quoted null is a label", minimal + "filters: {issues: {include_labels: ['null', '~']}}\n", nil},
		{"null mapped label", labels + "    - {custom_field_gid: 51, labels: {~: 5, foo: 6}}\n",
			[]string{`mappings.label_fields[0].labels[""]: label must not be blank`}},
		{"null and empty label", labels + "    - {custom_field_gid: 51, labels: {~: 5, '': 6}}\n",
			[]string{`line 6: mapping key "" already defined at line 6`}},
		{"blank mapped label", labels + "    - {custom_field_gid: 51, labels: {' ': 52}}\n",
			[]string{`mappings.label_fields[0].labels[" "]: label must not be blank`}},
		{"same label in two fields", labels + "    - {custom_field_gid: 51, labels: {P1: 52}}\n    - {custom_field_gid: 61, labels: {p1: 62}}\n", nil},
		{"empty in-progress label alone", strings.Replace(strings.Replace(full, "label: doing", "label: ''", 1), "    in_progress_option_gid: 43\n", "", 1),
			[]string{"mappings.status_field.in_progress_label: must not be blank", "mappings.status_field.in_progress_option_gid: is required"}},
		{"null in-progress label alone", strings.Replace(strings.Replace(full, "label: doing", "label:", 1), "    in_progress_option_gid: 43\n", "", 1),
			[]string{"mappings.status_field.in_progress_label: must not be blank", "mappings.status_field.in_progress_option_gid: is required"}},
		{"blank in-progress label", strings.Replace(full, "label: doing", "label: ' '", 1),
			[]string{"mappings.status_field.in_progress_label: must not be blank"}},
	} {
		t.Run(tc.name, func(t *testing.T) { check(t, tc.src, tc.want...) })
	}
}
