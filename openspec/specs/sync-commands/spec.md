# sync-commands Specification

## Purpose

Defines the commands that sync a GitHub repository into an Asana project: what one run changes, what it reports, and how it fails.
## Requirements
### Requirement: Changes are made in one pass

The executor SHALL make planned changes one at a time in their order, and SHALL replace each placeholder with the GID that Asana returned for it. It SHALL NOT send a placeholder to Asana.

#### Scenario: First sync
- **WHEN** a plan creates a section, a gate, an issue task and the link between them
- **THEN** one run makes all four, using the returned GIDs

### Requirement: Failed changes

The executor SHALL stop at the first change that fails and return the changes already made. When Asana rejects a dependency change, it SHALL still make the remaining dependency changes, and SHALL then return the error.

#### Scenario: Task creation fails
- **WHEN** the second of three task creations fails
- **THEN** the third is not sent, and the first is reported as made

#### Scenario: Rejected link
- **WHEN** Asana rejects the link of the first of two gates
- **THEN** the second gate is linked and the run fails with the first gate's error

#### Scenario: Outage while linking
- **WHEN** Asana answers a link change with a server fault until the client gives up
- **THEN** no further change is sent

### Requirement: Reconcile command

`gh-asana-sync reconcile` SHALL sync one whole repository: the one named by `--repo`, or without it the one whose ID is in `GITHUB_REPOSITORY_ID`, or when that is not set either the one named by `GITHUB_REPOSITORY`. A `GITHUB_REPOSITORY_ID` that it needs and that is not a positive whole number SHALL be misuse. A second run with nothing changed on GitHub or in Asana SHALL send no write request.

#### Scenario: Second run
- **WHEN** `reconcile` runs twice
- **THEN** the second run only reads, and exits 0

#### Scenario: No repository
- **WHEN** neither `--repo`, `GITHUB_REPOSITORY_ID` nor `GITHUB_REPOSITORY` is set
- **THEN** it exits 2 and sends no request

#### Scenario: Name taken by another repository
- **WHEN** `GITHUB_REPOSITORY_ID` is 42 and the name in `GITHUB_REPOSITORY` now belongs to repository 99
- **THEN** it syncs repository 42, and nothing of repository 99 reaches Asana

#### Scenario: Another repository on purpose
- **WHEN** `--repo` names a repository and `GITHUB_REPOSITORY_ID` is the ID of another one
- **THEN** it syncs the repository that `--repo` names

### Requirement: Event command

`gh-asana-sync event` SHALL sync what the event in `GITHUB_EVENT_NAME` and `GITHUB_EVENT_PATH` concerns: its issue as the event gives it, and its milestone as GitHub gives it now. It SHALL conclude nothing from what the event does not show. An event that is not handled SHALL exit 0 without a request.

#### Scenario: Issue event
- **WHEN** an issue in a milestone is closed
- **THEN** its task is completed and unlinked, the gate's progress is updated, and no other issue's task changes

#### Scenario: Unhandled event
- **WHEN** the event is `issues` with action `pinned`
- **THEN** it exits 0 without a request

### Requirement: Events that need a full sync

A release event, and an event whose milestone GitHub cannot find, SHALL sync the whole repository. A `milestone` event with action `deleted` SHALL complete the milestone's gate without asking GitHub for the milestone.

#### Scenario: Release
- **WHEN** release `v1.2.0` is published and milestone `v1.2.0` is open
- **THEN** its gate is completed

#### Scenario: Token without access
- **WHEN** GitHub answers every request with 404
- **THEN** the run fails and nothing in Asana changes

#### Scenario: Milestone deleted
- **WHEN** a `milestone` event has action `deleted`
- **THEN** the gate is completed, and GitHub is not asked for the milestone

### Requirement: Dry run

With `--dry-run`, a command SHALL read GitHub and Asana, report the planned changes and send no write request.

#### Scenario: Preview of a first sync
- **WHEN** `reconcile --dry-run` runs on an empty project
- **THEN** it lists the changes, says that nothing was written, and Asana receives only reads

### Requirement: Command output

A command SHALL print one line for each change, with names quoted, or with `--json` one object with `dry_run`, `changes`, `warnings` and `errors`. After a failed change it SHALL still print the changes made. Warnings and errors SHALL go to standard error as well. It SHALL exit 0 on success, warnings included, 1 on failure and 2 for misuse. A failure before there is a plan SHALL print nothing to standard output.

#### Scenario: Failure halfway
- **WHEN** `reconcile --json` makes one change and the next one fails
- **THEN** it exits 1 and the object lists the one change and the error

#### Scenario: Warning
- **WHEN** the plan has a warning
- **THEN** it is printed and the run exits 0

### Requirement: Step summary

When `GITHUB_STEP_SUMMARY` is set and there is a plan, a command SHALL append a table of created, updated and unchanged milestones and issue tasks, each task counted once, followed by warnings and errors in a form that cannot add Markdown. A dry run SHALL be marked as one. Failing to write the summary SHALL be a warning.

#### Scenario: Second run
- **WHEN** a run finds one gate and two issue tasks in step
- **THEN** the table shows 1 and 2 as unchanged and 0 elsewhere

#### Scenario: Summary cannot be written
- **WHEN** the summary's path is a directory
- **THEN** the sync is done, a warning is printed, and the run exits 0

### Requirement: The Asana token stays secret

The commands SHALL read the Asana token only from `ASANA_PAT`, SHALL send it only to Asana, and SHALL replace it in everything they print and in the step summary. Without it they SHALL exit 1 before any request.

#### Scenario: Token in a title
- **WHEN** an issue's title contains the token
- **THEN** neither the output nor the summary contains it

