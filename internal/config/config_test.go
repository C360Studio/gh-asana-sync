package config

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"go.yaml.in/yaml/v3"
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

// spec: config / Strict version 1 config loading
func TestVersionThroughAliasOrMerge(t *testing.T) {
	const (
		rest  = "asana: {workspace_gid: 1, project_gid: 2}\nmappings: {correlation_field_gid: 3}\n"
		alias = "filters: {issues: {include_labels: [&v version]}}\n*v : "
		got2  = `version: must be the number 1, got int "2"`
		none  = "version: is required"
	)
	for _, tc := range []struct {
		name, src string
		want      []string
	}{
		{"alias key", alias + "1\n" + rest, nil},
		{"alias key, version 2", alias + "2\n" + rest, []string{got2}},
		{"merge", "<<: {version: 1}\n" + rest, nil},
		{"merge, version 2", "<<: {version: 2}\n" + rest, []string{got2}},
		{"merge list", "<<: [{version: 1}]\n" + rest, nil},
		{"merge list, version 2", "<<: [{version: 2}]\n" + rest, []string{got2}},
		{"first in merge list wins", "<<: [{version: 1}, {version: 2}]\n" + rest, nil},
		{"first in merge list wins, version 2", "<<: [{version: 2}, {version: 1}]\n" + rest, []string{got2}},
		{"nested merge", "<<: {<<: {version: 1}}\n" + rest, nil},
		{"alias key in merge", "filters: {issues: {include_labels: [&v version]}}\n<<: {*v : 1}\n" + rest, nil},
		{"alias value", "asana: {workspace_gid: &one 1, project_gid: 2}\nversion: *one\nmappings: {correlation_field_gid: 3}\n", nil},
		{"explicit overrides merge", "<<: {version: 2}\nversion: 1\n" + rest, nil},
		{"explicit overrides merge, version 2", "version: 2\n<<: {version: 1}\n" + rest, []string{got2}},
		{"explicit blank overrides merge", "version:\n<<: {version: 1}\n" + rest, []string{none}},
		{"merged version hides duplicate keys", "<<: {version: 2, a: 1, a: 2}\nb: 1\nb: 2\n", []string{got2}},
		{"merge without version", "<<: {filters: {}}\n" + rest, []string{none}},
		{"quoted << is not a merge", "'<<': {version: 1}\n" + rest, []string{none}},
		{"anchor merging itself", "&r\n<<: *r\n" + rest, []string{none}},
		{"version twice, once by alias", alias + "1\nversion: 1\n" + rest, []string{"line 3: field version already set in type config.Config"}},
	} {
		t.Run(tc.name, func(t *testing.T) { check(t, tc.src, tc.want...) })
	}
}

// Moving a mapping's settings behind << does not change what the file means, so
// each mapping, rewritten in each way, must load or fail as the plain file does.
//
// spec: config / Strict version 1 config loading
// spec: config / Required and complete GIDs
// spec: config / Unambiguous labels
func TestMergeDoesNotChangeResult(t *testing.T) {
	node := func(kind yaml.Kind, tag, value string, content ...*yaml.Node) *yaml.Node {
		return &yaml.Node{Kind: kind, Tag: tag, Value: value, Content: content}
	}
	mapping := func(content ...*yaml.Node) *yaml.Node { return node(yaml.MappingNode, "!!map", "", content...) }
	mergeKey := func() *yaml.Node { return node(yaml.ScalarNode, "!!merge", "<<") }
	rewrites := map[string]func(c []*yaml.Node) []*yaml.Node{
		"all merged":     func(c []*yaml.Node) []*yaml.Node { return []*yaml.Node{mergeKey(), mapping(c...)} },
		"first explicit": func(c []*yaml.Node) []*yaml.Node { return append(c[:2:2], mergeKey(), mapping(c[2:]...)) },
		"merge list": func(c []*yaml.Node) []*yaml.Node {
			return []*yaml.Node{mergeKey(), node(yaml.SequenceNode, "!!seq", "", mapping(c[:2]...), mapping(c[2:]...))}
		},
		"overridden": func(c []*yaml.Node) []*yaml.Node {
			return append(c[:len(c):len(c)], mergeKey(), mapping(c[0], node(yaml.ScalarNode, "!!str", "other")))
		},
	}
	var mappings func(n *yaml.Node) []*yaml.Node
	mappings = func(n *yaml.Node) []*yaml.Node {
		var found []*yaml.Node
		if n.Kind == yaml.MappingNode {
			found = append(found, n)
		}
		for _, c := range n.Content {
			found = append(found, mappings(c)...)
		}
		return found
	}

	for name, src := range map[string]string{
		"valid":            full,
		"version 2":        strings.Replace(full, "version: 1", "version: 2", 1),
		"blank version":    strings.Replace(full, "version: 1", "version:", 1),
		"blank GIDs":       strings.NewReplacer("gid: 34", "gid:", "gid: 43", "gid:", "gid: 22", "gid: ~").Replace(full),
		"blank label":      strings.Replace(full, "label: doing", "label:", 1),
		"blank list items": strings.Replace(full, "[bug, feature]", "[~, wontfix]", 1),
		"blank label key":  strings.Replace(full, "{P1: 52,", "{~: 52,", 1),
		"blank option":     strings.Replace(full, "{P1: 52,", "{P1: ,", 1),
		"repeated label":   strings.Replace(full, "{P1: 52,", "{p2: 52,", 1),
	} {
		wantConfig, wantProblems := parse([]byte(src))
		if (name == "valid") != (len(wantProblems) == 0) {
			t.Fatalf("%s: plain file gives problems %q", name, wantProblems)
		}
		if strings.Contains(strings.Join(wantProblems, "\n"), "line ") {
			t.Fatalf("%s: rewriting moves lines, so the fixture must fail a rule, not decoding: %q", name, wantProblems)
		}
		for rewriteName, rewrite := range rewrites {
			for i := 0; ; i++ {
				var doc yaml.Node
				if err := yaml.Unmarshal([]byte(src), &doc); err != nil {
					t.Fatal(err)
				}
				all := mappings(&doc)
				if i == len(all) {
					if i != 9 {
						t.Fatalf("%s: rewrote %d mappings, want the fixture's 9", name, i)
					}
					break
				}
				all[i].Content = rewrite(all[i].Content)
				out, err := yaml.Marshal(&doc)
				if err != nil {
					t.Fatal(err)
				}
				if !strings.Contains(string(out), "<<:") {
					t.Fatalf("no merge in rewritten file:\n%s", out)
				}
				gotConfig, gotProblems := parse(out)
				if !reflect.DeepEqual(gotProblems, wantProblems) || !reflect.DeepEqual(gotConfig, wantConfig) {
					t.Errorf("%s, %s, mapping %d: problems = %q, want %q\n%s", name, rewriteName, i, gotProblems, wantProblems, out)
				}
			}
		}
	}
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
		{"label repeated by alias", labels + "    - {custom_field_gid: 51, labels: {&p P1: 5, *p : 6}}\n",
			[]string{`line 6: mapping key "P1" already defined at line 6`}},
		{"aliased label, once", labels + "    - {custom_field_gid: 51, labels: {&p P1: 5}}\n    - {custom_field_gid: 61, labels: {*p : 6}}\n", nil},
		{"null label by alias key", minimal + "filters: {issues: {exclude_labels: [&i include_labels], *i : [~]}}\n",
			[]string{"filters.issues.include_labels[0]: must not be blank"}},
		{"label overriding a merged one", labels + "    - {custom_field_gid: 51, labels: {<<: {P1: 5}, P1: 6}}\n", nil},
		{"merged label in other case", labels + "    - {custom_field_gid: 51, labels: {<<: {P1: 5}, p1: 6}}\n",
			[]string{`mappings.label_fields[0].labels["p1"]: repeats another label; labels ignore case`}},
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
