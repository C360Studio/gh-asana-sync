# Design: Asana client and inspect

## Context

Opened at `5b1ac1f`:

- `cmd/gh-asana-sync/main.go:32-43` routes subcommands with a `switch`; `:15-19` is the usage text; `:23-25` defines exit codes 0, 1 (invalid) and 2 (misuse).
- `internal/config/config.go:48-55` lists the fields later issues write: single-choice, text and number custom fields. `:242-247` requires GIDs to be ASCII digits, and `:281` requires the correlation field.
- `go.mod:5` has one dependency, the YAML library. No HTTP code exists.
- `.github/workflows/ci.yml:24-25` runs vet and `go test -race`. `scripts/` does not exist, so there are no gate files.

Read on 2026-12-26 in Asana's OpenAPI file (`Asana/openapi`, `defs/asana_oas.yaml`) and developer guides:

- Every rate limit answers 429 with `Retry-After` in seconds. Rejected requests still count against the quota, so retrying early makes it worse. Quotas are per minute.
- The rate-limit guide warns that a retried POST can create a duplicate. The OpenAPI file mentions no idempotency key.
- Pages hold at most 100 objects; `next_page` is null on the last. Very large results end in a 400, not a short list.
- `addDependencies` skips links that already exist, and allows 30 dependencies and dependents combined per task.
- `PUT /tasks/{gid}` changes only the fields sent. `memberships` sets project and section, only when a task is created.
- `sections/{gid}/addTask` removes the task from the project's other sections.
- Asking for `custom_fields` whole returns each field's full definition, options included, on every task. Large responses count against a cost limit.

## Goals / Non-Goals

**Goals:** a complete snapshot or an error; no duplicate from a retry; a skeleton that `validate` accepts once the blank is filled.

**Non-Goals:** concurrency, search, webhooks, OAuth, subtasks, creating fields, a general Asana SDK.

## Decisions

### 1. What is retried

- **A (recommended):** retry 429 for every request, since Asana rejected it. Retry 5xx and connection errors for all but `POST /tasks` and `POST /projects/{gid}/sections`. Those two return an error saying the object may exist and to run again. Cost: a passing fault during a create fails that run.
- B: retry everything, as the issue reads. Fewer failed runs, but a create that succeeded behind a 502 yields two tasks with one correlation value, which someone must delete by hand.
- C: retry creates after re-reading the project to look for the object. Safe, but the client would need the correlation rules that #4 owns.

Adopter seam: do nothing and the next run repairs it.

### 2. Limits on waiting

- **A (recommended):** at most 5 attempts per request, 30 seconds each. Wait exactly `Retry-After`; if it is over 2 minutes, fail at once. Without a usable `Retry-After`, and for 5xx, wait 1, 2, 4, then 8 seconds, each with up to 50% random extra. Cancelling the context ends any wait.
- B: no cap. A long quota block would hold a paid runner until the job times out.

Constants, not settings: nobody has asked to tune them.

### 3. Snapshot contents

- **A (recommended):** `Snapshot(ctx, projectGID)` reads sections, field settings and tasks in turn and returns all or an error. It narrows the issue's `custom_fields` to the value parts (text, number, chosen options), and adds `memberships.project` so a task in several projects gets the section of this one. Completed tasks are included, or #4 would recreate them.
- B: the issue's `opt_fields` exactly. Larger responses, and a task in two projects has two sections with nothing to tell them apart.

Seam for #4: a value holds text, number, or option GIDs; every task has its section GID and dependency GIDs. Values of other field types are absent.

### 4. Shape of writes

- **A (recommended):** `CreateTask` places the task in project and section in one request. `UpdateTask` takes optional fields and sends only those set; an empty due date clears it. Moving a task is its own call.
- B: send every field each time. Simpler type, but overwrites what people edited since the snapshot.

Seam for #5: set the correlation field in the create itself, or a crash leaves a task that no later run can find.

### 5. Inspect skeleton

- **A (recommended):** real workspace and project GIDs; `sync_milestones` and `sync_releases` false; `correlation_field_gid: "<text field GID>"`, which `validate` rejects by name; sections, fields and options as comments, with disabled options marked. Names from Asana are quoted and escaped, so a line break in a name cannot leave its comment and become config.
- B: match fields by name or type. A wrong guess is valid config that writes to the wrong field.

`--json` prints one object: `workspace`, `project`, `sections`, and `custom_fields` with `gid`, `name`, `type` and `enum_options`. Lists are `[]` when empty.

### 6. Inspect errors

- **A (recommended):** exit 2 for a missing or non-digit `--project`, 1 for a missing `ASANA_PAT` or any API failure. Errors go to standard error in both modes and standard output stays empty, so `inspect > file` never leaves half a config.
- B: errors as JSON under `--json`, like `validate`. There the errors are the result; here they are a failure to get one.

The API address is a constant in the binary and a parameter only in code, for tests. No setting can send the token elsewhere, and errors never contain it.

## Risks / Trade-offs

- Nothing is checked against live Asana. Placement through `memberships` rests on its description; the same file also marks it read-only. #5 should confirm it on a scratch project before release.
- Tasks moved by people while pages load could be missed. Asana offers no consistent read.
- For #4: more than 30 issues in a milestone exceeds the dependency limit.
- For #4: in a number field formatted as a percentage, 0.25 shows as 25%, so writing 0 to 100 there would be wrong.

## Migration Plan

None: nothing uses the client yet. Rollback is reverting the pull request.

## Open Questions

None beyond decisions 1 to 6, each of which needs the owner's ruling; the recommended answer is option A in every case.
