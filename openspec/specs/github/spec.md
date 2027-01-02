# github Specification

## Purpose

Defines how the tool reads a repository's milestones, issues and releases, from a GitHub Actions event or from the REST API.
## Requirements
### Requirement: Webhook event parsing

The parser SHALL turn a GitHub Actions event name and payload into the repository's full name, the action and the milestone, issue or release concerned. It SHALL handle `milestone` (`created`, `edited`, `closed`, `opened`, `deleted`), `issues` (`opened`, `edited`, `closed`, `reopened`, `labeled`, `unlabeled`, `milestoned`, `demilestoned`) and `release` (`published`).

#### Scenario: Issue leaves a milestone
- **WHEN** an `issues` event has action `demilestoned`
- **THEN** the result's issue has no milestone, and the result's milestone is the one removed

### Requirement: Unhandled events and damaged payloads

The parser SHALL report any other event or action as not handled, without an error. A handled event whose payload is not valid JSON, or lacks the repository name, the item's number or the release's tag, SHALL be an error.

#### Scenario: Action outside the list
- **WHEN** an `issues` event has action `pinned`
- **THEN** it is reported as not handled, with no error

#### Scenario: Damaged payload
- **WHEN** an `issues` event with action `opened` has no `issue`
- **THEN** parsing fails

### Requirement: Normalized GitHub state

Events and API replies SHALL give the same types. A milestone's due date SHALL be the UTC date of `due_on` as `YYYY-MM-DD`, or empty when there is none. Label names SHALL be kept as GitHub gives them.

#### Scenario: Due date
- **WHEN** a milestone has `due_on` `2019-05-23T07:00:00Z`
- **THEN** its due date is `2019-05-23`

### Requirement: Complete repository snapshot

The client SHALL read every page of a repository's open and closed milestones, open and closed issues, and releases. It SHALL leave out pull requests and draft releases, mark pre-releases, and use the repository name GitHub returns. When any request fails it SHALL return an error and no snapshot.

#### Scenario: Pull requests among issues
- **WHEN** the issue list holds issues and pull requests over several pages
- **THEN** the snapshot holds every issue and no pull request

#### Scenario: Later page fails
- **WHEN** the second page of issues answers with a server error
- **THEN** the client returns an error and no snapshot

#### Scenario: Name in another case
- **WHEN** the snapshot is requested for `octocat/hello-world` and GitHub names it `octocat/Hello-World`
- **THEN** the snapshot's repository is `octocat/Hello-World`

### Requirement: Current milestone counts

The client SHALL read one milestone's current open and closed counts as GitHub reports them, pull requests included. A milestone that does not exist SHALL give an error the caller can tell from other failures.

#### Scenario: Counts after an issue closes
- **WHEN** an event's milestone says 1 open and 0 closed, and GitHub now reports 0 open and 1 closed
- **THEN** the client returns 0 open and 1 closed

#### Scenario: Milestone deleted
- **WHEN** GitHub answers 404 for the milestone
- **THEN** the error is identifiable as not found

### Requirement: Safe API requests

The client SHALL send the token only to the configured API address, SHALL limit how long a request may take and SHALL stop when its context is cancelled. A rate-limit error SHALL say when to try again if GitHub says so.

#### Scenario: Next page on another host
- **WHEN** a reply's next-page link points to another host
- **THEN** the client returns an error and sends nothing to that host

#### Scenario: Rate limit reached
- **WHEN** GitHub answers 403 with no requests remaining and a reset time
- **THEN** the error includes the reset time

### Requirement: Permanent repository ID

Parsed events and repository snapshots SHALL carry GitHub's numeric repository ID, which does not change when the repository is renamed or transferred. A handled event or a repository reply without one SHALL be an error.

#### Scenario: Event without a repository ID
- **WHEN** a handled event's payload names the repository but gives no ID
- **THEN** parsing fails

#### Scenario: Snapshot ID
- **WHEN** GitHub's reply for the repository has ID 42
- **THEN** the snapshot's repository ID is 42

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

