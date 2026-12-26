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

// IssueFilter limits which issues sync. Labels compare with strings.EqualFold.
type IssueFilter struct {
	RequireMilestone bool     `yaml:"require_milestone"`
	IncludeLabels    []string `yaml:"include_labels"`
	ExcludeLabels    []string `yaml:"exclude_labels"`
}

// Mappings names the Asana custom fields to write. A nil or empty mapping is
// not synced, and a loaded optional string is never blank; only CorrelationFieldGID is required.
type Mappings struct {
	RepoField                 *RepoField   `yaml:"repo_field"`
	CorrelationFieldGID       string       `yaml:"correlation_field_gid"`
	MilestoneProgressFieldGID *string      `yaml:"milestone_progress_field_gid"`
	GHURLFieldGID             *string      `yaml:"gh_url_field_gid"`
	StatusField               *StatusField `yaml:"status_field"`
	LabelFields               []LabelField `yaml:"label_fields"`
}

// RepoField marks each task with the option that stands for this repository.
type RepoField struct {
	CustomFieldGID string `yaml:"custom_field_gid"`
	OptionGID      string `yaml:"option_gid"`
}

// StatusField maps issue state to options. The in-progress pair is both nil or
// both set.
type StatusField struct {
	CustomFieldGID      string  `yaml:"custom_field_gid"`
	OpenOptionGID       string  `yaml:"open_option_gid"`
	InProgressLabel     *string `yaml:"in_progress_label"`
	InProgressOptionGID *string `yaml:"in_progress_option_gid"`
	ClosedOptionGID     string  `yaml:"closed_option_gid"`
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
	root := doc.Content[0]
	if root.Kind != yaml.MappingNode {
		return nil, []string{"config: must be a mapping of settings"}
	}
	if p := versionProblem(root); p != "" {
		return nil, []string{p}
	}

	// The first decode only finds unknown and duplicate keys. The second, after
	// fillBlanks, gives the values to validate.
	var problems []string
	dec := yaml.NewDecoder(bytes.NewReader(data))
	dec.KnownFields(true)
	if err := dec.Decode(new(Config)); err != nil {
		problems = decodeProblems(err)
	}
	if problems = append(problems, fillBlanks(root, "")...); len(problems) > 0 {
		return nil, problems
	}
	if err := dec.Decode(new(yaml.Node)); err == nil {
		return nil, []string{"config: file must hold only one YAML document"}
	} else if !errors.Is(err, io.EOF) {
		return nil, decodeProblems(err)
	}
	var c Config
	if err := root.Decode(&c); err != nil {
		return nil, decodeProblems(err)
	}
	if problems := c.validate(); len(problems) > 0 {
		return nil, problems
	}
	return &c, nil
}

// versionProblem reads the version without decoding anything else: a file for
// another version should fail for that reason, not for its other settings.
func versionProblem(root *yaml.Node) string {
	v := lookup(root, "version", map[*yaml.Node]bool{})
	if v == nil || isNull(v) {
		return "version: is required"
	}
	if v.ShortTag() != "!!int" || v.Value != "1" {
		return fmt.Sprintf("version: must be the number 1, got %s %q", strings.TrimPrefix(v.ShortTag(), "!!"), v.Value)
	}
	return ""
}

// lookup finds the value the YAML library would decode for key: a key in the
// mapping itself, else one merged in with <<, where the first of a list wins.
// seen stops an anchor that merges itself, which only decoding rejects.
func lookup(n *yaml.Node, key string, seen map[*yaml.Node]bool) *yaml.Node {
	n = resolve(n)
	if seen[n] {
		return nil
	}
	seen[n] = true
	if n.Kind == yaml.SequenceNode {
		for _, item := range n.Content {
			if v := lookup(item, key, seen); v != nil {
				return v
			}
		}
		return nil
	}
	var merged *yaml.Node
	for i := 0; i+1 < len(n.Content); i += 2 {
		if isMerge(n.Content[i]) {
			merged = n.Content[i+1]
		} else if k := resolve(n.Content[i]); k.Kind == yaml.ScalarNode && k.Value == key {
			return resolve(n.Content[i+1])
		}
	}
	if merged == nil {
		return nil
	}
	return lookup(merged, key, seen)
}

// fillBlanks makes null entries visible to validation. The YAML library drops
// null list items and null keys, so a blank label would silently remove a
// filter and shift later indexes. Blank list items, label names, labels and
// GIDs become empty values; a blank setting name is returned as a problem.
// Blank sections, lists and switches stay null, which means absent.
// Alias keys become plain keys, or the library would miss that they repeat one.
// key is the setting that holds n; what << merges in belongs to the same one.
func fillBlanks(n *yaml.Node, key string) []string {
	var problems []string
	for i, child := range n.Content {
		isValue := n.Kind == yaml.MappingNode && i%2 == 1
		childKey := key
		if isValue && !isMerge(n.Content[i-1]) {
			childKey = n.Content[i-1].Value
		}
		if isNull(resolve(child)) {
			switch {
			case n.Kind == yaml.MappingNode && !isValue && key != "labels":
				problems = append(problems, fmt.Sprintf("line %d: setting name must not be blank", child.Line))
			case n.Kind == yaml.SequenceNode && key == "label_fields":
				n.Content[i] = &yaml.Node{Kind: yaml.MappingNode, Tag: "!!map", Line: child.Line}
			case !isValue || strings.HasSuffix(childKey, "_gid") || childKey == "in_progress_label":
				n.Content[i] = &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Line: child.Line}
			}
			continue
		}
		if k := resolve(child); n.Kind == yaml.MappingNode && !isValue && k != child && k.Kind == yaml.ScalarNode {
			n.Content[i] = &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: k.Value, Line: child.Line}
			continue
		}
		problems = append(problems, fillBlanks(child, childKey)...)
	}
	return problems
}

// resolve follows an alias to its anchor. fillBlanks does not descend through
// aliases, since it visits each anchor where it is defined.
func resolve(n *yaml.Node) *yaml.Node {
	if n.Kind == yaml.AliasNode {
		return n.Alias
	}
	return n
}

// isMerge reports a << key. An alias to one is an ordinary key to the library.
func isMerge(n *yaml.Node) bool { return n.Kind == yaml.ScalarNode && n.ShortTag() == "!!merge" }

func isNull(n *yaml.Node) bool { return n.Kind == yaml.ScalarNode && n.ShortTag() == "!!null" }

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
	requiredGID := func(path, gid string) {
		if gid == "" {
			add(path, "is required")
		} else if strings.Trim(gid, "0123456789") != "" {
			add(path, "must contain only digits, got %q", gid)
		}
	}
	optionalGID := func(path string, gid *string) {
		if gid != nil && *gid == "" {
			add(path, "must not be blank; remove the setting to leave it out")
		} else if gid != nil {
			requiredGID(path, *gid)
		}
	}

	requiredGID("asana.workspace_gid", c.Asana.WorkspaceGID)
	requiredGID("asana.project_gid", c.Asana.ProjectGID)

	if f := c.Filters.Issues; f != nil {
		for i, l := range f.IncludeLabels {
			if isBlank(l) {
				add(fmt.Sprintf("filters.issues.include_labels[%d]", i), "must not be blank")
			}
		}
		for i, l := range f.ExcludeLabels {
			path := fmt.Sprintf("filters.issues.exclude_labels[%d]", i)
			if isBlank(l) {
				add(path, "must not be blank")
			} else if containsLabel(f.IncludeLabels, l) {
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
		if s.InProgressLabel != nil || s.InProgressOptionGID != nil {
			if s.InProgressLabel == nil || isBlank(*s.InProgressLabel) {
				add("mappings.status_field.in_progress_label", "must not be blank")
			}
			if s.InProgressOptionGID == nil {
				add("mappings.status_field.in_progress_option_gid", "is required")
			} else {
				requiredGID("mappings.status_field.in_progress_option_gid", *s.InProgressOptionGID)
			}
		}
		requiredGID("mappings.status_field.closed_option_gid", s.ClosedOptionGID)
	}
	for i, f := range m.LabelFields {
		path := fmt.Sprintf("mappings.label_fields[%d]", i)
		requiredGID(path+".custom_field_gid", f.CustomFieldGID)
		if len(f.Labels) == 0 {
			add(path+".labels", "needs at least one label")
		}
		labels := slices.Sorted(maps.Keys(f.Labels))
		for j, l := range labels {
			labelPath := fmt.Sprintf("%s.labels[%q]", path, l)
			if isBlank(l) {
				add(labelPath, "label must not be blank")
			} else if containsLabel(labels[:j], l) {
				add(labelPath, "repeats another label; labels ignore case")
			}
			requiredGID(labelPath, f.Labels[l])
		}
	}
	return problems
}

func isBlank(s string) bool { return strings.TrimSpace(s) == "" }

// containsLabel compares as GitHub does, without regard to case.
func containsLabel(labels []string, label string) bool {
	return slices.ContainsFunc(labels, func(l string) bool { return strings.EqualFold(l, label) })
}
