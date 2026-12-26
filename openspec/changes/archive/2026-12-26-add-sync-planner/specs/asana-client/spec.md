# asana-client

## ADDED Requirements

### Requirement: Number field format

The project snapshot SHALL give each number field's display format as Asana reports it, so that a percentage field can be told from a plain one. The output of `inspect` SHALL NOT change.

#### Scenario: Percentage field
- **WHEN** a project has a number field with format `percentage`
- **THEN** the snapshot's field has format `percentage`
