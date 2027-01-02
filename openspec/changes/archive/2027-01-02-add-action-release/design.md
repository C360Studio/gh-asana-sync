# Design: action, release build and setup guide

## Context

Opened at `ef8c113`:

- `cmd/gh-asana-sync/sync.go:55`: `event` needs `GITHUB_EVENT_NAME` and `GITHUB_EVENT_PATH`; `reconcile` defaults to `GITHUB_REPOSITORY`. Actions sets all three.
- `sync.go:68-91`: the config and then `ASANA_PAT` are checked before the event; an unhandled event ends the run before any request.
- `sync.go:96-103`: `reconcile` reads GitHub first, then Asana. `main.go:43` fixes the Asana address, so a `--dry-run` of `reconcile` is a live Asana call and cannot run in CI.
- `internal/github/event.go:25-29`: the handled events and actions.
- `internal/github/client.go:116`: everything is read under `/repositories/<id>`, which GitHub's REST reference does not list.
- `internal/sync/planner.go:92-95`: task keys start with the repository ID. `:218-240`: sections are matched by title across repositories, and created when missing.
- `cmd/gh-asana-sync/main.go`: no version command, so there is no version to stamp.
- `.github/workflows/ci.yml`: one job, `Required`. The `main` ruleset requires `Required` and `Merge check`.
- No `README.md`, no tag and no release exist. `scripts/` does not exist, so there are no gate files.

GitHub's documentation, read on 2027-01-02:

- `queue: max` keeps up to 100 runs pending and cancels more. Default is `single`. With `cancel-in-progress: true` it is a validation error. Order is first in, first out by when each began to wait, but "ordering is not guaranteed". Groups apply "in the repository".
- On a `release` event, `GITHUB_SHA` is the tagged commit, so a plain checkout reads that commit's config.
- Events caused by `GITHUB_TOKEN` start no workflow, with few exceptions. A release that a workflow publishes with it therefore syncs at the next full sync.
- Schedules can be late or dropped, most of all on the hour, and stop after 60 days without activity in a public repository.
- A composite action gets no `INPUT_` variables. `github.action_ref` must be read through `env`.

GoReleaser's documentation, same day: `--snapshot` uploads nothing; `formats: [binary]` ships bare binaries; checksums are SHA-256.

## Goals / Non-Goals

**Goals:** a repository can adopt the action by copying one workflow and one config; what runs is what the workflow names.

**Non-Goals:** signing, Marketplace, Windows binaries, a lock across repositories, changes to the program.

## Decisions

### 1. Which program runs
- **A (recommended):** `version` defaults to empty. Then a `github.action_ref` that is a version tag (decision 7) downloads that release, and anything else (branch, SHA, `uses: ./`) builds from `GITHUB_ACTION_PATH` with `setup-go`. `version` can also be `latest` or a tag. Assets have no version in their names (`gh-asana-sync_linux_amd64`), so `latest` needs no API call. The binary is checked against the release's `checksums.txt`. No fallback from a failed download. Seam: pinning a SHA gives exactly that code, for about a minute of build time.
- B: default `latest`. Simpler to explain, but a pinned action would run a program that changes under it.
- C: always build. No download code, but each event run pays for the build and the release binaries go unused.

The checksum catches a broken download, not a release someone tampered with: both files come from the same place. Pinning a SHA avoids that risk.

### 2. Mode and input checks
- **A (recommended):** `auto` runs `event` for `issues`, `milestone` and `release`, otherwise `reconcile`. `mode` and `dry_run` accept only their listed values. Inputs reach the shell through `env`, never by interpolation. Seam: on an event we do not know, a full sync is slow but right.
- B: `auto` runs `reconcile` only for `schedule` and `workflow_dispatch`. Any other trigger would then succeed without syncing.

### 3. Tokens
- **A (recommended):** the action sets `GITHUB_TOKEN` from `github.token`; the workflow sets `ASANA_PAT` in the step's `env`. The workflow's `permissions` are `contents: read` and `issues: read`. Seam: without `ASANA_PAT` the program says what is missing.
- B: the workflow passes both. A forgotten GitHub token looks like a missing private repository, or like a low rate limit on a public one.
- C: an `asana_pat` input. Reaches fewer steps, but the issue fixes the inputs.

### 4. One sync at a time
- **A (recommended):** workflow-level `concurrency` with `group: asana-sync-<project GID>` and `queue: max`, without `cancel-in-progress`. Runs over 100 are cancelled, and a late event can overwrite a newer one; the full sync repairs both.
- B: the default queue. Drops waiting event runs during every bulk edit.

### 5. Several repositories, one Asana project
- **A (recommended):** document it, and track it in an issue in v0.2.0. Who hits it: repositories sharing a project and a milestone title whose runs both create that section at once. Effect: two sections with one title, and later runs leave each gate where it is. Repair: move the tasks into one section and delete the other. Tasks cannot be duplicated this way (`planner.go:92`).
- B: one central workflow running `reconcile --repo` for each repository. No overlap, but a broad GitHub token, no event runs, and a `repo` input this issue does not have.
- C: detect and merge sections in the planner. Cost: a planner change with its own design, and it moves tasks people may have placed.

### 6. The example's triggers
- **A (recommended):** the handled actions of `event.go:25-29`, a daily `schedule` off the hour, and `workflow_dispatch` with `dry_run` defaulting to true. Checkout uses the default branch, so a release event reads the current config. Seam: schedules may stop after 60 quiet days; the guide says so.
- B: hourly. Repairs sooner, at 24 times the minutes and Asana requests.

### 7. Publishing
- **A (recommended):** a version tag is `v` and a strict Semantic Versioning 2.0.0 version, prerelease and build metadata included. `release.yml` and `action.yml` hold the same pattern, and one test runs both on the same tags. The workflow starts on `v*`, refuses a tag that is no version or not on `main`, then runs GoReleaser with `contents: write` and publishes. GoReleaser alone is no guard: v2.20.7 refuses `vnext` but releases `v1`, `v1.2` and `v01.2.3`. A tag such as `v1.0.0-rc1` becomes a prerelease, which `latest` skips.
- B: `draft: true`. A second look, but `uses: …@v0.1.0` fails until the draft is published.

### 8. Checks
- **A (recommended):** two steps in `Required`: a GoReleaser snapshot, whose four binaries a Go test checks for checksum, system and libraries (decision 9), and `uses: ./` with `mode: event`, the example config and a placeholder token. `pull_request` and `push` are unhandled events, so the program exits before any request. A Go test runs the script from `action.yml` under `bash` with a stub program and a local HTTP server in place of GitHub, and covers modes, inputs, versions and damaged downloads.
- B: a separate job. Faster, but it blocks nothing until the ruleset changes.

### 9. Libraries the programs need (added in review round 1)
Issue #6 says "static" for all four. With `CGO_ENABLED=0`, Go still links macOS programs to libSystem, libresolv, CoreFoundation and Security, because Apple supports no static programs (`otool -L` on the snapshot).
- **A (recommended):** static on Linux; on macOS only libraries under `/usr/lib` and `/System/Library`. CI checks both on the snapshot. Cost: none for users, since these come with macOS.
- B: no macOS programs in releases. Keeps the word "static", but macOS runners must use a commit and build each time, and people need Go for `inspect`.

`GITHUB_TOKEN` and `/repositories/<id>`: a temporary step on this pull request reads the repository, its issues, milestones and releases, and one milestone, with the example's permissions. The run is linked on the pull request and the step removed. If it fails, work stops and this design comes back.

## Risks / Trade-offs

- The first real download happens after the first release. If it fails, pinning a SHA still works.
- The address `/repositories/<id>` is not in the REST reference; GitHub could change it.
- Actions logs of a public repository are public. They show GitHub titles, and warnings can show Asana task names and IDs. The guide says so.
- The guide's Asana steps come from its documentation, not from use. The developer guide calls custom fields a paid feature; the help article's text could not be read, so the guide claims no exact menu names.

## Migration Plan

None: nothing has been released. To undo a release, the owner deletes it, or publishes a newer one.

## Open Questions

The owner approved decisions 1 to 8 on 2027-01-02 at `sha256:b54c9430fa23`. Review round 1 changed two things, so the new digest needs the owner's ruling:

- **Decision 9, macOS libraries: needs the owner's ruling.** Recommended: A, static on Linux and only macOS's own libraries on macOS. Alternative: B, no macOS programs.
- **Decision 7, what a version tag is: needs the owner's ruling.** Recommended: A, full versions only, build suffix allowed. Alternative: also allow short tags such as `v1`, which would then need the same change in the action, and could not be told from a moving major tag.
