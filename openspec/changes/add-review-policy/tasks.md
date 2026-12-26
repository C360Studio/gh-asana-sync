# Tasks

- [ ] 0. Owner approves the proposal. Hold: OPEN-Q proposal awaits owner approval
- [ ] 1. `.agents/review-policy.json`. Premise: absent, so `ateam review compare` prints `skipped: no policy`. Check: `jq` shows tiers and bands equal to ateam v0.7.1's; `ateam doctor --check` passes and names no file of this repository as unranked; in a scratch clone with the policy on `origin/main`, compare passes claude opus against codex astra, fails it against codex sol, and `ateam review request --dry-run` lists reviewers.
- [ ] 2. `.agents/hosts/herdr.toml`. Premise: no `.agents/hosts/`. Check: SHA-256 equals the file at ateam tag v0.7.1.
- [ ] 3. `.github/workflows/merge-check.yml`: awaiting probe and `Merge check` jobs, base-commit checkout, Go 1.26.4 named explicitly because ateam v0.7.1 needs it, actions pinned by commit, read-only token. Premise: no such workflow. Check: on this pull request the job is skipped and renamed as a draft, absent while awaiting review, and passes once the review is recorded.
- [ ] 4. `.github/workflows/ci.yml`: `Required` installs ateam v0.7.1 and Task and runs `task verify` with full history. Premise: PR #8 creates the file with `go vet` and `go test -race` only. Check: `Required` is green on this pull request and its log shows the three ateam checks. Hold: BLOCKED until PR #8 merges
- [ ] 5. Archive this change after the approving review record. Check: `ateam state spec-check` passes.
