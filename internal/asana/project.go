package asana

import (
	"context"
	"errors"
	"net/http"
	"net/url"
)

// Ref is an object known by its GID and name.
type Ref struct {
	GID  string `json:"gid"`
	Name string `json:"name"`
}

// Project is a project and the workspace that holds it.
type Project struct {
	Ref
	Workspace Ref `json:"workspace"`
}

// CustomField is a custom field in use on a project. Type is Asana's
// resource_subtype, such as text, number, enum or multi_enum.
type CustomField struct {
	Ref
	Type        string       `json:"type"`
	Format      string       `json:"-"`            // of a number field, such as percentage or none
	EnumOptions []EnumOption `json:"enum_options"` // never nil
}

// EnumOption is one choice of an enum or multi_enum field. A disabled option
// can still be the value of a task but cannot be chosen.
type EnumOption struct {
	Ref
	Enabled bool `json:"enabled"`
}

// Snapshot is everything the sync compares against in one project.
type Snapshot struct {
	Sections     []Ref
	CustomFields []CustomField
	Tasks        []Task
}

// Task is a task or milestone, completed or not.
type Task struct {
	GID             string
	Name            string
	Notes           string
	Completed       bool
	DueOn           string // YYYY-MM-DD, or empty
	ResourceSubtype string
	SectionGID      string // the section in the snapshot's project
	DependencyGIDs  []string
	// CustomFields is keyed by field GID. Unset fields, and fields of types
	// that Value cannot hold, are left out.
	CustomFields map[string]Value
}

// Value is the value of a text, number, enum or multi_enum field; only the part
// for the field's type is set.
type Value struct {
	Text       string
	Number     *float64
	OptionGIDs []string
}

// Project reads a project's name and workspace.
func (c *Client) Project(ctx context.Context, projectGID string) (Project, error) {
	var p Project
	path := "/projects/" + projectGID
	if err := c.do(ctx, http.MethodGet, path+"?"+url.Values{"opt_fields": {"name,workspace.name"}}.Encode(), nil, &p); err != nil {
		return Project{}, err
	}
	if p.GID != projectGID || !isGID(p.Workspace.GID) {
		return Project{}, c.fail(http.MethodGet, path, errors.New("unexpected response: not the requested project with its workspace"))
	}
	return p, nil
}

// Sections reads the sections of a project, in order.
func (c *Client) Sections(ctx context.Context, projectGID string) ([]Ref, error) {
	return list(ctx, c, "/projects/"+projectGID+"/sections", "name", func(s Ref) (Ref, bool) { return s, isGID(s.GID) })
}

// CustomFields reads the custom fields in use on a project.
func (c *Client) CustomFields(ctx context.Context, projectGID string) ([]CustomField, error) {
	type setting struct {
		CustomField struct {
			CustomField
			ResourceSubtype string `json:"resource_subtype"`
			Format          string `json:"format"`
		} `json:"custom_field"`
	}
	return list(ctx, c, "/projects/"+projectGID+"/custom_field_settings",
		"custom_field.name,custom_field.resource_subtype,custom_field.format,custom_field.enum_options.name,custom_field.enum_options.enabled",
		func(s setting) (CustomField, bool) {
			f := s.CustomField.CustomField
			f.Type = s.CustomField.ResourceSubtype
			f.Format = s.CustomField.Format
			if f.EnumOptions == nil {
				f.EnumOptions = []EnumOption{}
			}
			ok := isGID(f.GID)
			for _, o := range f.EnumOptions {
				ok = ok && isGID(o.GID)
			}
			return f, ok
		})
}

// Snapshot reads a whole project. It returns nothing on any error: a caller
// working from part of a project would recreate the tasks it did not see.
func (c *Client) Snapshot(ctx context.Context, projectGID string) (*Snapshot, error) {
	var s Snapshot
	var err error
	if s.Sections, err = c.Sections(ctx, projectGID); err != nil {
		return nil, err
	}
	if s.CustomFields, err = c.CustomFields(ctx, projectGID); err != nil {
		return nil, err
	}
	if s.Tasks, err = c.tasks(ctx, projectGID); err != nil {
		return nil, err
	}
	return &s, nil
}

// Whole custom_fields would repeat each field's definition on every task.
const taskFields = "name,notes,completed,due_on,resource_subtype,dependencies," +
	"memberships.project,memberships.section," +
	"custom_fields.text_value,custom_fields.number_value,custom_fields.enum_value,custom_fields.multi_enum_values"

// rawTask is a task as Asana sends it.
type rawTask struct {
	Ref
	Notes           string `json:"notes"`
	Completed       bool   `json:"completed"`
	DueOn           string `json:"due_on"`
	ResourceSubtype string `json:"resource_subtype"`
	Dependencies    []Ref  `json:"dependencies"`
	Memberships     []struct {
		Project Ref  `json:"project"`
		Section *Ref `json:"section"`
	} `json:"memberships"`
	CustomFields []struct {
		GID             string   `json:"gid"`
		TextValue       string   `json:"text_value"`
		NumberValue     *float64 `json:"number_value"`
		EnumValue       *Ref     `json:"enum_value"`
		MultiEnumValues []Ref    `json:"multi_enum_values"`
	} `json:"custom_fields"`
}

func (c *Client) tasks(ctx context.Context, projectGID string) ([]Task, error) {
	return list(ctx, c, "/projects/"+projectGID+"/tasks", taskFields, func(r rawTask) (Task, bool) {
		return r.task(projectGID)
	})
}

// task converts r, and reports whether every GID in it is usable.
func (r rawTask) task(projectGID string) (Task, bool) {
	t := Task{
		GID: r.GID, Name: r.Name, Notes: r.Notes, Completed: r.Completed, DueOn: r.DueOn,
		ResourceSubtype: r.ResourceSubtype, CustomFields: map[string]Value{},
	}
	ok := isGID(r.GID)
	for _, d := range r.Dependencies {
		ok = ok && isGID(d.GID)
		t.DependencyGIDs = append(t.DependencyGIDs, d.GID)
	}
	for _, m := range r.Memberships {
		ok = ok && isGID(m.Project.GID) && (m.Section == nil || isGID(m.Section.GID))
		if m.Project.GID == projectGID && m.Section != nil {
			t.SectionGID = m.Section.GID
		}
	}
	for _, f := range r.CustomFields {
		ok = ok && isGID(f.GID)
		v := Value{Text: f.TextValue, Number: f.NumberValue}
		options := f.MultiEnumValues
		if f.EnumValue != nil {
			options = []Ref{*f.EnumValue}
		}
		for _, o := range options {
			ok = ok && isGID(o.GID)
			v.OptionGIDs = append(v.OptionGIDs, o.GID)
		}
		if v.Text != "" || v.Number != nil || v.OptionGIDs != nil {
			t.CustomFields[f.GID] = v
		}
	}
	return t, ok
}

// list reads every page of a collection. convert turns an item into its result
// and reports whether every GID in it is usable.
func list[Raw, T any](ctx context.Context, c *Client, path, fields string, convert func(Raw) (T, bool)) ([]T, error) {
	query := url.Values{"limit": {"100"}, "opt_fields": {fields}}
	all := []T{}
	seen := map[string]bool{"": true} // offsets; an empty one would start over
	for {
		var page []Raw
		next, err := c.request(ctx, http.MethodGet, path+"?"+query.Encode(), nil, &page, true)
		if err != nil {
			return nil, err
		}
		for _, raw := range page {
			item, ok := convert(raw)
			if !ok {
				return nil, c.fail(http.MethodGet, path, errors.New("unexpected response: an item has a missing or malformed GID"))
			}
			all = append(all, item)
		}
		if next == nil {
			return all, nil
		}
		if seen[next.Offset] {
			return nil, c.fail(http.MethodGet, path, errors.New("unexpected response: the next page has a missing or repeated offset"))
		}
		seen[next.Offset] = true
		query.Set("offset", next.Offset)
	}
}
