# config Specification

## Purpose

Defines the sync config file adopting repositories write, and the command that checks it.

## Requirements

### Requirement: Strict version 1 config loading

The tool SHALL load a single-document YAML config whose `version` is `1`, and SHALL reject any other version, unknown keys, duplicate keys, an empty file and additional documents. An unknown or missing version SHALL be reported as the only error.

#### Scenario: Unquoted GIDs keep their digits
- **WHEN** a config gives `project_gid: 1200000000000001` without quotes
- **THEN** the loaded project GID is the string `1200000000000001`

#### Scenario: Unknown version
- **WHEN** a config has `version: 2` and keys that version 1 does not define
- **THEN** validation fails with one error, which names the version

#### Scenario: Mistyped key
- **WHEN** a config contains `exclude_label` instead of `exclude_labels`
- **THEN** validation fails with an error naming `exclude_label` and its line

#### Scenario: Second document
- **WHEN** a config file holds two YAML documents
- **THEN** validation fails

### Requirement: Required and complete GIDs

Validation SHALL require `asana.workspace_gid`, `asana.project_gid` and `mappings.correlation_field_gid`. Other mappings SHALL be optional and SHALL be complete when present: `repo_field` with both GIDs; `status_field` with its field, open and closed GIDs, and with `in_progress_label` and `in_progress_option_gid` both set or both absent; each `label_fields` entry with its field GID and at least one label. Every GID given SHALL consist only of ASCII digits.

#### Scenario: Minimal config
- **WHEN** a config sets only the version and the three required GIDs
- **THEN** validation passes

#### Scenario: Several problems at once
- **WHEN** a config omits `asana.project_gid` and gives `repo_field` without `option_gid`
- **THEN** validation reports both, each starting with the setting's path

#### Scenario: Half an in-progress mapping
- **WHEN** `status_field` sets `in_progress_label` without `in_progress_option_gid`
- **THEN** validation fails naming `mappings.status_field.in_progress_option_gid`

#### Scenario: Placeholder GID
- **WHEN** a GID is `<project_gid>`
- **THEN** validation fails naming that setting

### Requirement: Filters are opt-in

The loader SHALL treat omitted `sync_milestones` and `sync_releases` as false, and SHALL keep an absent or blank `filters.issues` (no issues sync) distinct from an empty mapping (issues sync without label or milestone limits).

#### Scenario: Issue filter absent
- **WHEN** a config has no `filters.issues`
- **THEN** the loaded config says issues are not synced

#### Scenario: Issue filter empty
- **WHEN** a config has `issues: {}`
- **THEN** the loaded config says issues are synced with no limits

### Requirement: Unambiguous labels

Validation SHALL compare labels without regard to case. It SHALL reject a label in both `include_labels` and `exclude_labels`, a label repeated within one `label_fields` entry, and a blank label.

#### Scenario: Overlap in different case
- **WHEN** `include_labels` holds `Bug` and `exclude_labels` holds `bug`
- **THEN** validation fails naming the label

#### Scenario: One label mapped twice
- **WHEN** a `label_fields` entry maps both `P1` and `p1`
- **THEN** validation fails naming the label

### Requirement: Validate command

`gh-asana-sync validate [--config PATH] [--json]` SHALL read `.github/asana-sync.yaml` when no path is given. It SHALL exit 0 for a valid config, 1 for an invalid or unreadable config, and 2 for command-line misuse. With `--json` it SHALL print one object to standard output with a boolean `valid` and an array of strings `errors`, empty when valid; otherwise it SHALL print one line per error.

#### Scenario: Valid config as JSON
- **WHEN** `validate --json` reads a valid config
- **THEN** it prints `{"valid":true,"errors":[]}` and exits 0

#### Scenario: Missing file as JSON
- **WHEN** `validate --json` names a file that does not exist
- **THEN** it prints `valid` false with one error naming the file, and exits 1

#### Scenario: Unknown flag
- **WHEN** `validate` is given a flag it does not define
- **THEN** it prints usage to standard error and exits 2
