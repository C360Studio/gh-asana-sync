# release Specification

## Purpose

Defines what a release holds and when one is published.

## Requirements

### Requirement: Release build

A release SHALL hold programs for Linux and macOS, each for `amd64` and `arm64`, and one file with their SHA-256 checksums. Their names SHALL NOT contain the version. The Linux programs SHALL be static. The macOS programs SHALL need only libraries that are part of macOS.

#### Scenario: Build without publishing
- **WHEN** a pull request is checked
- **THEN** all four programs and the checksum file are built, and nothing is published

#### Scenario: Library from elsewhere
- **WHEN** a macOS program needs a library outside `/usr/lib` and `/System/Library`
- **THEN** the pull request's check fails

### Requirement: Release on a version tag

A version tag SHALL be `v` followed by a version as Semantic Versioning 2.0.0 defines it, with or without prerelease and build metadata. Pushing one on a commit of `main` SHALL publish its release. Any other tag, and a tag on any other commit, SHALL publish nothing. A tag with a prerelease suffix SHALL NOT become the newest release.

#### Scenario: Not a version
- **WHEN** `vnext`, `v1` or `v01.2.3` is pushed
- **THEN** the workflow fails before it builds

#### Scenario: Tag outside main
- **WHEN** a tag is pushed on a commit that is not on `main`
- **THEN** the workflow fails before it builds

