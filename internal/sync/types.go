// Package sync decides which changes bring an Asana project in step with a
// GitHub repository.
package sync

import "github.com/C360Studio/gh-asana-sync/internal/asana"

// Op is the kind of a Mutation.
type Op string

// The operations, in the order a plan holds them.
const (
	CreateSection      Op = "create_section"
	RenameSection      Op = "rename_section"
	CreateTask         Op = "create_task"
	UpdateTask         Op = "update_task"
	MoveTask           Op = "move_task"
	RemoveDependencies Op = "remove_dependencies"
	AddDependencies    Op = "add_dependencies"
)

// Mutation is one change to an Asana project. ID, Section and Dependencies hold
// GIDs, or placeholders starting with "new:" for what the plan itself creates.
// A create's ID is its placeholder; later mutations need the GID it returned.
type Mutation struct {
	Op           Op                `json:"op"`
	ID           string            `json:"id"`                // the section or task to change
	Name         string            `json:"name"`              // its name after the change
	Section      string            `json:"section,omitempty"` // for create_task, empty leaves it to Asana
	Fields       *asana.TaskFields `json:"fields,omitempty"`
	Dependencies []string          `json:"dependencies,omitempty"`
}
