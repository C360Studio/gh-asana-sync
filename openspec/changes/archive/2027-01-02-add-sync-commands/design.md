# Design: event and reconcile commands

## Context

Opened at `54cb78f`:

- `internal/sync/planner.go:38`: `Plan` returns changes, warnings and an error; `:35-37` says what `complete` means and to pass a deleted milestone as closed. Nothing calls it.
- `internal/sync/types.go:21-31`: placeholders start with `new:`; "later mutations need the GID it returned".
- `internal/asana/write.go:48-89`: one method per kind of change. `:58-60` says to set the correlation field in the create; `planner.go:515` does.
- `internal/asana/client.go:73-88`: a create that may have succeeded is not repeated. `:90-95` removes the token from errors, but gives callers no way to tell a 4xx from an outage.
- `internal/github/client.go:18-20`: `ErrNotFound` also means "the token may not see it". `:85` reads one milestone.
- `internal/github/event.go:25-29`: the handled events. A release event sets no milestone.
- `cmd/gh-asana-sync/main.go:39-47` routes commands; `inspect.go` takes the Asana address as a parameter, so only tests can change it.
- `scripts/` does not exist, so there are no gate files.

Read on 2026-12-26:

- GitHub's documentation: `GITHUB_EVENT_NAME`, `GITHUB_EVENT_PATH`, `GITHUB_API_URL` and `GITHUB_REPOSITORY` are set for every step; `GITHUB_TOKEN` is not in that list. A step summary holds at most 1 MiB. In a concurrency group a new run replaces a waiting one unless `queue: max` is set.
- Asana's OpenAPI file: `memberships` "can be used to add the task to specific sections" at creation, yet it is marked read-only. It does not say how a circular dependency is answered.

## Goals / Non-Goals

**Goals:** one pass brings Asana in step; a second pass writes nothing; every failure can be repaired by running again.

**Non-Goals:** parallel writes, resuming a run, undo, retries beyond the client's, new settings.

## Shape

```go
// internal/sync/executor.go
func Execute(ctx context.Context, c *asana.Client, projectGID string, plan []Mutation) (done []Mutation, err error)

// internal/asana
var ErrRejected error // Asana refused the request: a 4xx other than 429
```

`Execute` keeps a map from placeholder to returned GID and puts the GIDs into the changes in `done`. A placeholder without a GID is an error, never sent.

`event` and `reconcile` differ only in how they get the state and `complete`; then both read the snapshot, plan, execute unless `--dry-run`, and report. `event` reads `GITHUB_EVENT_NAME` and `GITHUB_EVENT_PATH`. `reconcile` takes `--repo`, else `GITHUB_REPOSITORY`. Both use `GITHUB_API_URL`, else `https://api.github.com`; `GITHUB_TOKEN`, optional for public repositories; and `ASANA_PAT`. An event that is not handled ends the run, successfully, before any request.

Exit codes as today: 0, 1 for a failed run or bad config, 2 for misuse.

## Decisions

### 1. When a change fails
- **A (recommended):** stop at the first failure. Exception: a link change that Asana rejected is recorded and the other link changes go on; the run still fails. Links are last and nothing depends on them. Two rejections can last for ever: tasks outside the project using up the limit, and circles made by people. Links are sent per gate, so one bad link costs its gate the whole batch in that run. Seam: rerun after fixing what the error names.
- B: stop at every failure. Simplest and needs no `ErrRejected`, but one circle keeps every later gate from getting links on every run.
- C: skip any rejected change and what depends on it. Gets furthest, but a read-only token gives one error per change, and a half-placed milestone is harder to understand.

### 2. A milestone GitHub cannot find
- **A (recommended):** on a `deleted` event, pass the payload's milestone with `Closed` set. On `ErrNotFound` for any other event, do a full sync, which fails if the token cannot read the repository, and otherwise completes gates of absent milestones. Cost: a full read in a rare case. Blast radius: the event command only.
- B: pass it as closed in both cases, as #3 and #4 suggested. No extra read, but `ErrNotFound` cannot tell deletion from missing rights, so a wrong token would complete gates.
- C: leave the milestone out. Safe, but its gate stays open until the next full sync.

### 3. Release events
- **A (recommended):** a full sync with `complete` true, whatever the filters say.
- B: read only the milestones and pass `complete` false. Fewer requests, but another path to test, and a second reader in `internal/github`.

### 4. What is printed
- **A (recommended):** text: one line per change with quoted names, then a count. `--json`: one object with `dry_run`, `changes`, `warnings` and `errors`, lists never null. After a failed write both still list the changes made. A failure before there is a plan prints only to standard error, like `inspect`. Warnings and errors also go to standard error.
- B: print nothing but the error on failure, as `inspect` does. There is no harm in that for a read, but here Asana has already changed.

### 5. The step summary
- **A (recommended):** one table with rows for milestones and issue tasks and columns created, updated and unchanged; a line saying so for a dry run; warnings and errors in a code block, so that titles cannot add Markdown. A task changed in several ways counts once. Unchanged is every other task of this repository in the snapshot. Appended to `GITHUB_STEP_SUMMARY` when set and there is a plan. A failed append is a warning.
- B: list each change too. A first sync of a large repository could pass 1 MiB, and then GitHub shows nothing.

### 6. The token
- **A (recommended):** besides the client's own removal, all text a command writes passes one function that replaces the token. This covers names read from Asana and GitHub.
- B: rely on the client and on GitHub's masking. Masking covers neither a local run nor a token that is not stored as a secret.

### 7. The check against live Asana
- **A (recommended):** none, neither before this merges nor as a condition of v0.1.0. The owner waived it on 2027-01-02. #15 (v0.2.0) simulates Asana with a servicesim profile and does not gate v0.1.0. Seam: a fault shows at the first real sync and gets its own issue; `--dry-run` shows the plan without writing, but does not test the writes.
- B: the owner runs `reconcile` twice in an empty project and adds a circle by hand, before the merge. This was the approved plan until the waiver.

Unproven under A, because nothing has run against live Asana:
- section placement through `memberships`, which Asana's file also marks read-only;
- whether lists lag behind writes;
- the answer to a circular link: decision 1 assumes a 4xx;
- GIDs and name trimming on real projects, and so an empty second plan there.

#15 does not prove these: a simulator built from the documentation repeats our reading of it.

## Risks / Trade-offs

- Two runs at once can each create the same task. The planner then uses the older one and leaves the other. Seam for #6: one concurrency group per Asana project with `queue: max`, because by default a waiting event run is dropped.
- If Asana's lists lag behind its writes, a run started right after another could repeat a create. Nothing has tested this, and #15 cannot (decision 7).
- If Asana ignores `memberships` at creation, every new task sits in the wrong section until the second run (decision 7).
- A local run with the wrong `--repo` syncs that repository into the configured project. `--dry-run` shows it.

## Migration Plan

None: nothing has been released. Rollback is reverting the pull request; tasks already created stay in Asana.

## Open Questions

None beyond decisions 1 to 7, each of which needs the owner's ruling; the recommended answer is option A in every case.
