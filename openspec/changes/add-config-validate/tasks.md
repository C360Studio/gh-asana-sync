# Tasks

- [x] 0. Owner approves the proposal and design.
- [x] 1. Go module, `/gh-asana-sync` ignore line. Premise: no `go.mod`; `.gitignore:1-37` lacks the binary. Check: `go build ./...` leaves a clean tree and `go list -m all` shows no direct dependency but the YAML library.
- [x] 2. `internal/config`: schema, strict loader, validation. Premise: `design.md` decisions 1 to 5. Check: table tests cover valid configs, each missing GID, unknown versions, label collisions, unknown keys and a second document; `ateam mutate` results recorded on the pull request.
- [x] 3. `cmd/gh-asana-sync`: subcommand router and `validate`. Premise: decision 6. Check: tests assert exit code, stdout and stderr for valid, invalid, unreadable and misuse cases, with and without `--json`.
- [x] 4. `Taskfile.yml:7`: replace the placeholder comment with `go vet ./...` and `go test -race ./...`. Check: `task verify` passes on a clean tree.
- [x] 5. `.github/workflows/ci.yml` with the `Required` job. Premise: no `.github/` exists; decision 8. Check: the job is green on this pull request.
- [x] 5.1. Review round 1: report blank list items, keys, labels and GIDs. Premise: the YAML library drops nulls before validation. Check: `TestLabels`, `TestGIDs`, `TestStrictLoading`.
- [x] 5.2. Review round 1: one Unicode case comparison for both label rules. Check: the Greek sigma cases in `TestLabels`.
- [x] 5.3. Review round 1: read the version before anything else is decoded. Check: the "hides" cases in `TestStrictLoading`.
- [x] 5.4. Review round 2: follow alias keys, merges and explicit overrides wherever raw YAML nodes are read. Check: `TestVersionThroughAliasOrMerge`, `TestMergeDoesNotChangeResult`, the alias and merge cases in `TestLabels`.
- [ ] 6. Archive this change after the approving review record. Check: `ateam state spec-check` passes.
