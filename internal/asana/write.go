package asana

import (
	"context"
	"net/http"
)

// TaskFields are the fields to write on a task. Nil ones are not sent, so
// Asana keeps what people entered there.
type TaskFields struct {
	Name            *string `json:"name,omitempty"`
	Notes           *string `json:"notes,omitempty"`
	Completed       *bool   `json:"completed,omitempty"`
	DueOn           *string `json:"due_on,omitempty"`           // YYYY-MM-DD; empty clears the date
	ResourceSubtype *string `json:"resource_subtype,omitempty"` // default_task or milestone
	// CustomFields is keyed by field GID. A value is a string for text, a
	// number, an option GID for enum, a list of them for multi_enum, or nil to
	// clear the field.
	CustomFields map[string]any `json:"custom_fields,omitempty"`
}

func (f TaskFields) data() map[string]any {
	data := map[string]any{}
	if f.Name != nil {
		data["name"] = *f.Name
	}
	if f.Notes != nil {
		data["notes"] = *f.Notes
	}
	if f.Completed != nil {
		data["completed"] = *f.Completed
	}
	if f.DueOn != nil {
		data["due_on"] = *f.DueOn
		if *f.DueOn == "" {
			data["due_on"] = nil
		}
	}
	if f.ResourceSubtype != nil {
		data["resource_subtype"] = *f.ResourceSubtype
	}
	if len(f.CustomFields) > 0 {
		data["custom_fields"] = f.CustomFields
	}
	return data
}

// CreateSection adds a section at the end of a project and returns its GID.
func (c *Client) CreateSection(ctx context.Context, projectGID, name string) (string, error) {
	return c.create(ctx, "/projects/"+projectGID+"/sections", map[string]any{"name": name})
}

// RenameSection changes the name of a section.
func (c *Client) RenameSection(ctx context.Context, sectionGID, name string) error {
	return c.do(ctx, http.MethodPut, "/sections/"+sectionGID, map[string]any{"name": name}, nil)
}

// CreateTask creates a task in a project and returns its GID. An empty
// sectionGID leaves the section to Asana. Set the correlation field here, not in
// a later update: a task created without it is one no later run can find.
func (c *Client) CreateTask(ctx context.Context, projectGID, sectionGID string, f TaskFields) (string, error) {
	data := f.data()
	data["projects"] = []string{projectGID}
	if sectionGID != "" {
		data["memberships"] = []map[string]string{{"project": projectGID, "section": sectionGID}}
	}
	return c.create(ctx, "/tasks", data)
}

// UpdateTask writes only the fields that are set.
func (c *Client) UpdateTask(ctx context.Context, taskGID string, f TaskFields) error {
	return c.do(ctx, http.MethodPut, "/tasks/"+taskGID, f.data(), nil)
}

// MoveTask puts a task in a section, and out of the project's other sections.
func (c *Client) MoveTask(ctx context.Context, taskGID, sectionGID string) error {
	return c.do(ctx, http.MethodPost, "/sections/"+sectionGID+"/addTask", map[string]any{"task": taskGID}, nil)
}

// AddDependencies makes a task depend on others; existing links are kept. Asana
// allows a task 30 dependencies and dependents combined.
func (c *Client) AddDependencies(ctx context.Context, taskGID string, dependencyGIDs []string) error {
	return c.do(ctx, http.MethodPost, "/tasks/"+taskGID+"/addDependencies", map[string]any{"dependencies": dependencyGIDs}, nil)
}

// RemoveDependencies unlinks a task from tasks it depends on.
func (c *Client) RemoveDependencies(ctx context.Context, taskGID string, dependencyGIDs []string) error {
	return c.do(ctx, http.MethodPost, "/tasks/"+taskGID+"/removeDependencies", map[string]any{"dependencies": dependencyGIDs}, nil)
}
