# Add the review policy, host manifest and merge check

Approved-by: Coby Leuschke (2026-12-26) sha256:a13d8a3f92de

## Decisions you are making by approving

Approving accepts the recommended option of each decision unless you name another.

- **Who approves proposals ("hold my beer").** Recommended: leave it off, so proposals, developer questions, milestone order and third rejected reviews keep coming to you. The alternative is on: a second AI run rules on them instead. See the open question below.
- **Every code change needs a reviewer from another AI provider.** Work by Claude must be reviewed by Codex or Gemini, on a model and effort at least as strong. Once you make the merge check required, code cannot merge while no such reviewer is available.
- **New models must be added by hand.** A model missing from the list cannot review, or be reviewed by, a listed one until a pull request adds it.
- **The coordinator starts reviewers itself.** You are not asked before each review run, which uses your paid plans. The launch instructions are for the herdr app only.
- **An open flaky-test issue blocks every merge.** This holds once the merge check is required, until the issue is closed.
- **A change to the merge check is judged by its own new version.** GitHub works this way for public repositories. Until a separate owner-approval check exists, review is the only guard on such a change.

## Open question (needs your ruling)

Should hold my beer be on?

- **A (recommended): off.** The harness normally keeps changes to the review rules for you even when it is on, but it recognises them through a script this repository does not have. Turned on today, a judge could approve loosening the merge gate. The proposals still to come (#2 to #6) also set behaviour adopters will depend on. Cost: you answer each one.
- B: on, as in ateam's own policy. Fewer interruptions; you give up the first look at product decisions, and the gap above stays open until that script is added. Switching later is a one-line pull request.

## Why

Issue #9. Without a policy, model strength is never compared and no reviewer can be suggested.

## What changes

- `.agents/review-policy.json`: the tiers and effort bands of ateam v0.7.1, `cross_provider: true`, `review_launch: agent`, and no `hold_my_beer` key under option A.
- `.agents/hosts/herdr.toml`: a byte-for-byte copy from ateam v0.7.1.
- `.github/workflows/merge-check.yml`: installs ateam v0.7.1 and runs `ateam review gate` in a checkout of the base commit, on `pull_request`.
- `.github/workflows/ci.yml`: `Required` runs `task verify`, only after PR #8 merges.

## What can be proven before merge

ateam reads the policy from `main`. On this pull request `ateam review compare` still skips and `ateam review request` lists nobody, so those two gates of the issue are shown in a simulated merge first and confirmed on `main` afterwards.

## Owed by you after merge

- Make `Merge check` a required check on `main`, or tell the coordinator to.
- Run `codex` once in the checkout that launches reviews and approve its hooks; until then a Codex reviewer is refused.

## Not in this change

An owner-approval check for gate files, a pinned ateam version for local machines, and launch files for other hosts.

## Track

`quick`: no spec requirement, exported surface, boot path or durability change, and this repository has no `scripts/gate-files.sh`, so no gate files.
