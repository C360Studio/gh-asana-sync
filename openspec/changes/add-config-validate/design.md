# Design: config schema and validate

## Context

Opened at `f0886be`:

- No Go exists: no `go.mod`, `cmd/`, `internal/` or `.github/` in `git ls-files`.
- `Taskfile.yml:7` holds the place for `go vet` and `go test -race`; `Taskfile.yml:8-10` are the ateam checks.
- `LICENSE:1` is already MIT, so that deliverable is met.
- `.gitignore:1-37` does not ignore a binary built at the repository root.
- `openspec/specs/` is empty; this change adds the first capability, `config`.
- `ateam review gate 8` fails today with `no rule in force on main requires Required; rules found: []`.
- `gh api repos/C360Studio/gh-asana-sync` reports `allow_auto_merge: false`.

Probed with yaml.v3 v3.0.1 and its fork v3.0.6, with identical output:

- An unquoted numeric GID decodes into a Go `string` unchanged, so adopters need no quotes.
- Unknown and duplicate keys are errors with `KnownFields(true)`, and all are reported in one pass.
- A second YAML document is silently ignored unless the loader looks for it.
- An empty file returns `io.EOF`.

## Goals / Non-Goals

**Goals:** one strict loader that every subcommand uses; all rule violations reported in one run; the same messages for people and scripts.

**Non-Goals:** network checks, filter evaluation, config migration, a generated JSON Schema.

## Decisions

### 1. Required fields

- **A (recommended):** require `version`, `asana.workspace_gid`, `asana.project_gid` and `mappings.correlation_field_gid`. Other mappings are optional, but complete once present: `repo_field` needs both GIDs; `status_field` needs its field, open and closed GIDs, and `in_progress_label` and `in_progress_option_gid` come together or not at all; each `label_fields` entry needs its field GID and at least one label. Cost: #4 must skip absent mappings.
- B: require every mapping. Simpler for #4, but an adopter must create every custom field before a first run. Loosening later is possible; tightening A later breaks configs.

The correlation field cannot be optional: #4 finds existing tasks only by it, so without it each run would create duplicates.
Adopter seam: do nothing and an omitted mapping is not synced.

### 2. Absent filters

- **A (recommended):** `filters.issues` absent (or blank) means no issues sync; `issues: {}` means all do. `sync_milestones` and `sync_releases` default to false. The loader keeps absent and empty distinct with a pointer.
- B: absent means every issue syncs. A minimal config would then fill an Asana project with a repository's whole issue history, which is slow to undo.

Adopter seam: do nothing and nothing syncs; the setup guide in #6 must show the switches.

### 3. Unknown and duplicate keys

- **A (recommended):** reject them. A mistyped `exclude_label` would otherwise sync the issues it was meant to keep out.
- B: ignore or warn. Lets an old binary read a newer config, but `version` exists for that.

`version` is checked before the strict decode, so an unknown version yields that one error, not a list of unknown keys. A second document in the file is also an error.

### 4. GID format

- **A (recommended):** ASCII digits only. Catches a pasted field name or an unedited placeholder. Asana documents GIDs only as strings, so this relies on what it issues today; the fix would be one function.
- B: any non-empty string. Never wrong, but those mistakes surface as API errors in a later run.

### 5. Label comparison

- **A (recommended):** case-insensitive, for include/exclude overlap and for duplicate labels within one `label_fields` entry, where two spellings of one label could map to different options. Blank labels are errors. #4 must compare the same way.
- B: exact. Misses overlaps that GitHub treats as the same label.

### 6. Output and exit codes

- **A (recommended):** `errors` is an array of strings, each `<path>: <problem>`, and `[]` when valid. Exit 0 valid, 1 invalid or unreadable config, 2 command-line misuse. With `--json`, an unreadable file is still reported as JSON. `--config` defaults to `.github/asana-sync.yaml`, the default #6 names.
- B: `errors` as `{path, message}` objects. Better for tools, but none reads them today, and moving to it later breaks any script that does.

### 7. YAML library

- **A (recommended):** `go.yaml.in/yaml/v3`, the YAML organization's fork, with the same API; v3.0.6 is current and pushes continue. Departs from the issue's wording.
- B: `gopkg.in/yaml.v3`, as the issue says. Its repository is archived, last pushed 2025-04-01, so a parser vulnerability would get no fix there.

### 8. CI job name

- **A (recommended):** one job named `Required`, running on pull requests and pushes to `main`, read-only token, actions pinned by commit. It is the check name `ateam review gate` looks for.
- B: a descriptive name. The gate would then need `--required-checks` on every run.

CI does not run the ateam checks; issue #1 asks for vet and test only.

## Risks / Trade-offs

- Decode errors come from the library and give a line number, not a setting path. When decoding fails, rule checks are skipped, so a second run may show more errors.
- Requiring digits and rejecting unknown keys are both strict on purpose; loosening either later breaks no config.

## Migration Plan

None: no config file or release exists. Rollback is reverting the pull request.

## Open Questions

None beyond decisions 1 to 8, each of which needs the owner's ruling; the recommended answer is option A in every case.
