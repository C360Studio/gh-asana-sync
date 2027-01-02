# Fix what the whole-repository review found before v0.1.0

Approved-by: Coby Leuschke (2027-01-02) sha256:e684cf1741ed

## Decisions you are making by approving

Approving accepts the recommended option of each decision unless you name another.

- **A full sync started by a workflow finds its repository by GitHub's permanent number, not by its name.** Today, if a repository is moved after the run starts and another one takes its name, the run copies the other repository's work into your Asana project. After the change it always syncs the repository that started it, or fails if it cannot read it. Typing a repository's name on the command line works as before.
- **A sync that gets incomplete data from GitHub fails and writes nothing.** Today a missing title, state, label list or milestone is read as "empty", and the sync empties names, moves tasks and removes links. The review found this for issues. I found the same for milestones and releases: a milestone without its title empties the names of its section and its Asana milestone, and a release that does not say whether it is a pre-release completes a milestone. I recommend one rule for all three. The alternative is issues only, which leaves those two open. One damaged item then stops the whole run, and the next run tries again. Nobody has seen GitHub send such data, but its published description of issue events does not promise the state and the labels. If GitHub ever left them out, that event's run would fail visibly and the daily full sync would catch up.
- **The sync keeps removing links that people make between synced issues and milestones of the same repository,** unless the issue is one that the sync itself links to that milestone. You ruled this on 2027-01-02. The specification promised the opposite and is corrected. Every other link that people add stays.
- **In a label field that allows one choice, a mapped GitHub label replaces what a person picked, and removing the label empties the field.** You ruled this too, and the specification is corrected. Without a mapped label, a choice that the config does not mention stays. Fields that allow several choices keep the choices that the config does not mention, as now.
- **The setup guide says what the sync overwrites before its first step,** and a requirement keeps it there. The guide also gets commands that work in a new repository, says which settings switch the sync on, says to commit both files, makes a downloaded program runnable, and gives the real rule for releases. The config that the tool prints still has everything switched off.

## Findings

I reproduced all six findings of this issue at `cb5ec32`, with the repository's test fixtures or, for the guide, by following it. None is wrong. Two are wider than reported:
- Finding 2 also covers milestones and releases, as above.
- Finding 7: no release exists yet, so the steps for a downloaded program follow from the release's file names. They cannot be tried before the release.

## Why

Issue #18. The first release is the first version that other repositories run, so wrong promises and avoidable damage should be out of it.

## What changes

- `cmd/gh-asana-sync/sync.go`, `internal/github/github.go` and `internal/github/event.go`, with their tests.
- `README.md` and comments in `examples/asana-sync.yaml`, with a test of the guide's commands.
- Two planner tests for the behavior that stays. The planner itself does not change.
- The specs `github`, `sync-commands`, `planner` and `action`.
- No new dependency, setting or command, and no change to `action.yml`.

## Not in this change

- Protecting links and choices that people make by hand, which you were offered and did not choose.
- Findings 5, 6 and 8: #19, #20 and #21 in v0.2.0.
- The release itself.

## Track

`design`: it adds requirements and touches four capabilities.
