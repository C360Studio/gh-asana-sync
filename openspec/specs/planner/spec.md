# planner Specification

## Purpose

Defines which changes bring an Asana project in step with a GitHub repository: what gets a task, what blocks what, and what is left alone.
## Requirements
### Requirement: Deterministic plan without requests

The planner SHALL turn a config, a GitHub state and an Asana snapshot into an ordered list of changes, without network access. The same input SHALL give the same list. A change SHALL refer to something the plan creates only after the change that creates it. The list SHALL serialize to JSON.

#### Scenario: First sync
- **WHEN** an open milestone has an open issue and the project is empty
- **THEN** the plan creates the section, the gate in it, the issue's task in it, and then the link that makes the issue block the gate

### Requirement: Nothing to do when in step

Applying a plan and planning again from the result with the same GitHub state SHALL give an empty list.

#### Scenario: Second run
- **WHEN** the first plan has been applied and GitHub has not changed
- **THEN** the second plan is empty

### Requirement: Permanent task identity

The planner SHALL find tasks only by the correlation field, holding `<repository id>#milestone:<number>` or `<repository id>#issue:<number>`, and SHALL set it when creating a task. When several tasks hold one key it SHALL use the one with the lowest GID.

#### Scenario: Renamed repository
- **WHEN** a repository is renamed and synced again
- **THEN** no task is created, and gate names show the new name

### Requirement: Milestone gates

With `sync_milestones` on, each milestone SHALL have an Asana milestone named `[Gate] <repository name>: <title>` in a section named after the title, with its due date, progress, repository option and URL. Progress SHALL be the rounded percentage of closed items, 0 when there are none, written as a fraction to a field with format `percentage`. A milestone that is closed and has no gate SHALL NOT get one.

#### Scenario: Percentage field
- **WHEN** 1 of 4 items is closed and the progress field has format `percentage`
- **THEN** the plan writes 0.25

#### Scenario: Plain number field
- **WHEN** 1 of 4 items is closed and the progress field has format `none`
- **THEN** the plan writes 25

#### Scenario: Renamed milestone
- **WHEN** a milestone's title changes and its section holds no other gate
- **THEN** the plan renames the section and the gate

### Requirement: Gate completion

A gate SHALL be complete when its milestone is closed or, with `sync_releases` on, when a release that is not a pre-release has a tag equal to the title, ignoring case and one leading `v`. With `sync_releases` on, a plan from an incomplete state SHALL NOT reopen a gate.

#### Scenario: Matching release
- **WHEN** milestone `v1.2.0` is open and release `1.2.0` is published
- **THEN** its gate is completed

#### Scenario: Pre-release
- **WHEN** the only matching release is a pre-release
- **THEN** its gate stays open

### Requirement: Issue tasks

With an issue filter present, each open issue that passes it SHALL have a task with its title, URL, repository option, status and mapped label options, in its milestone's section. A closed issue without a task SHALL NOT get one. A task that exists SHALL keep following its issue. Labels SHALL compare without regard to case. Without a filter, issue tasks SHALL be left alone.

#### Scenario: Label removed
- **WHEN** an issue loses the only label mapped to its task's option
- **THEN** the plan clears that option

#### Scenario: No issue filter
- **WHEN** the config has no `filters.issues`
- **THEN** the plan holds no change to an issue task

### Requirement: Blocking links within Asana's limit

Open issues that pass the filter SHALL block their milestone's gate, at most 20 at a time and never more than 30 dependencies in all, preferring links that exist and then the lowest numbers. A plan from an incomplete state SHALL NOT remove a link only because there are more than 20. The link of an issue known to be closed, no longer passing the filter or no longer in the milestone SHALL be removed.

#### Scenario: Large milestone
- **WHEN** a milestone has 45 open issues
- **THEN** 45 tasks are created and 20 of them block the gate

#### Scenario: Linked issue closes
- **WHEN** one of those 20 closes and a full sync runs
- **THEN** its link is removed and another open issue's is added

### Requirement: Links at both ends

The planner SHALL count a task's dependencies and the project tasks that depend on it, after the links it removes, and SHALL NOT add a link to a task that has 30. When this keeps an open issue from blocking its gate while the gate has fewer than 20 issue links, or leaves the gate no room, it SHALL return a warning naming the task, and SHALL still plan everything else.

#### Scenario: Issue task without a free link
- **WHEN** an issue's task already has 30 dependencies and the issue joins a milestone
- **THEN** the plan moves the task and adds no link to it, and a warning names it

#### Scenario: One link left
- **WHEN** the task has 29 dependencies instead
- **THEN** the plan links it, with no warning

### Requirement: Issues that leave

An issue that no longer passes the filter SHALL stop blocking its gate, and its task SHALL be completed only if the issue has an excluded label. An issue without a milestone, or in a full sync one whose milestone has no gate, SHALL be moved out of a gate's section to the first section that holds no gate. When a moved or new task needs such a section and there is none, the plan SHALL create one named `No milestone`. Nothing SHALL be deleted.

#### Scenario: Demilestoned
- **WHEN** a synced issue leaves its milestone
- **THEN** the plan removes its link and moves its task to the first section without a gate

#### Scenario: Only milestone sections
- **WHEN** a synced issue leaves its milestone and every section holds a gate
- **THEN** the plan creates the section `No milestone` and moves the task there

#### Scenario: Excluded label
- **WHEN** a synced open issue gets the label `wontfix`, which is excluded
- **THEN** the plan completes its task and removes its link

### Requirement: Items missing from GitHub

From a complete state, the planner SHALL complete and unlink the task of an issue that is absent, and complete the gate of a milestone that is absent. From an incomplete state it SHALL conclude nothing from absence.

#### Scenario: Deleted issue in a full sync
- **WHEN** a complete state lacks an issue that has an open task
- **THEN** the plan completes the task and removes its link

#### Scenario: Event for another issue
- **WHEN** an incomplete state holds only issue 2 and issue 1 has a task
- **THEN** the plan does not change issue 1's task

#### Scenario: Pull request event
- **WHEN** an incomplete state holds a milestone and no issue
- **THEN** the plan changes at most that milestone's section and gate

### Requirement: Field settings are checked first

The planner SHALL return one error and no plan when a configured field is not on the project or has the wrong type, or a configured option does not exist or is disabled, or when two settings name the same field. Only `label_fields` entries MAY share a field, if it is a `multi_enum`; their options SHALL be combined. The error SHALL name each one.

#### Scenario: Two wrong settings
- **WHEN** the status field is not on the project and the progress field is a text field
- **THEN** the error names both and there is no plan

#### Scenario: URL in the correlation field
- **WHEN** the URL field and the correlation field are the same
- **THEN** the error names both settings and there is no plan

### Requirement: Options chosen by hand

A single-choice label field SHALL hold the option of a mapped label while the issue has one, whatever was chosen before. It SHALL be emptied when it holds a mapped option and the issue has no label for it. Any other option in it SHALL be left as it is. In a field that allows several options, those that no mapping names SHALL always be left as they are.

#### Scenario: Choice made by hand in a single-choice field
- **WHEN** someone chooses an option that no mapping names, and the issue then gets a mapped label and loses it again
- **THEN** the field holds the label's option first and is empty afterwards

#### Scenario: Choice made by hand in a field with several options
- **WHEN** the same happens in a field that allows several options
- **THEN** the option chosen by hand stays throughout

### Requirement: Links made by hand

Links between the repository's own issue tasks and gates belong to the sync: they SHALL be kept or removed by the same rules, whoever made them. Every other link SHALL be kept.

#### Scenario: Issue linked by hand to another milestone
- **WHEN** someone makes the task of an issue in milestone `v1` also block the gate of `v2`
- **THEN** the next plan that covers the issue removes that link and keeps the one to the gate of `v1`

#### Scenario: Link to someone's own task
- **WHEN** someone makes a task that the sync did not create block a gate
- **THEN** no plan removes that link

