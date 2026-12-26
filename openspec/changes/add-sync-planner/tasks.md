# Tasks

- [ ] 0. Owner approves the proposal and design again, with decisions 11 to 13 added. Hold: OPEN-Q proposal awaits owner approval
- [x] 1. `internal/github`: carry the repository ID in `RepoState` and `EventEnvelope`. Premise: `github.go:51-53`, `client.go:47,67`, `event.go:54`; design decision 2. Check: the ID from a payload and from the API; a missing ID is an error in both.
- [x] 2. `internal/asana`: read a number field's format, and give `TaskFields` JSON names. Premise: `project.go:24,94`, `write.go:10-20`; decision 3. Check: the format is read; `inspect --json` output is unchanged.
- [x] 3. `internal/sync/types.go` and `planner.go`. Premise: no `internal/sync` at `f727b2e`; decisions 1 and 4 to 10. Check: table tests for each scenario in `specs/planner/spec.md`, and the exact JSON of one plan.
- [x] 4. A test model of Asana that applies a plan and enforces the limit of 30. Premise: `write.go:80-81`; interacting inputs, so a fuzz test is used. Check: for generated states and snapshots, applying a plan makes the next one empty, no placeholder is used before its create, and people's links and options survive.
- [x] 4.1. Review round 1: an event keeps links to issues it does not show. Premise: `planner.go` cut links above 20 on every run. Check: `TestPlanEventKeepsOtherLinks`.
- [x] 4.2. Review round 1: numbers below 1 in a key are ignored. Premise: `taskNumbers` and `gateKey` accepted 0. Check: `TestPlanIgnoresMalformedKeys`.
- [ ] 4.3. Review round 1: a section for issues without a milestone. Premise: `planIssues` leaves `home` empty; decision 11. Check: placement and an empty second plan, for full and event runs, moves and creates.
- [ ] 4.4. Review round 1: count links at both ends and warn. Premise: `planLinks` counts only the gate's dependencies; decision 12. Check: 29 and 30 links, reassignment to another gate, a gate with links both ways; the test model and `FuzzPlan` count both ends.
- [ ] 4.5. Review round 1: reject two settings for one field. Premise: `checkFields` looks at each setting alone; decision 13. Check: each pair of settings, on new and existing tasks, and shared `multi_enum` entries.
- [ ] 5. Mutation results on the pull request; `task verify` and `Required` green.
- [ ] 6. Archive this change after the approving review record. Check: `ateam state spec-check` passes.
