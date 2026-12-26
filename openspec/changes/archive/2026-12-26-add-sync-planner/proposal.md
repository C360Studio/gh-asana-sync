# Plan the Asana changes for a repository

Approved-by: Coby Leuschke (2026-12-26) sha256:06f710c73a19

## Decisions you are making by approving

Approving accepts the recommended option of each decision unless you name another.

The first three are new. They answer review round 1; the rest are as you approved them on 2026-12-26.

- **New: a "No milestone" section is added when one is needed.** If every section belongs to a milestone, an issue without a milestone has nowhere to go and would stay in, or land in, a milestone's section. The tool then adds one section and uses it. If any other section exists, nothing is added.
- **New: an issue whose task has no links left does not block its gate, and the run says so.** Asana's limit of 30 also applies to the issue's own task, so people can use it up. Everything else still syncs, another issue takes the free place, and the run prints a warning naming the task. The same warning appears when a gate has no room at all.
- **New: two settings that write to the same field stop the run.** One would silently overwrite the other. Label settings may still share a field that takes several choices.
- **A milestone's gate is blocked by at most 20 open issues at once.** Asana allows 30 links per task. Closed issues are unlinked and waiting ones take their place at the next full sync, so with regular full syncs the gate stays blocked until the last issue closes. The spare 10 are for links people add.
- **Tasks are tied to the repository's permanent number, not its name.** Renaming or moving a repository then changes nothing in Asana. The column that ties them together becomes less readable, and issues #1 and #4 asked for the name. Changing this after the first release would mean converting every task.
- **Progress suits the field you chose.** A percentage field gets 0.25 and a plain number field gets 25; both read as 25.
- **Issues and milestones already closed when first seen are not added.** Starting on an old repository does not fill Asana with finished work. Ones that are already there are kept up to date.
- **An issue that stops matching your filters keeps its task but no longer blocks the gate.** The task still follows the issue. If the issue has a label you exclude, the task is marked complete instead.
- **Deleted or moved issues, and deleted milestones, are marked complete, never deleted.** This happens only in a full sync.
- **A release finishes a milestone when its tag is the milestone's title.** Capitals and a leading "v" do not matter. Pre-releases do not count. Releases get no task of their own.
- **GitHub wins over edits in Asana, but only for what the tool writes.** A task renamed, completed or moved out of its milestone's section by hand is put back. Options people chose that your label settings do not mention stay.
- **Sections follow milestones.** Renaming a milestone renames its section, unless another repository uses that section too. An issue that leaves its milestone goes to the first section that belongs to no milestone. Milestones with the same title in two repositories share a section.
- **A run for a single event never reopens a gate if releases are synced,** because it cannot see whether a release finished it. The next full sync does.
- **Wrong field settings stop the run before anything is written.** One error lists every configured field or option that the project lacks or that has the wrong type.

## Why

Issue #4. The commands in #5 need one place that decides what to change in Asana, and that decides "nothing" when Asana already matches.

## What changes

- `internal/sync`: a function from settings, GitHub state and an Asana snapshot to an ordered list of changes. It makes no requests.
- Small additions outside the issue's listed files: the repository number in `internal/github`; a number field's format, and JSON names for planned fields, in `internal/asana`.
- No new dependency. Nothing a user runs changes until #5.

## Not in this change

- Making the changes, the commands and the run summary (#5).
- Deleting anything in Asana.
- Version tags without a GitHub release, as approved with #3.

## Track

`design`: it adds spec requirements and touches three capabilities.
