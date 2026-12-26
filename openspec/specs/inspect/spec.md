# inspect Specification

## Purpose

Defines the command that looks up an Asana project's IDs and prints a config to fill in.

## Requirements

### Requirement: Config skeleton

`gh-asana-sync inspect --project GID` SHALL print a version 1 config with the project's workspace and project GIDs, milestone and release sync off, no issue filter, and a placeholder for the correlation field. It SHALL list sections, custom fields and enum options with their GIDs as comments, mark disabled options, and escape names so that none can end its comment.

#### Scenario: Skeleton needs one choice
- **WHEN** the printed config is validated unchanged
- **THEN** the only error names `mappings.correlation_field_gid`

#### Scenario: Skeleton completed
- **WHEN** the placeholder is replaced with a listed GID
- **THEN** validation passes

#### Scenario: Name with a line break
- **WHEN** a section name contains a line break followed by `version: 2`
- **THEN** the name stays inside one comment line

### Requirement: JSON output

With `--json`, inspect SHALL print one object with `workspace`, `project`, `sections` and `custom_fields`, each custom field with its GID, name, type and enum options, and each option with its GID, name and whether it is enabled. Empty lists SHALL be `[]`.

#### Scenario: Project without fields
- **WHEN** `inspect --json` reads a project with no custom fields
- **THEN** `custom_fields` is `[]`

### Requirement: Inspect failures

Inspect SHALL read the token from `ASANA_PAT`. It SHALL exit 2 for a missing or non-digit project GID and other command-line misuse, and 1 for a missing token or a failed request. On failure it SHALL print the error to standard error and nothing to standard output.

#### Scenario: No token
- **WHEN** `ASANA_PAT` is not set
- **THEN** inspect names it on standard error, exits 1 and sends no request

#### Scenario: Unknown project
- **WHEN** Asana answers 404
- **THEN** inspect prints the error to standard error, nothing to standard output, and exits 1

