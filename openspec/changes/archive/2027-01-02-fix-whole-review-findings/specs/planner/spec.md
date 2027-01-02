# planner

## MODIFIED Requirements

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

## ADDED Requirements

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
