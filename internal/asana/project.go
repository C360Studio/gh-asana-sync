package asana

import (
	"context"
	"fmt"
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
	var out struct {
		Data Project `json:"data"`
	}
	err := c.do(ctx, http.MethodGet, "/projects/"+projectGID+"?"+url.Values{"opt_fields": {"name,workspace.name"}}.Encode(), nil, &out)
	return out.Data, err
}

// Sections reads the sections of a project, in order.
func (c *Client) Sections(ctx context.Context, projectGID string) ([]Ref, error) {
	return list[Ref](ctx, c, "/projects/"+projectGID+"/sections", "name")
}

// CustomFields reads the custom fields in use on a project.
func (c *Client) CustomFields(ctx context.Context, projectGID string) ([]CustomField, error) {
	settings, err := list[struct {
		CustomField struct {
			CustomField
			ResourceSubtype string `json:"resource_subtype"`
		} `json:"custom_field"`
	}](ctx, c, "/projects/"+projectGID+"/custom_field_settings",
		"custom_field.name,custom_field.resource_subtype,custom_field.enum_options.name,custom_field.enum_options.enabled")
	if err != nil {
		return nil, err
	}
	fields := make([]CustomField, len(settings))
	for i, s := range settings {
		fields[i] = s.CustomField.CustomField
		fields[i].Type = s.CustomField.ResourceSubtype
		if fields[i].EnumOptions == nil {
			fields[i].EnumOptions = []EnumOption{}
		}
	}
	return fields, nil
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

func (c *Client) tasks(ctx context.Context, projectGID string) ([]Task, error) {
	raw, err := list[struct {
		Ref
		Notes           string `json:"notes"`
		Completed       bool   `json:"completed"`
		DueOn           string `json:"due_on"`
		ResourceSubtype string `json:"resource_subtype"`
		Dependencies    []Ref  `json:"dependencies"`
		Memberships     []struct {
			Project Ref `json:"project"`
			Section Ref `json:"section"`
		} `json:"memberships"`
		CustomFields []struct {
			GID             string   `json:"gid"`
			TextValue       string   `json:"text_value"`
			NumberValue     *float64 `json:"number_value"`
			EnumValue       *Ref     `json:"enum_value"`
			MultiEnumValues []Ref    `json:"multi_enum_values"`
		} `json:"custom_fields"`
	}](ctx, c, "/projects/"+projectGID+"/tasks", taskFields)
	if err != nil {
		return nil, err
	}
	tasks := make([]Task, len(raw))
	for i, r := range raw {
		t := Task{
			GID: r.GID, Name: r.Name, Notes: r.Notes, Completed: r.Completed, DueOn: r.DueOn,
			ResourceSubtype: r.ResourceSubtype, CustomFields: map[string]Value{},
		}
		for _, d := range r.Dependencies {
			t.DependencyGIDs = append(t.DependencyGIDs, d.GID)
		}
		for _, m := range r.Memberships {
			if m.Project.GID == projectGID {
				t.SectionGID = m.Section.GID
			}
		}
		for _, f := range r.CustomFields {
			v := Value{Text: f.TextValue, Number: f.NumberValue}
			if f.EnumValue != nil {
				v.OptionGIDs = []string{f.EnumValue.GID}
			}
			for _, o := range f.MultiEnumValues {
				v.OptionGIDs = append(v.OptionGIDs, o.GID)
			}
			if v.Text != "" || v.Number != nil || v.OptionGIDs != nil {
				t.CustomFields[f.GID] = v
			}
		}
		tasks[i] = t
	}
	return tasks, nil
}

// list reads every page of a collection.
func list[T any](ctx context.Context, c *Client, path, fields string) ([]T, error) {
	query := url.Values{"limit": {"100"}, "opt_fields": {fields}}
	all := []T{}
	for {
		var page struct {
			Data     []T `json:"data"`
			NextPage *struct {
				Offset string `json:"offset"`
			} `json:"next_page"`
		}
		if err := c.do(ctx, http.MethodGet, path+"?"+query.Encode(), nil, &page); err != nil {
			return nil, err
		}
		if page.Data == nil { // not the same as an empty list
			return nil, fmt.Errorf("asana: GET %s: response has no data", path)
		}
		all = append(all, page.Data...)
		if page.NextPage == nil {
			return all, nil
		}
		query.Set("offset", page.NextPage.Offset)
	}
}
