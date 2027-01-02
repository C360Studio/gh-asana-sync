# Tasks

- [ ] 0. Owner approves the proposal and design. Hold: OPEN-Q proposal awaits owner approval
- [ ] 1. `reconcile` finds its repository by ID. Premise: `cmd/gh-asana-sync/sync.go:41,53,96`; decision 1. Check: `TestNameTakenByAnother` also covers request 1 with both variables set; tests for a typed `--repo` beside an ID, no ID, and a bad ID (exit 2, no request).
- [ ] 2. Refuse incomplete issues, milestones and releases. Premise: `internal/github/github.go:65-154`, `event.go:63-105`, `client.go:125,143`; decision 2. Check: one test removes each used field in turn from a complete item, in a list, a single read and an event, and wants an error naming it; a command test wants exit 1 and no write; `[]` and `null` pass; pull request events still work.
- [ ] 3. Planner tests for what stays. Premise: `internal/sync/planner.go:377-399,441-453`; decisions 3 and 4. Check: a hand-made link to another gate is removed and one to a person's own task is kept; adding and removing a mapped label ends with an empty single-choice field.
- [ ] 4. Setup guide and example comments. Premise: `README.md:7,9,43-60`, `examples/asana-sync.yaml:12`; decision 5. Check: a test runs the guide's setup commands in an empty folder; each scenario in `specs/action/spec.md`; `validate` accepts the example.
- [ ] 5. Mutation results for tasks 1 and 2 on the pull request; `task verify` and `Required` green. No fuzz test: removing each field in turn covers every case of the one rule.
- [ ] 6. Archive this change after the approving review record. Check: `ateam state spec-check` passes.
