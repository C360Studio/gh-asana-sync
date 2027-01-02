# Design: fixes from the whole-repository review

## Context

Opened at `cb5ec32`:

- `cmd/gh-asana-sync/sync.go:41`: `--repo` defaults to `GITHUB_REPOSITORY`, so a typed name and the runner's look the same. `:53-54`: an empty one is misuse. `:96`: `reconcile` always calls `State`, which starts from the name.
- `internal/github/client.go:38`: `State` resolves a name once and then reads by ID. `:50`: `StateByID` exists, and release events use it (`sync.go:162`).
- `cmd/gh-asana-sync/sync_test.go`, `TestNameTakenByAnother`: skips the first request of `reconcile`, because "a typed name means whoever has it when the run starts".
- `internal/github/github.go:65-154`: `check` finds only a missing number or tag. `normalize` reads a missing `state` as open, and missing labels, milestone, counts and flags as none.
- `internal/github/client.go:125,143` and `event.go:63,78,97`: every item passes through `check`.
- `internal/github/event.go`: an `issues` event names milestones only by number; `sync.go:134-165` reads the milestone again. A `deleted` milestone is the exception: the plan uses the event's own copy (`sync.go:144`).
- `internal/sync/planner.go:441-453`: a gate's links to this repository's issue tasks are kept only if GitHub agrees. Links to any other task are skipped at `:443`.
- `internal/sync/planner.go:377-399`: a matching label replaces the value of an `enum` field (`:391`). Otherwise options that no mapping names stay.
- `README.md:7,9,43-60`; `cmd/gh-asana-sync/inspect.go`, `writeSkeleton`: both sync switches are off. `.goreleaser.yaml`: programs are named `gh-asana-sync_<system>_<processor>`.

Reproduced on a copy, with the existing fixtures:

| Input | Result |
| --- | --- |
| Name taken before the first request, ID 42 in the environment | exit 0, tasks `99#milestone:1` and `99#issue:7` |
| Issue event with only a number | exit 0, name emptied, task moved and unlinked |
| The same without `labels` and `milestone` only | exit 0, task moved and unlinked |
| Issue list or milestone list with only numbers; `deleted` milestone with only a number | exit 0, names of tasks, gate and section emptied |
| Release without `prerelease` | exit 0, gate completed |
| Issue 1 in v1, its task also linked to v2's gate by hand | link removed, in a full plan and in the issue's event |
| Unmapped option, then a mapped label added and removed | option replaced, then empty |

GitHub's OpenAPI description, read on 2027-01-02: the REST schemas of issues, milestones and releases require every field the sync uses. So does the milestone in `milestone` events. The issue in `issues` events requires `title` and `milestone`, but not `labels` for any handled action, and `state` only for `closed` and `reopened`. All of GitHub's example payloads in `testdata/events` have both.

## Goals / Non-Goals

**Goals:** a run syncs the repository that started it; missing data never becomes a change; the spec and the guide say what the sync does to work done by hand.

**Non-Goals:** tracking who made a link or picked an option; findings 5, 6 and 8; retries.

## Decisions

### 1. Which repository `reconcile` syncs
- **A (recommended):** a typed `--repo` is looked up by name, as now. Without it, `GITHUB_REPOSITORY_ID` is used through `StateByID` when it is set, else the name in `GITHUB_REPOSITORY`. An ID that is not a positive whole number is misuse: exit 2, no request. An empty typed `--repo` stays misuse. Cost: a few lines. Seam: nothing to do in a workflow, since the runner sets both. A script that changes `GITHUB_REPOSITORY` inside a workflow to sync another repository must use `--repo`; forecloses that one undocumented use.
- B: look up by name and fail if the ID differs. Also safe, but a renamed repository whose name was taken then fails instead of syncing.

### 2. What incomplete data is
- **A (recommended):** `check` refuses an item that lacks any field the plan uses. Issues: title, `open` or `closed`, labels with names, milestone, address. Milestones: title, state, due date, both counts, address. Releases: tag, draft and pre-release flags. An empty label list, a `null` milestone and a `null` due date are complete. Pull requests, and milestones that an `issues` event or an issue only points to, still need just their number, because nothing else of them is used. Blast radius: every read and event; fixtures that leave fields out are completed. Seam: a damaged item fails the run with exit 1, names the field, and writes nothing.
- B: issues only, as in the review. Smaller, but the milestone and release rows above stay.
- C: on an incomplete issue event, read the issue again from the API. Would tolerate a field that GitHub may leave out, but it is a new request and a new path for data nobody has seen.

A title counts as missing only when it is empty, so that an unusual but real title cannot stop every sync.

### 3. Links made by hand
- **A (ruled by the owner, 2027-01-02):** keep the behavior and correct the spec: links between a repository's own issue tasks and gates belong to the sync, and every other link stays. Seam: who wants an extra blocker on a milestone uses a task that the sync did not make.
- B: record which links the tool made and remove only those. Not chosen; it needs stored state.

### 4. Options picked by hand
- **A (ruled by the owner, 2027-01-02):** keep the behavior and limit the promise to fields with several choices, and to single-choice fields while no mapped label applies. Seam: a single-choice label field should be left to the sync.
- B: keep an unmapped choice and warn. Not chosen; the field would then disagree with GitHub.

### 5. The guide
- **A (recommended):** a section before "Set up" on what the sync overwrites. Step 3 creates the folders, downloads with `curl` to the name that the other commands use, makes the file executable, and names the settings to switch on. Step 4 commits both files. The release rule is given in full. A test runs the guide's setup commands in an empty folder with stand-in programs. Seam: who copies only the commands still gets a config that syncs nothing, which is the safe default.
- B: `inspect` prints a config with the sync on, or creates folders itself. Less to read, but a first run could write more than the reader chose.

## Risks / Trade-offs

- If GitHub leaves `state` or `labels` out of an issue event, that run fails. It is visible, and the daily full sync, whose data must have them, repairs it.
- One damaged item stops a full sync. That is already so for a missing number, and a partial sync would look like deleted issues.
- The download steps cannot be tried before the first release.

## Migration Plan

None: nothing has been released, and no stored data changes.

## Open Questions

None beyond the decisions. Decision 2 goes further than the review, so it needs the owner's ruling: recommended A, all three kinds; alternative B, issues only.
