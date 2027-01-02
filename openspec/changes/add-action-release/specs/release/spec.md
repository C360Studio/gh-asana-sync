# release Specification

## ADDED Requirements

### Requirement: Release build

A release SHALL hold static programs for Linux and macOS, each for `amd64` and `arm64`, and one file with their SHA-256 checksums. Their names SHALL NOT contain the version.

#### Scenario: Build without publishing
- **WHEN** a pull request is checked
- **THEN** all four programs and the checksum file are built, and nothing is published

### Requirement: Release on a version tag

Pushing a `v*` tag on a commit of `main` SHALL publish its release. A tag on any other commit SHALL publish nothing. A tag with a prerelease suffix SHALL NOT become the newest release.

#### Scenario: Tag outside main
- **WHEN** a tag is pushed on a commit that is not on `main`
- **THEN** the workflow fails before it builds
