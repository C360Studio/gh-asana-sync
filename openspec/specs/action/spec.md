# action Specification

## Purpose

Defines the GitHub Action: which program it runs and how, what it does with its inputs and tokens, and what its setup guide must show.
## Requirements
### Requirement: Sync mode

The action SHALL run `event` or `reconcile` as `mode` says. With `auto`, the default, it SHALL run `event` for `issues`, `milestone` and `release` events and `reconcile` for every other event. It SHALL pass on `config`, which defaults to `.github/asana-sync.yaml`, and SHALL fail when the sync fails.

#### Scenario: Issue event
- **WHEN** `mode` is `auto` and the event is `issues`
- **THEN** the action runs `event`

#### Scenario: Schedule
- **WHEN** `mode` is `auto` and the event is `schedule`
- **THEN** the action runs `reconcile`

### Requirement: Input checks

The action SHALL fail before it runs the program when `mode` is not `auto`, `event` or `reconcile`, when `dry_run` is not `true` or `false`, or when `version` is not empty, `latest` or a version tag as the release capability defines it. It SHALL NOT execute text from an input.

#### Scenario: Mistyped preview
- **WHEN** `dry_run` is `yes`
- **THEN** the action fails and the program does not run

#### Scenario: Preview
- **WHEN** `dry_run` is `true`
- **THEN** the program runs with `--dry-run`

### Requirement: Program version

Without `version`, the action SHALL use the release named by its own ref when that is a version tag, and SHALL otherwise build the program from its own source. With `version`, it SHALL use that release, or the newest one for `latest`.

#### Scenario: Action used at a tag
- **WHEN** the action is used at `v0.1.0` without `version`
- **THEN** it downloads the program of release `v0.1.0`

#### Scenario: Build metadata
- **WHEN** the action is used at `v1.2.3+build.1`, or `version` is `v1.2.3+build.1`
- **THEN** it downloads the program of release `v1.2.3+build.1` and builds nothing

#### Scenario: Action used at a commit
- **WHEN** the action is used at a commit SHA without `version`
- **THEN** it builds the program from that commit

### Requirement: Checked download

The action SHALL run a downloaded program only if its SHA-256 checksum is the one in the release's checksum file. When the release, the program for the runner's system or the checksum is missing or wrong, it SHALL fail and SHALL NOT use another version.

#### Scenario: Damaged download
- **WHEN** the program's checksum differs from the release's
- **THEN** the action fails and the program does not run

#### Scenario: Missing release
- **WHEN** the named release does not exist
- **THEN** the action fails and builds nothing

### Requirement: Tokens of the action

The action SHALL give the program the job's GitHub token, and SHALL take the Asana token only from `ASANA_PAT` in the step's environment.

#### Scenario: Only the Asana token is passed
- **WHEN** a workflow sets only `ASANA_PAT`
- **THEN** the program also gets the job's `GITHUB_TOKEN`

### Requirement: Example workflow

The setup guide's workflow SHALL run one sync at a time per repository and Asana project, with waiting runs queued and not replaced. It SHALL start on the events that `event` handles, daily, and by hand with a preview as the default. It SHALL read the config from the default branch.

#### Scenario: Two issues change at once
- **WHEN** a run is in progress and two more start
- **THEN** both wait and then run

### Requirement: Setup guide warning

Until a run against live Asana is on record, the setup guide SHALL say before its first step that there has been none, and SHALL advise a preview and then a first sync into a project that is easy to clean up.

#### Scenario: First-time reader
- **WHEN** someone follows the guide from the top
- **THEN** they read the warning before they create a token

### Requirement: Setup guide says what is overwritten

Before its first step, the setup guide SHALL say that the sync removes links that people make between synced issues and milestones, and that it replaces or clears an option that people pick in a single-choice label field.

#### Scenario: Reader who edits the project by hand
- **WHEN** someone follows the guide from the top
- **THEN** they read what the sync overwrites before they create a field

### Requirement: Setup guide steps

The setup guide's commands SHALL work in a repository without a `.github` directory and SHALL make a downloaded program runnable. The guide SHALL say which settings switch the sync on, that the config and the workflow belong on the default branch, and that a release completes a milestone by its tag and not by its name.

#### Scenario: New repository
- **WHEN** the guide's command that writes the config runs in an empty directory
- **THEN** the config is written to `.github/asana-sync.yaml`

