# Tasks

- [x] 0. Owner approves the proposal and design.
- [x] 1. `internal/asana`: `ErrRejected` for a 4xx other than 429. Premise: `client.go` `request` drops the status in its `default` case; decision 1. Check: 400 matches; 429, 500 and a lost connection do not; the messages are unchanged and still hold no token.
- [x] 2. `internal/sync/executor.go`: `Execute`. Premise: `types.go:21-31`, `write.go:48-89`; decision 1. Check: the requests against an `httptest` Asana for every kind of change, and each failure scenario.
- [x] 3. `cmd/gh-asana-sync`: `event` and `reconcile`, output and step summary. Premise: `main.go:39-47`, `planner.go:38`, `client.go:18-20`; decisions 2 to 6. Check: each scenario in `specs/sync-commands/spec.md`.
- [x] 4. Test with a stateful `httptest` Asana and an `httptest` GitHub. Premise: the planner's tests apply plans in memory only. Check: `reconcile` twice, with zero writes the second time; then events against the same project. Histories of changes are already covered by `FuzzPlan`, so named examples are enough here.
- [x] 4.1. Review rounds 1 and 2: a run never uses data of another repository that took its name. Premise: `eventState` and `State` read by name, before and after the ID was known. Everything after the first look at a typed name is now read by ID. Check: `TestNameTakenByAnother` changes the owner of the name before each request; `TestRenamedRepository`, `TestReadByID`.
- [x] 4.2. Review round 1: removing the token from an error keeps `ErrRejected`. Premise: `fail` replaced the typed error. Check: `TestErrRejected`, `TestExecuteFailures`.
- [x] 4.3. Review round 1: the summary counts only tasks the planner takes for the repository's. Premise: `Count` matched key prefixes. Check: `TestCount`.
- [ ] 5. Check against live Asana, run by the owner in a project the owner named. Premise: `write.go:61-68` places tasks through `memberships`, never tried; decision 7. Check: every task is in its section after one run, the second run plans nothing, and the answer to a circular link is recorded on the pull request.
- [ ] 6. Mutation results on the pull request; `task verify` and `Required` green.
- [ ] 7. Archive this change after the approving review record. Check: `ateam state spec-check` passes.
