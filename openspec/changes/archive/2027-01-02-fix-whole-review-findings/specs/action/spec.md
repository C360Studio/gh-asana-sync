# action

## ADDED Requirements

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
