# Tasks

- [x] 0. Owner approves the proposal and design.
- [x] 1. `internal/asana`: request core with bearer token, timeouts, retry rules and error messages. Premise: no HTTP code at `5b1ac1f`; design decisions 1 and 2. Check: `httptest` cases for 429 with and without `Retry-After`, 5xx on a read, 5xx on each create (one request only), an over-long wait and cancellation during a wait; waits are observed, not slept.
- [x] 2. `internal/asana`: snapshot. Premise: decision 3; field kinds at `internal/config/config.go:48-79`. Check: three pages joined in order for each list, a failed later page returns an error and no snapshot, a task in two projects gets this project's section.
- [x] 3. `internal/asana`: writes. Premise: decision 4. Check: exact method, path and JSON body for each call, including milestone subtype, a partial update and a cleared due date.
- [x] 4. `cmd/gh-asana-sync`: `inspect`, its route and usage line. Premise: `main.go:15-19` and `:32-43`; decisions 5 and 6. Check: exact YAML and JSON output; the skeleton fails `config.Load` only on the correlation field and passes once it is filled; a name with a line break stays in its comment; exit codes and empty standard output on failure.
- [x] 5. `ateam mutate` on the retry, paging and output code, results on the pull request; `task verify` and `Required` green.
- [x] 5.1. Review round 1: a received error status counts even when its body breaks off. Check: the "cut" cases in `TestRetries`.
- [x] 5.2. Review round 1: reject successful answers without data or with a missing or malformed GID. Check: `TestSnapshotRejectsBadGIDs`, `TestInspectRejectsDamagedAnswers`, the create and update cases in `TestRetries`.
- [x] 5.3. Review round 1: reject a next page with a missing or repeated offset. Check: `TestSnapshotRejectsPagesThatRepeat`.
- [x] 5.4. Review round 1: take the token out of every client error. Check: `TestErrorHidesToken`, `TestInspectHidesEchoedToken`.
- [ ] 6. Archive this change after the approving review record. Check: `ateam state spec-check` passes.
