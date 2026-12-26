# Design: sync planner

## Context

Opened at `f727b2e`:

- `internal/sync` does not exist. Its only caller will be #5.
- `internal/github/github.go:11-16`: `RepoState` names the repository by full name only; `:51-53` reads only `full_name`. Every event fixture that has a `repository` already carries its `id`.
- `internal/github/event.go:10-21`: an `issues` event about a pull request sets a milestone and no issue. `:25` lists `milestone` `deleted`, whose payload may still say open.
- `internal/github/client.go:36-37`: `State` is complete or an error, so an absent issue is really gone.
- `internal/asana/project.go:22-28`: `CustomField` has a type but no number format; `:94` lists what is requested. `cmd/gh-asana-sync/inspect.go:20` prints this type as JSON.
- `internal/asana/project.go:53`: a task lists its dependencies, not its dependents.
- `internal/asana/write.go:8-20`: nil fields are not sent; the value's shape depends on the field's type. `:80-81` records the limit of 30.
- `internal/config/config.go:35-39,46-47`: nil `Issues` syncs none; labels compare with `strings.EqualFold`; an absent GID is nil.

Read in Asana's OpenAPI file on 2026-12-26: "A task can have at most 30 dependents and dependencies combined"; for the percentage format, "0.25 being displayed as 25%". `CustomField.format` is one of `currency`, `identifier`, `percentage`, `custom`, `duration`, `none`.

## Goals / Non-Goals

**Goals:** same input, same plan; an empty plan once applied; no write that is not needed.

**Non-Goals:** requests, retries, deleting, a task per release, new settings.

## Shape

```go
func Plan(cfg *config.Config, state *github.RepoState, complete bool, snap *asana.Snapshot) (plan []Mutation, warnings []string, err error)

type Mutation struct {
	Op           Op                // create_section, rename_section, create_task, update_task, move_task, remove_dependencies, add_dependencies
	ID, Section  string            // GID, or for what the plan creates a placeholder such as "new:<key>"
	Name         string            // section or task, for people
	Fields       *asana.TaskFields
	Dependencies []string          // GIDs or placeholders
}
```

Order: sections, gates, issue tasks, removed links, added links; by number within each. #5 replaces each placeholder with the GID its create returned. Links are removed first to stay under the limit.

`complete` is true for a full sync. When false, `state` holds only what an event named, and nothing is concluded from what is absent.

## Decisions

### 1. More issues than Asana can link
- **A (recommended):** link only open, eligible issues, at most 20, or fewer if other links leave less room (decision 12). Links already there are kept first, then the lowest numbers. A gate is blocked while anything is open, provided full syncs refill it. Cost: the gate does not list every issue; the section does. Seam: without full syncs, a milestone with over 20 open issues can look unblocked too early. #6 should show a schedule.
- B: A, but fill all 30. One dependent added by a person, which the snapshot does not show, would make every later run fail.
- C: tasks in between, each holding up to 29 issues. All are linked, but adopters see tasks that match nothing in GitHub.
- D: as issue #4 reads. Fails past 30.

### 2. Identity across a rename
- **A (recommended):** key `<repository id>#issue:<n>` and `#milestone:<n>`. GitHub keeps the ID through renames and transfers. About ten lines in `internal/github`; an event or reply without an ID is an error. Free now, a conversion after release.
- B: keep `<owner>/<repo>`, and take over old keys when `repo_field` shows the same option. Works only for adopters who set that optional field.
- C: keep it, with a `previous_names` setting. Forgetting it duplicates every task.

### 3. Progress scale
- **A (recommended):** read `format`; write a fraction for `percentage`, 0 to 100 otherwise. It is left out of `inspect --json`.
- B: always 0 to 100. A percentage field would show 4200%.
- C: reject percentage fields. Safe, but turns away the obvious choice of field.

### 4. Absent from a complete state
- **A (recommended):** complete the task, set the closed status, unlink. Same for the gate of a deleted milestone. Nothing happens to a kind of item whose sync is switched off. Seam for #5: for a `deleted` milestone, or `ErrNotFound`, pass the milestone with `Closed` set.
- B: leave it. A deleted issue blocks its gate for good.

### 5. Issues that stop being eligible
- **A (recommended):** as issue #4 reads: unlink, and complete only if an excluded label is present. A task that exists keeps following its issue, or it would stay open for ever.
- B: complete it in every case. Simpler, but shows unfinished work as done.

### 6. Already closed at first sight
- **A (recommended):** create no task for a closed issue and no gate for a closed milestone. An open milestone with a matching release is created, completed.
- B: create all, as issue #4 can be read. Full history, at one request per item, and thousands of completed tasks for an old repository.

### 7. Which release finishes a milestone
- **A (recommended):** tag equals title, ignoring case and one leading `v`; not a pre-release; only with `sync_releases`.
- B: also compare the release's name. Names are free text, so matches would be less certain.

Seam for #5: a release event has no milestones, so it needs a full sync. With `sync_releases` on, an incomplete state never reopens a gate.

### 8. What the planner owns
- **A (recommended):** name, completion, section, link, URL, repository, status and progress; on gates also due date and type. For label fields only the mapped options: others stay. An `enum` takes the first match by label name.
- B: also clear unmapped options. Simpler, but erases people's choices.

A task without a milestone is moved only out of a gate's section. People's dependencies are never removed. Of two tasks with one key, the one with the lowest GID is used and the other left alone.

### 9. Renamed milestones
- **A (recommended):** rename the section if its name is the title in the gate's old name, no section has the new title and no other gate is in it. Otherwise use or create the section with the new title.
- B: always create. Leaves an empty section, and an event run would strand the issues in it.

### 10. Wrong field settings
- **A (recommended):** `Plan` returns one error for all configured fields and options that are missing, disabled or of the wrong type. It needs the types anyway.
- B: let Asana reject the write, after some changes are already made.

### 11. No section for issues without a milestone (review round 1, finding 3)
- **A (recommended):** when a task needs such a section and every section holds a gate, create `No milestone` and use it. It is an ordinary section: people may rename it, and it is found by position, not name. Not with `sync_milestones` off, where sections are left alone. On a full sync, an issue in a closed milestone that never got a gate is treated the same way.
- B: leave the task in the milestone's section. No new section, but the task looks as if it were still in the milestone, and new ones land there too.
- C: a setting naming the section. Exact, but one more thing every adopter must look up.

### 12. A task with no links left (review round 1, finding 5)
- **A (recommended):** count links at both ends, from the snapshot after planned removals: a task's dependencies plus the project tasks that depend on it. Skip an issue whose task has 30, link the next one, and return a warning naming it. Warn too when a gate has no room and open issues wait. Warnings repeat on every run until someone removes a link; the plan stays empty. Seam for #5: print warnings and add them to the summary; they do not fail the run.
- B: return an error and no plan. Hard to miss, but one overfull task stops the whole repository from syncing.
- C: skip without a word. The gate can look unblocked and nobody learns why.

### 13. Two settings for one field (review round 1, finding 4)
- **A (recommended):** add it to the error of decision 10, naming both settings. Allowed only for `label_fields` entries on one `multi_enum` field, whose options are combined.
- B: let the last one win. A URL written to the correlation field would be lost, as the review showed.
- C: reject it in `validate`. Earlier, but `validate` does not know a field's type, so it could not allow the shared `multi_enum`.

## Risks / Trade-offs

- Links to tasks outside the project that depend on a gate or issue task are not in the snapshot. If they use up the limit, Asana rejects the link and the run fails.
- An issue event may name a milestone the state lacks. Its gate in the snapshot is then used; without one, the section is left as it is until the milestone's own event or the next full sync.
- Nothing is checked against live Asana, including how it trims names. Titles are trimmed before comparing; #5 should confirm an empty second plan on a scratch project.

## Migration Plan

None: nothing has been released. Rollback is reverting the pull request.

## Open Questions

Decisions 11 to 13 are new since the approval of 2026-12-26. None beyond decisions 1 to 13, each of which needs the owner's ruling; the recommended answer is option A in every case.
