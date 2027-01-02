# Add the event and reconcile commands

Approved-by: Coby Leuschke (2027-01-02) sha256:f44842ed8751

## Decisions you are making by approving

Approving accepts the recommended option of each decision unless you name another.

- **A run stops at the first change that fails, except for blocking links.** It reports what it already changed and fails, and the next run carries on from there. If Asana refuses a link, for example because two tasks would block each other, the run still makes the other links and then fails, so one bad link cannot hold up the rest.
- **When GitHub cannot find a milestone that an event names, the run does a full sync.** GitHub says "not found" both for a deleted milestone and for one the token may not see. Without this, a token with too few rights would mark milestones as finished in Asana. A deletion that GitHub reports as such is trusted and handled directly.
- **A published release always starts a full sync,** because its event does not say which milestones exist.
- **Preview and output.** A preview reads both sides, lists what would change and writes nothing. The normal and the machine-readable output list the changes made, also when a run fails halfway. Warnings do not fail a run.
- **The run page on GitHub gets a short table:** milestones and issue tasks created, updated and unchanged, with any warnings and errors below it. "Unchanged" counts the repository's other tasks in the project, also in a run for a single event. If the table cannot be written, the run warns but does not fail.
- **The Asana token is removed from everything the tool prints,** the table on the run page included.
- **Neither this pull request nor v0.1.0 waits for a check against real Asana.** You waived it on 2027-01-02. The first sync of a real project is then the first time any of this meets Asana, and a fault found there is fixed afterwards. Issue #15 (v0.2.0) adds a simulated Asana and does not hold up v0.1.0 either. The alternative is the earlier plan: you run the check in an empty project before the merge.

## What stays unproven

Nothing has run against live Asana; every test uses a local stand-in written from its documentation. Not known:

- whether a new task lands in the section it is created with. If not, it sits in the wrong section until the next run;
- whether Asana's lists show a change at once. If they lag, a run started right after another can create a task twice;
- how Asana answers a link that would make two tasks block each other. If it does not refuse it in the way we expect, one bad link can hold up the links after it;
- whether real names and IDs come back as we expect, so that a second run changes nothing.

The simulated Asana of #15 will not prove these either: it too is built from the documentation. Only a run against a real project does.

## Why

Issue #5. The clients and the planner exist, but no command uses them yet.

## What changes

- `gh-asana-sync event` for a single GitHub Actions event, and `gh-asana-sync reconcile` for a whole repository. Both take a config, a preview switch and a machine-readable switch.
- `internal/sync`: the part that makes the planned changes, in order.
- A small addition outside the issue's listed files: `internal/asana` tells a refused request from a failed one.
- No new dependency and no new setting.

## Not in this change

- The action, the release build and the setup guide (#6).
- Protection against two runs at once: both could create the same task. #6 must run them one at a time and without dropping waiting ones.

## Track

`design`: it adds spec requirements and commands that adopters run.
