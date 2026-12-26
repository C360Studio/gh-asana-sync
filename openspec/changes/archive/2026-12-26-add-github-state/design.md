# Design: GitHub events and state

## Context

Opened at `5b1ac1f`:

- `internal/` holds only `config`; `git log -S'internal/github'` finds nothing, so all of this is new.
- `go.mod:5` has one dependency, the YAML library; issue #3 asks for the standard library only.
- `internal/config/config.go:39` says labels compare with `strings.EqualFold`, so this package keeps label names as GitHub gives them.
- `openspec/specs/` has one capability, `config`; this adds `github`.
- Callers: #4 reads the types, #5 calls the parser and the client. Neither exists yet.

Checked against the live API and GitHub's published OpenAPI description and webhook examples on 2026-12-26:

- Milestone counts include pull requests: `grafana/grafana` milestone 607 reports 2 closed, which are 1 issue and 1 pull request.
- `demilestoned` carries the removed milestone at the top level, while `issue.milestone` is already null.
- Every `due_on` sampled in four public repositories falls between 00:00 and 08:00 UTC, so its UTC date is the date someone picked.
- The issue list pages by cursor (`after=`), so the next page can only come from the `Link` header.
- The release list has no bare tags, and shows drafts only to tokens with push access.
- A repository name in the wrong case is accepted, and the reply gives the right one. A renamed repository answers 301.

## Goals / Non-Goals

**Goals:** one set of types for both sources; a complete snapshot or an error, never part of one.

**Non-Goals:** writes, caching, GraphQL, a command, choosing which milestone a release completes.

## Shape

```go
type Milestone struct { Number int; Title, URL string; Closed bool; DueOn string /* YYYY-MM-DD or "" */; OpenIssues, ClosedIssues int }
type Issue     struct { Number int; Title, URL string; Closed bool; Labels []string; Milestone int /* 0 is none */ }
type Release   struct { Tag, Name, URL string; Prerelease bool }
type RepoState struct { Repo string; Milestones []Milestone; Issues []Issue; Releases []Release }
type EventEnvelope struct { Name, Action, Repo string; Milestone *Milestone; Issue *Issue; Release *Release }

func ParseEvent(name string, payload []byte) (env EventEnvelope, handled bool, err error)
func (c *Client) State(ctx context.Context, repo string) (*RepoState, error)
func (c *Client) Milestone(ctx context.Context, repo string, number int) (*Milestone, error)
```

On an issue event, `EventEnvelope.Milestone` is the milestone whose counts changed: the removed one for `demilestoned`, else the issue's own. #5 passes its number to `Client.Milestone`. A missing milestone returns an error matching `ErrNotFound`, so #5 can tell one deleted while the run was queued from an outage.

## Decisions

### 1. What progress counts

- **A (recommended):** the milestone's own `open_issues` and `closed_issues`, as issue #3 says. One request per event, and the figure matches GitHub's page.
- B: count issues only, from the issue list. An event would have to page through the milestone's issues, and Asana would disagree with GitHub.

Adopter seam: do nothing and pull requests in a milestone count towards it, though they never become tasks.

### 2. Events outside the list

- **A (recommended):** `handled` is false and there is no error for any event or action issue #3 does not list. A workflow with a bare `on: issues` also receives `assigned`, `pinned` and others, which must not turn runs red.
- B: also handle issue `deleted` and `transferred`. Two more action names and fixtures here; #4 would need a rule for closing the task. Until then such a task stays open and keeps blocking its milestone.
- C: fail. Finds a wrong workflow sooner, but every adopter must list action types exactly.

A listed event whose payload is not JSON, or lacks its repository, number or tag, is an error: it would otherwise become a task with no identity. Full sync repairs A only if #4 handles issues missing from the snapshot; #4 must be told.

### 3. Age of event data

- **A (recommended):** take the issue from the payload and only the counts live, as issue #3 says.
- B: re-read the issue too. One more request and about ten lines; a re-run or delayed run could then never write old values. Can be added later without changing the types.

### 4. Which releases

- **A (recommended):** every page of `/releases`, without drafts, with `Prerelease` kept for #4 to judge.
- B: only the newest page or the latest release. Fewer requests, but a milestone completed by an older release would look incomplete once that release left the window.
- C: A plus the tag list. #4 speaks of a "matching tag/release"; this covers tags with no release, for one more paged list on every full sync.

### 5. Failures and limits

- **A (recommended):** no retry. The error names the request, the status and, for a rate limit, when to try again. `State` returns nothing on any failure, because #4 would read missing issues as gone.
- B: retry server errors and short rate limits a few times, as #2 does for Asana. About 30 lines and timing tests. A failed read leaves nothing half-written, so retrying matters less here than for writes.

### 6. Repository name

- **A (recommended):** `State` reads `/repos/{repo}` first and uses its `full_name`. #4 finds tasks by a key that contains this name, so a second spelling would duplicate all of them.
- B: use the name as given. One request fewer; safe inside Actions, not for a typed `--repo`.

## Risks / Trade-offs

- **Renaming a repository** changes the key in every task whichever option is chosen, so the next sync would duplicate them. The key format comes from issue #1; #4 should settle this.
- **The snapshot is not one instant.** Issues are read before milestones and oldest first, so a milestone added meanwhile is still found and edits do not shift pages. A count may be one off until the next run.
- **The token** goes only to the configured API address: a next-page link to another scheme or host is an error, and Go drops the header on a redirect to another domain. Each request has a time limit.
- **API version** is pinned to `2022-11-28`, the version GitHub uses when none is sent, supported until at least March 2028. GitHub Enterprise Server is untested.
- I did not confirm whether deleting a milestone also sends `demilestoned` for its issues; `ErrNotFound` covers it either way.

## Migration Plan

None: nothing calls this package yet. Rollback is reverting the pull request.

## Open Questions

None beyond decisions 1 to 6, each of which needs the owner's ruling; the recommended answer is option A in every case.
