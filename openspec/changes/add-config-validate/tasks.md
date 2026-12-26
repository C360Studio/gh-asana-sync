# Tasks

- [ ] 0. Owner approves the proposal and design. Hold: OPEN-Q proposal awaits owner approval
- [ ] 1. Go module, `/gh-asana-sync` ignore line. Premise: no `go.mod`; `.gitignore:1-37` lacks the binary. Check: `go build ./...` leaves a clean tree and `go list -m all` shows no direct dependency but the YAML library.
- [ ] 2. `internal/config`: schema, strict loader, validation. Premise: `design.md` decisions 1 to 5. Check: table tests cover valid configs, each missing GID, unknown versions, label collisions, unknown keys and a second document; `ateam mutate` results recorded on the pull request.
- [ ] 3. `cmd/gh-asana-sync`: subcommand router and `validate`. Premise: decision 6. Check: tests assert exit code, stdout and stderr for valid, invalid, unreadable and misuse cases, with and without `--json`.
- [ ] 4. `Taskfile.yml:7`: replace the placeholder comment with `go vet ./...` and `go test -race ./...`. Check: `task verify` passes on a clean tree.
- [ ] 5. `.github/workflows/ci.yml` with the `Required` job. Premise: no `.github/` exists; decision 8. Check: the job is green on this pull request.
- [ ] 6. Archive this change after the approving review record. Check: `ateam state spec-check` passes.
