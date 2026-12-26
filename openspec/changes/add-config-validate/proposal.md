# Add the sync config file and its validate command

Approved-by: Coby Leuschke (2026-12-26) sha256:b621491080be

## Decisions you are making by approving

Approving accepts the recommended option of each decision unless you name another.

- **What a config must contain.** Every config names its workspace, its project and the field that links a task to its GitHub item. Every other mapping may be left out, and that field is then not synced; a mapping that is started must be finished.
- **Leaving out the issue filter means no issues sync.** Issues sync only when the config has an issue filter section, even an empty one. Milestones and releases sync only when switched on.
- **Mistyped settings are errors.** A setting name the tool does not know fails validation instead of being ignored. A config written for a newer tool therefore fails on an older one.
- **IDs must be digits.** Pasting a field's name, or leaving a placeholder in, fails validation. If Asana ever issues IDs with letters, the tool needs a release before they work.
- **Labels ignore upper and lower case.** This is how GitHub treats them, so including "Bug" and excluding "bug" is reported as an overlap.
- **Errors are plain sentences.** The machine-readable output lists the same sentences people see, each starting with the setting's location. Scripts can tell pass from fail but would have to parse text to learn more.
- **Bad config and bad command line exit differently.** A script can tell a config that needs fixing from a mistyped command.
- **A maintained YAML library replaces the one the issue names.** The named library was archived by its authors in 2025. The replacement is the YAML organization's continuation of the same code.
- **The build check is named so the merge gate can require it.** You still have to turn that requirement on in the repository settings.

## Why

Issue #1. Every later piece (#2 to #6) reads this config, and nothing in the repository can build or test Go yet.

## What changes

- A Go module with one dependency, and a `gh-asana-sync` command with a `validate` subcommand.
- `internal/config`: the version 1 schema, a strict loader and its validation rules.
- `.github/workflows/ci.yml`: `go vet` and `go test -race` on pull requests and `main`.
- `task verify` gains the same two commands. `LICENSE` is already MIT and does not change.

## Not in this change

- Any call to Asana or GitHub: whether an ID exists is not checked here.
- Applying the filters and mappings (#4), `inspect` (#2), the action and the setup guide (#6).

## Track

`design`: it adds spec requirements, and adopting repositories write the config file by hand.
