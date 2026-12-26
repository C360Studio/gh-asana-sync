// Package config loads and validates the asana-sync YAML config.
package config

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
	"slices"
	"strings"

	"go.yaml.in/yaml/v3"
)

// Config is a version 1 config file.
type Config struct {
	Version  int      `yaml:"version"`
	Asana    Asana    `yaml:"asana"`
	Filters  Filters  `yaml:"filters"`
	Mappings Mappings `yaml:"mappings"`
}

// Asana names the project to sync into.
type Asana struct {
	WorkspaceGID string `yaml:"workspace_gid"`
	ProjectGID   string `yaml:"project_gid"`
}

// Filters selects what syncs. Nothing does unless it is switched on.
type Filters struct {
	SyncMilestones bool `yaml:"sync_milestones"`
	SyncReleases   bool `yaml:"sync_releases"`
	// Issues is nil when no issues sync; an empty filter syncs all of them.
	Issues *IssueFilter `yaml:"issues"`
}

// IssueFilter limits which issues sync. Labels compare without regard to case.
type IssueFilter struct {
	RequireMilestone bool     `yaml:"require_milestone"`
	IncludeLabels    []string `yaml:"include_labels"`
	ExcludeLabels    []string `yaml:"exclude_labels"`
}

// Mappings names the Asana custom fields to write. A nil or empty mapping is
// not synced; only CorrelationFieldGID is required.
type Mappings struct {
	RepoField                 *RepoField   `yaml:"repo_field"`
	CorrelationFieldGID       string       `yaml:"correlation_field_gid"`
	MilestoneProgressFieldGID string       `yaml:"milestone_progress_field_gid"`
	GHURLFieldGID             string       `yaml:"gh_url_field_gid"`
	StatusField               *StatusField `yaml:"status_field"`
	LabelFields               []LabelField `yaml:"label_fields"`
}

// RepoField marks each task with the option that stands for this repository.
type RepoField struct {
	CustomFieldGID string `yaml:"custom_field_gid"`
	OptionGID      string `yaml:"option_gid"`
}

// StatusField maps issue state to options. The in-progress pair is optional.
type StatusField struct {
	CustomFieldGID      string `yaml:"custom_field_gid"`
	OpenOptionGID       string `yaml:"open_option_gid"`
	InProgressLabel     string `yaml:"in_progress_label"`
	InProgressOptionGID string `yaml:"in_progress_option_gid"`
	ClosedOptionGID     string `yaml:"closed_option_gid"`
}

// LabelField maps GitHub labels to options of one custom field.
type LabelField struct {
	CustomFieldGID string            `yaml:"custom_field_gid"`
	Labels         map[string]string `yaml:"labels"` // label -> option GID
}

// Load reads and validates the config at path. The config is usable only when
// no problems are returned.
func Load(path string) (*Config, []string) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, []string{err.Error()}
	}
	return parse(data)
}

func parse(data []byte) (*Config, []string) {
	var doc yaml.Node
	if err := yaml.Unmarshal(data, &doc); err != nil {
		return nil, decodeProblems(err)
	}
	if doc.IsZero() {
		return nil, []string{"config: file is empty"}
	}
	if doc.Content[0].Kind != yaml.MappingNode {
		return nil, []string{"config: must be a mapping of settings"}
	}

	// The version comes first: a file for another version would otherwise
	// fail with a list of unknown keys instead of the real reason.
	var head struct {
		Version yaml.Node `yaml:"version"`
	}
	if err := doc.Decode(&head); err != nil {
		return nil, decodeProblems(err)
	}
	if head.Version.IsZero() || head.Version.Tag == "!!null" {
		return nil, []string{"version: is required"}
	}
	if head.Version.Tag != "!!int" || head.Version.Value != "1" {
		return nil, []string{fmt.Sprintf("version: must be the number 1, got %s %q", strings.TrimPrefix(head.Version.Tag, "!!"), head.Version.Value)}
	}

	var c Config
	dec := yaml.NewDecoder(bytes.NewReader(data))
	dec.KnownFields(true)
	if err := dec.Decode(&c); err != nil {
		return nil, decodeProblems(err)
	}
	if err := dec.Decode(new(yaml.Node)); err == nil {
		return nil, []string{"config: file must hold only one YAML document"}
	} else if !errors.Is(err, io.EOF) {
		return nil, decodeProblems(err)
	}
	if problems := c.validate(); len(problems) > 0 {
		return nil, problems
	}
	return &c, nil
}

// decodeProblems splits a YAML error into one single-line problem each; quoted
// keys can carry line breaks into the library's messages.
func decodeProblems(err error) []string {
	problems := []string{err.Error()}
	if te, ok := errors.AsType[*yaml.TypeError](err); ok {
		problems = slices.Clone(te.Errors)
	}
	for i, p := range problems {
		problems[i] = strings.Join(strings.Fields(p), " ")
	}
	return problems
}

func (c *Config) validate() []string {
	var problems []string
	add := func(path, format string, args ...any) {
		problems = append(problems, path+": "+fmt.Sprintf(format, args...))
	}
	optionalGID := func(path, gid string) {
		if strings.Trim(gid, "0123456789") != "" {
			add(path, "must contain only digits, got %q", gid)
		}
	}
	requiredGID := func(path, gid string) {
		if gid == "" {
			add(path, "is required")
		}
		optionalGID(path, gid)
	}

	requiredGID("asana.workspace_gid", c.Asana.WorkspaceGID)
	requiredGID("asana.project_gid", c.Asana.ProjectGID)

	if f := c.Filters.Issues; f != nil {
		included := map[string]bool{}
		for i, l := range f.IncludeLabels {
			if isBlank(l) {
				add(fmt.Sprintf("filters.issues.include_labels[%d]", i), "must not be blank")
			}
			included[strings.ToLower(l)] = true
		}
		for i, l := range f.ExcludeLabels {
			path := fmt.Sprintf("filters.issues.exclude_labels[%d]", i)
			if isBlank(l) {
				add(path, "must not be blank")
			} else if included[strings.ToLower(l)] {
				add(path, "label %q is also in include_labels", l)
			}
		}
	}

	m := c.Mappings
	if r := m.RepoField; r != nil {
		requiredGID("mappings.repo_field.custom_field_gid", r.CustomFieldGID)
		requiredGID("mappings.repo_field.option_gid", r.OptionGID)
	}
	requiredGID("mappings.correlation_field_gid", m.CorrelationFieldGID)
	optionalGID("mappings.milestone_progress_field_gid", m.MilestoneProgressFieldGID)
	optionalGID("mappings.gh_url_field_gid", m.GHURLFieldGID)
	if s := m.StatusField; s != nil {
		requiredGID("mappings.status_field.custom_field_gid", s.CustomFieldGID)
		requiredGID("mappings.status_field.open_option_gid", s.OpenOptionGID)
		if s.InProgressLabel != "" || s.InProgressOptionGID != "" {
			if isBlank(s.InProgressLabel) {
				add("mappings.status_field.in_progress_label", "must not be blank")
			}
			requiredGID("mappings.status_field.in_progress_option_gid", s.InProgressOptionGID)
		}
		requiredGID("mappings.status_field.closed_option_gid", s.ClosedOptionGID)
	}
	for i, f := range m.LabelFields {
		path := fmt.Sprintf("mappings.label_fields[%d]", i)
		requiredGID(path+".custom_field_gid", f.CustomFieldGID)
		if len(f.Labels) == 0 {
			add(path+".labels", "needs at least one label")
		}
		seen := map[string]string{}
		for _, l := range slices.Sorted(maps.Keys(f.Labels)) {
			labelPath := fmt.Sprintf("%s.labels[%q]", path, l)
			if isBlank(l) {
				add(labelPath, "label must not be blank")
			} else if first, dup := seen[strings.ToLower(l)]; dup {
				add(labelPath, "repeats label %q; labels ignore case", first)
			}
			seen[strings.ToLower(l)] = l
			requiredGID(labelPath, f.Labels[l])
		}
	}
	return problems
}

func isBlank(s string) bool { return strings.TrimSpace(s) == "" }
