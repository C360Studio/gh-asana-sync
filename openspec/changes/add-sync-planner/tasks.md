# Tasks

- [ ] 0. Owner approves the proposal and design. Hold: OPEN-Q proposal awaits owner approval
- [ ] 1. `internal/github`: carry the repository ID in `RepoState` and `EventEnvelope`. Premise: `github.go:51-53`, `client.go:47,67`, `event.go:54`; design decision 2. Check: the ID from a payload and from the API; a missing ID is an error in both.
- [ ] 2. `internal/asana`: read a number field's format, and give `TaskFields` JSON names. Premise: `project.go:24,94`, `write.go:10-20`; decision 3. Check: the format is read; `inspect --json` output is unchanged.
- [ ] 3. `internal/sync/types.go` and `planner.go`. Premise: no `internal/sync` at `f727b2e`; decisions 1 and 4 to 10. Check: table tests for each scenario in `specs/planner/spec.md`, and the exact JSON of one plan.
- [ ] 4. A test model of Asana that applies a plan and enforces the limit of 30. Premise: `write.go:80-81`; interacting inputs, so a fuzz test is used. Check: for generated states and snapshots, applying a plan makes the next one empty, no placeholder is used before its create, and people's links and options survive.
- [ ] 5. Mutation results on the pull request; `task verify` and `Required` green.
- [ ] 6. Archive this change after the approving review record. Check: `ateam state spec-check` passes.
