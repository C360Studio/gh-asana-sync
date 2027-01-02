# sync-commands

## MODIFIED Requirements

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
