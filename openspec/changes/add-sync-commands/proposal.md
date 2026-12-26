# Add the event and reconcile commands

Approved-by: Coby Leuschke (2026-12-26) sha256:06f19fc93228

## Decisions you are making by approving

Approving accepts the recommended option of each decision unless you name another.

- **A run stops at the first change that fails, except for blocking links.** It reports what it already changed and fails, and the next run carries on from there. If Asana refuses a link, for example because two tasks would block each other, the run still makes the other links and then fails, so one bad link cannot hold up the rest.
- **When GitHub cannot find a milestone that an event names, the run does a full sync.** GitHub says "not found" both for a deleted milestone and for one the token may not see. Without this, a token with too few rights would mark milestones as finished in Asana. A deletion that GitHub reports as such is trusted and handled directly.
- **A published release always starts a full sync,** because its event does not say which milestones exist.
- **Preview and output.** A preview reads both sides, lists what would change and writes nothing. The normal and the machine-readable output list the changes made, also when a run fails halfway. Warnings do not fail a run.
- **The run page on GitHub gets a short table:** milestones and issue tasks created, updated and unchanged, with any warnings and errors below it. "Unchanged" counts the repository's other tasks in the project, also in a run for a single event. If the table cannot be written, the run warns but does not fail.
- **The Asana token is removed from everything the tool prints,** the table on the run page included.
- **The pull request waits for a check against real Asana before it is merged.** Nothing built so far has been tried there. It needs the steps from you listed below. The alternative is to merge without it and make the check a condition of the v0.1.0 release.

## What the live check needs from you

1. A new, empty Asana project used for nothing else, and your words naming it (name and ID) as one the tool may write to.
2. Three custom fields on it: a text field for the key, a percentage number field for progress, and a single-choice field with the options Open and Closed.
3. The commands run in your own shell, where `ASANA_PAT` is set. I give you the exact lines and a config file. Please do not send the token to me, in chat or in a file.
4. The output of those commands. It holds project names and IDs but not the token. Issues and the milestone come from this public repository, which is only read.
5. One edit by hand in Asana: make an issue's task wait for its own milestone, to see how Asana answers a circle.

Afterwards you can delete the project. The tool never deletes anything.

## Why

Issue #5. The clients and the planner exist, but no command uses them yet.

## What changes

- `gh-asana-sync event` for a single GitHub Actions event, and `gh-asana-sync reconcile` for a whole repository. Both take a config, a preview switch and a machine-readable switch.
- `internal/sync`: the part that makes the planned changes, in order.
- A small addition outside the issue's listed files: `internal/asana` tells a refused request from a failed one. If the live check finds a fault in placement or comparison, its fix also lands there or in the planner.
- No new dependency and no new setting.

## Not in this change

- The action, the release build and the setup guide (#6).
- Protection against two runs at once: both could create the same task. #6 must run them one at a time and without dropping waiting ones.

## Track

`design`: it adds spec requirements and commands that adopters run.
