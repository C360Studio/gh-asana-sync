# Tasks

- [ ] 0. Owner approves the proposal and design. Hold: OPEN-Q proposal awaits owner approval
- [ ] 1. Show in an Actions run that `GITHUB_TOKEN` with `contents: read` and `issues: read` can read `/repositories/<id>` and its lists. Premise: `internal/github/client.go:116`; decision 8. Check: the run is linked on the pull request and shows the token's rate limit, not the anonymous one; the step is removed. Stop here if it fails.
- [ ] 2. `.goreleaser.yaml`, `.github/workflows/release.yml` and the snapshot step in `ci.yml`. Premise: `main.go` has no version; decisions 1, 7 and 8. Check: a snapshot gives four static binaries whose checksums match, and publishes nothing.
- [ ] 3. `action.yml` and its Go test. Premise: `sync.go:55-103`; decisions 1 to 3. Check: each scenario in `specs/action/spec.md`, with mutants of the script made on a copy.
- [ ] 4. The `uses: ./` step in `ci.yml`. Premise: `sync.go:91` ends before any request; decision 8. Check: the run's log shows `0 changes`, a build from source and the placeholder token.
- [ ] 5. `README.md` and `examples/asana-sync.yaml`. Premise: `event.go:25-29`, `inspect.go` `writeSkeleton`, `config.go`; decisions 4 to 6. Check: `validate` accepts the example; a test compares the workflow in the guide with `specs/action/spec.md`; GitHub accepts its `concurrency` block in a temporary workflow. The warning about live Asana comes before the first step.
- [ ] 6. Open the issue for shared projects in v0.2.0 and name it in the guide, if the owner accepts decision 5.
- [ ] 7. Mutation results on the pull request; `task verify` and `Required` green. No generated checks: the script has a few separate choices, and named examples cover each.
- [ ] 8. Archive this change after the approving review record. Check: `ateam state spec-check` passes.
