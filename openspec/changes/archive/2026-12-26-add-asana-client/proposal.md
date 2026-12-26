# Add the Asana client and the inspect command

Approved-by: Coby Leuschke (2026-12-26) sha256:cb7b03e9589c

## Decisions you are making by approving

Approving accepts the recommended option of each decision unless you name another.

- **A create that fails halfway is not repeated.** When Asana reports a server fault, or the connection drops, while a task or section is being created, the run stops with an error, because repeating it could make a duplicate. The next run sees what exists and carries on. Reads, updates, moves and dependency changes are repeated automatically. This is narrower than the issue, which asks for retries on every server fault.
- **Waiting has a limit.** When Asana says to slow down, the tool waits as long as Asana asks, up to two minutes at a time and a few tries per request. Beyond that the run fails instead of holding a build machine.
- **A project is read completely or not at all.** If any page of a project fails to load, the run fails. Working from half a project would create duplicates of the tasks it did not see.
- **Updates change only what they name.** Anything people edit in Asana that the tool does not manage stays as they left it.
- **Inspect does not guess your fields.** It fills in the workspace and project, switches every sync off, and lists the project's sections, fields and options as comments to copy from. The one required field is left as a marked blank, so checking the file fails until you choose it.
- **Inspect writes a config only on success.** Any failure, including a missing token, goes to the error output and leaves the normal output empty, also when machine-readable output was asked for.

## Why

Issue #2. The planner (#4) needs a full picture of the Asana project, the executor (#5) needs the writes, and adopters cannot fill in a config without looking up IDs that Asana's own screens do not show.

## What changes

- `internal/asana`: a client over Go's standard HTTP library, with no new dependency.
- `gh-asana-sync inspect --project GID [--json]`, reading the token from `ASANA_PAT`.
- Tests use a local server only; nothing calls Asana.

## Not in this change

- Deciding what to write (#4) or running the writes (#5).
- Creating custom fields or options; adopters do that in Asana.
- Parallel requests.

## For later issues

Asana allows a task at most 30 dependencies and dependents combined. Issue #4 makes every issue in a milestone a dependency of its milestone gate, so a milestone with more than 30 issues would fail there. This change does not work around it; #4 needs a ruling on it.

## Track

`design`: it adds spec requirements and a command adopters run.
