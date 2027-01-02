package sync

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/C360Studio/gh-asana-sync/internal/asana"
	"github.com/C360Studio/gh-asana-sync/internal/config"
	"github.com/C360Studio/gh-asana-sync/internal/github"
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
// snap is the project before the changes, which may be planned or made. Tasks
// that Plan would not take for the repository's are left out.
func Count(cfg *config.Config, state *github.RepoState, snap *asana.Snapshot, changes []Mutation) (gates, issues Counts) {
	p := &planner{cfg: cfg, state: state, tasks: map[string]*asana.Task{}, gates: map[int]gate{}, foreignGates: map[string]bool{}}
	p.index(snap.Tasks)
	changed := map[string]bool{}
	for _, m := range changes {
		if m.Op != CreateTask {
			changed[m.ID] = true
		} else if key, _ := m.Fields.CustomFields[cfg.Mappings.CorrelationFieldGID].(string); strings.Contains(key, "#milestone:") {
			gates.Created++
		} else {
			issues.Created++
		}
	}
	count := func(c *Counts, key func(int) string) {
		for _, n := range p.taskNumbers(key) {
			if changed[p.tasks[key(n)].GID] {
				c.Updated++
			} else {
				c.Unchanged++
			}
		}
	}
	count(&gates, p.milestoneKey)
	count(&issues, p.issueKey)
	return gates, issues
}
