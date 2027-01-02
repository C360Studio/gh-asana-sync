# github

## ADDED Requirements

### Requirement: Incomplete items

An item that lacks a field the sync uses SHALL be an error that names the field, in an event and in an API reply, and SHALL NOT be read as an empty value. These fields are an issue's title, state, labels, milestone and URL; a milestone's title, state, due date, open and closed counts and URL; and a release's tag, draft flag and pre-release flag. A state other than `open` or `closed`, and a label without a name, SHALL be errors too.

#### Scenario: Issue event with only a number
- **WHEN** an `issues` event with action `edited` has an issue with a number and nothing else
- **THEN** parsing fails

#### Scenario: Labels left out
- **WHEN** an issue has every field but `labels`
- **THEN** reading it fails, and with `"labels": []` it succeeds with no labels

#### Scenario: Milestone without a title in a list
- **WHEN** one milestone in GitHub's list has no title
- **THEN** the client returns an error and no snapshot

#### Scenario: Release without its pre-release flag
- **WHEN** a release in GitHub's list does not say whether it is a pre-release
- **THEN** the client returns an error and no snapshot

### Requirement: Complete items without a value

An issue with an empty label list or a `null` milestone, and a milestone whose due date is `null`, SHALL be accepted as having none. A pull request, and a milestone that an issue or an `issues` event refers to, SHALL need only its number.

#### Scenario: Issue with nothing set
- **WHEN** an issue has `"labels": []` and `"milestone": null`
- **THEN** it is read as an issue without labels and without a milestone

#### Scenario: Pull request event
- **WHEN** a pull request leaves a milestone and the event gives only the two numbers
- **THEN** the result has the milestone and no issue
