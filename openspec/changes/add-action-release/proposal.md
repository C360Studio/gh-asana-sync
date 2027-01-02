# Add the GitHub Action, the release build and the setup guide

Approved-by: Coby Leuschke (2027-01-02) sha256:0b9d7988b04c

## Decisions you are making by approving

Approving accepts the recommended option of each decision unless you name another.

- **The action runs the version that the workflow names.** A workflow that names a release gets that release's program. One that names a branch or a commit gets the program built from that code, which takes longer. Nobody is upgraded without asking, unless they choose to follow the newest release. If a release's program is missing, damaged or not made for the machine, the run fails and syncs nothing. Programs are built for Linux and macOS, as the issue lists, so a Windows runner cannot use a release.
- **New since your approval: the macOS programs use the libraries that come with macOS.** The issue and the approved text promise programs that need no libraries at all. That holds for Linux. Apple does not support it on macOS, so there the promise becomes: nothing beyond what every Mac already has. Nobody has to install anything either way. The alternative is to release no macOS programs; macOS runners would then have to build from source every time.
- **The action picks the kind of sync from the event.** Changes to issues, milestones and releases sync what changed. Everything else, such as a schedule or a manual start, syncs the whole repository. A mistyped setting fails the run, so that a mistyped preview can never write.
- **Workflows hand over only the Asana token.** The action takes GitHub's own token from the job by itself.
- **Syncs of one repository into one Asana project run one at a time, and up to 100 wait.** GitHub cancels any beyond that; the daily full sync makes up for them.
- **Two repositories that share an Asana project are not kept apart.** GitHub can only queue runs within one repository. Each repository still gets its own tasks, never twice, but two that start at the same moment with the same milestone title can each create a section with that title. The guide says to do first syncs one repository at a time and to give each its own daily time. If you accept this, I open an issue for it in v0.2.0 and the guide names it. The alternative is one central workflow that syncs all repositories in turn: it needs a GitHub token with access to all of them and reacts more slowly.
- **The example does a full sync once a day, and on request with a preview as the default.** More often costs more Actions minutes; less often leaves missed changes longer.
- **Pushing a version tag publishes the release at once,** if the tagged code is on the main branch. New since your approval: the tag must be a full version, such as 1.2.3 with a "v" in front, optionally with a release candidate or build suffix. Any other tag that starts with "v" publishes nothing and its run fails. Before, a short tag such as "v1" would have been published, but the action would not have recognized it. The push is then your release decision, and there is no second step. The alternative is a draft that you publish by hand; until then, workflows that name the new version fail.
- **Every pull request builds the release without publishing it and runs the action once without contacting Asana.** Both become part of the required check, which gets a few minutes slower.

## What the guide says plainly

Nothing has run against live Asana yet; you waived that check for v0.1.0 on 2027-01-02. The guide says so before the first step, and advises a preview first and then a first sync into a project that is easy to clean up.

## What stays unproven at the merge

- Downloading a real release: none exists until you publish one. A local stand-in tests it until then.
- Whether the example's permissions are enough in a private repository. This repository is public, so a run here cannot show that. A preview in a private repository does.
- Everything #5 listed about live Asana.

## Why

Issue #6. The commands work, but no other repository can use them yet.

## What changes

- `action.yml`, with the inputs `config`, `mode`, `dry_run` and `version`.
- `.goreleaser.yaml` and `.github/workflows/release.yml`; two more steps in `ci.yml`.
- `README.md` with the setup guide and a workflow to copy, and `examples/asana-sync.yaml`.
- One Go test file, outside the issue's listed files. No change to the program and no new Go dependency.

## Not in this change

- The release itself: pushing the first version tag stays with you.
- The simulated Asana (#15), signed releases, and a listing in GitHub's Marketplace.

## Track

`design`: it adds spec requirements and an action that other repositories run.
