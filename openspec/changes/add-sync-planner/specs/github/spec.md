# github

## ADDED Requirements

### Requirement: Permanent repository ID

Parsed events and repository snapshots SHALL carry GitHub's numeric repository ID, which does not change when the repository is renamed or transferred. A handled event or a repository reply without one SHALL be an error.

#### Scenario: Event without a repository ID
- **WHEN** a handled event's payload names the repository but gives no ID
- **THEN** parsing fails

#### Scenario: Snapshot ID
- **WHEN** GitHub's reply for the repository has ID 42
- **THEN** the snapshot's repository ID is 42
