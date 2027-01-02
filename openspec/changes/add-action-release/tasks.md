# Tasks

- [x] 0. Owner approves the proposal and design, at `sha256:b54c9430fa23`.
- [ ] 0.1. Owner approves the changes to decisions 7 and 9 from review round 1. Hold: OPEN-Q proposal awaits owner approval
- [x] 1. Show in an Actions run that `GITHUB_TOKEN` with `contents: read` and `issues: read` can read `/repositories/<id>` and its lists. Premise: `internal/github/client.go:116`; decision 8. Check: the run is linked on the pull request and shows the token's rate limit, not the anonymous one; the step is removed. Stop here if it fails.
- [x] 2. `.goreleaser.yaml`, `.github/workflows/release.yml` and the snapshot step in `ci.yml`. Premise: `main.go` has no version; decisions 1, 7 and 8. Check: a snapshot gives four binaries whose checksums match, and publishes nothing.
- [x] 2.1. Review round 1: check what the programs link to. Premise: `.goreleaser.yaml` `CGO_ENABLED=0` leaves four system libraries on macOS; decision 9. Check: `TestReleaseFiles` on the CI snapshot, static on Linux and only system libraries on macOS.
- [x] 2.2. Review round 1: one definition of a version tag. Premise: `release.yml` took `v*`, and `action.yml` no build metadata; decision 7. Check: `TestVersionTags` runs both scripts on the same tags; `TestVersion` has the exact download paths.
- [x] 3. `action.yml` and its Go test. Premise: `sync.go:55-103`; decisions 1 to 3. Check: each scenario in `specs/action/spec.md`, with mutants of the script made on a copy.
- [x] 4. The `uses: ./` step in `ci.yml`. Premise: `sync.go:91` ends before any request; decision 8. Check: the run's log shows `0 changes`, a build from source and the placeholder token.
- [x] 5. `README.md` and `examples/asana-sync.yaml`. Premise: `event.go:25-29`, `inspect.go` `writeSkeleton`, `config.go`; decisions 4 to 6. Check: `validate` accepts the example; a test compares the workflow in the guide with `specs/action/spec.md`; GitHub accepts its `concurrency` block in a temporary workflow. The warning about live Asana comes before the first step.
- [x] 6. Open the issue for shared projects in v0.2.0 and name it in the guide, if the owner accepts decision 5.
- [x] 7. Mutation results on the pull request; `task verify` and `Required` green. No generated checks: the script has a few separate choices, and named examples cover each.
- [ ] 8. Archive this change after the approving review record. Check: `ateam state spec-check` passes.
