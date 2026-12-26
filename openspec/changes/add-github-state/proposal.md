# Read GitHub milestones, issues and releases

Approved-by: Coby Leuschke (2026-12-26) sha256:5eb70e1e4f44

## Decisions you are making by approving

Approving accepts the recommended option of each decision unless you name another.

- **Milestone progress matches GitHub's own milestone page.** GitHub counts pull requests as well as issues there, so a merged or abandoned pull request in a milestone moves its percentage in Asana too.
- **Events the tool does not handle do nothing, and the run stays green.** This includes an issue being deleted or moved to another repository, and a release being edited or deleted: Asana shows those only after a full sync. A damaged event file still fails the run.
- **An event run trusts the event for the issue itself.** Only the milestone's counts are read fresh. Re-running an old workflow run can therefore put an old title or status back until the next event on that issue or the next full sync.
- **A full sync reads every published release, however old.** Drafts are left out and pre-releases are marked as such. A version tag pushed without a GitHub release is not seen.
- **If GitHub fails or limits a request, the run fails and nothing is synced.** The tool does not retry. You re-run it, or the next full sync catches up.
- **The repository's name comes from GitHub, not from what was typed.** Typing it with different capitals would otherwise create a second copy of every task. It costs one extra request per full sync.

## Why

Issue #3. The planner (#4) and the event and full-sync commands (#5) need GitHub's state in one plain form, whether it came from an event or from the API.

## What changes

- `internal/github`: plain types for a repository's milestones, issues and releases.
- A parser for the milestone, issue and release events issue #3 lists.
- A read-only client that loads a whole repository, or one milestone's current counts.
- No new dependency.

## Not in this change

- Any command: nothing a user runs changes until #5.
- Filters, matching releases to milestones, and what happens in Asana to items that disappear (#4).

## Track

`design`: it adds spec requirements.
