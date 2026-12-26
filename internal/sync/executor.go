package sync

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/C360Studio/gh-asana-sync/internal/asana"
)

// Execute makes the changes of a plan in order and returns those it made, with
// GIDs in place of placeholders. It stops at the first failure, except when Asana
// rejects a link: nothing depends on one, and the cause can last until a person
// acts, so the other links must not wait for it.
func Execute(ctx context.Context, c *asana.Client, projectGID string, plan []Mutation) (done []Mutation, err error) {
	made := map[string]string{} // placeholder -> GID
	var rejected []error
	for _, m := range plan {
		m, err := execute(ctx, c, projectGID, m, made)
		if err == nil {
			done = append(done, m)
			continue
		}
		rejected = append(rejected, fmt.Errorf("%s %q: %w", m.Op, m.Name, err))
		link := m.Op == AddDependencies || m.Op == RemoveDependencies
		if !link || !errors.Is(err, asana.ErrRejected) {
			break
		}
	}
	return done, errors.Join(rejected...)
}

// execute makes one change and returns it with GIDs. It adds what it creates to
// made.
func execute(ctx context.Context, c *asana.Client, projectGID string, m Mutation, made map[string]string) (Mutation, error) {
	var unknown error
	resolve := func(id string) string {
		if !strings.HasPrefix(id, "new:") {
			return id
		}
		if made[id] == "" {
			unknown = fmt.Errorf("the plan uses %q before creating it", id)
		}
		return made[id]
	}
	placeholder := m.ID
	if m.Op != CreateSection && m.Op != CreateTask {
		m.ID = resolve(m.ID)
	}
	m.Section = resolve(m.Section)
	m.Dependencies = slices.Clone(m.Dependencies)
	for i, d := range m.Dependencies {
		m.Dependencies[i] = resolve(d)
	}
	if unknown != nil {
		return m, unknown
	}

	var err error
	switch m.Op {
	case CreateSection:
		m.ID, err = c.CreateSection(ctx, projectGID, m.Name)
		made[placeholder] = m.ID
	case RenameSection:
		err = c.RenameSection(ctx, m.ID, m.Name)
	case CreateTask:
		m.ID, err = c.CreateTask(ctx, projectGID, m.Section, *m.Fields)
		made[placeholder] = m.ID
	case UpdateTask:
		err = c.UpdateTask(ctx, m.ID, *m.Fields)
	case MoveTask:
		err = c.MoveTask(ctx, m.ID, m.Section)
	case RemoveDependencies:
		err = c.RemoveDependencies(ctx, m.ID, m.Dependencies)
	case AddDependencies:
		err = c.AddDependencies(ctx, m.ID, m.Dependencies)
	default:
		err = errors.New("unknown operation")
	}
	return m, err
}

// Counts says what became of one kind of task. Each task is counted once.
type Counts struct{ Created, Updated, Unchanged int }

// Count sorts a repository's gates and issue tasks by what changes did to them.
// snap is the project before the changes, which may be planned or made.
func Count(correlationFieldGID string, repoID int64, snap *asana.Snapshot, changes []Mutation) (gates, issues Counts) {
	const created, updated, unchanged = 1, 2, 3
	state := map[string]int{}   // by correlation key
	keys := map[string]string{} // task ID -> correlation key
	for _, t := range snap.Tasks {
		if key := t.CustomFields[correlationFieldGID].Text; key != "" {
			keys[t.GID] = key
			state[key] = unchanged
		}
	}
	for _, m := range changes {
		if m.Op == CreateTask {
			key, _ := m.Fields.CustomFields[correlationFieldGID].(string)
			keys[m.ID] = key
			state[key] = created
		} else if key := keys[m.ID]; key != "" && state[key] != created {
			state[key] = updated
		}
	}
	for key, s := range state {
		var c *Counts
		if strings.HasPrefix(key, fmt.Sprintf("%d#milestone:", repoID)) {
			c = &gates
		} else if strings.HasPrefix(key, fmt.Sprintf("%d#issue:", repoID)) {
			c = &issues
		} else {
			continue
		}
		switch s {
		case created:
			c.Created++
		case updated:
			c.Updated++
		case unchanged:
			c.Unchanged++
		}
	}
	return gates, issues
}
