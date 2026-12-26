# Tasks

- [x] 0. Owner approves the proposal and design.
- [x] 1. `internal/github` types and `ParseEvent`. Premise: no `internal/github` at `5b1ac1f`; `design.md` decisions 2 and 3. Check: table tests over `testdata/events/*.json` cover every listed action, an unlisted action and event, and damaged payloads. Fixtures are GitHub's public example payloads (`octokit/webhooks`, MIT, credited beside them), trimmed; an action with no example is adapted from its nearest one and marked so.
- [x] 2. `Client.State`. Premise: decisions 4 to 6. Check: `httptest.Server` tests cover several pages of each list, pull requests left out, drafts left out, the name's spelling, a failure on a later page returning no state, a next link to another host, and cancellation.
- [x] 3. `Client.Milestone`. Premise: decision 1. Check: tests cover fresh counts, a missing milestone and a rate limit.
- [x] 4. Mutation results and whether generated checks are used, recorded on the pull request. Check: `task verify` passes on a clean tree and `Required` is green.
- [x] 4.1. Review round 1: find the next page in any `Link` field. Premise: `Header.Get` reads only the first. Check: `TestNextPageLink`.
- [x] 4.2. Review round 1: reject null, trailing data and items without identity in every reply. Premise: these decode without an error. Check: `TestStateIsAllOrNothing`, `TestStateEmptyRepository`, `TestMilestone`.
- [x] 4.3. Review round 1: a `milestoned` or `demilestoned` event must name its milestone. Premise: the approved scenario "Issue leaves a milestone". Check: `TestParseEventMilestoneChange`.
- [x] 4.4. Review round 2: reject a draft in a `published` event, and set only the event's own kind of item. Premise: the draft exemption in the release check suits lists, which drop drafts. Check: `TestParseEventDamaged`, `TestParseEventSetsOnlyItsKind`.
- [ ] 5. Archive this change after the approving review record. Check: `ateam state spec-check` passes.
