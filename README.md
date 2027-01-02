# gh-asana-sync

Syncs the milestones, releases and issues of a GitHub repository into an Asana project, as a GitHub Action or from the command line. It goes one way: GitHub is the source, and Asana follows.

- Each open milestone becomes a milestone in Asana, `[Gate] <repository>: <title>`, in a section of its own, with its due date and progress.
- Each open issue that passes your filter becomes a task in that section and blocks the milestone until it is closed (at most 20 at a time).
- A milestone is completed when it is closed on GitHub, or when a release whose tag matches its title is published ([the exact rule](#good-to-know)).

Running it again changes only what differs. It deletes no task and no section, but it does [overwrite some manual changes](#what-the-sync-overwrites).

> [!WARNING]
> **Nothing has run against live Asana yet.** All tests use a local stand-in written from Asana's documentation. Do a [dry run](#5-preview) first, then make the first real sync into a project that is easy to clean up, such as a new, empty one. Not known yet:
>
> - whether new tasks land in the right section at once, or only on the second run;
> - whether a run started right after another can create a task twice;
> - how Asana answers a link that would make two tasks block each other.

## What the sync overwrites

GitHub decides, so the next sync undoes some changes that people make in Asana:

- **Links between synced issues and milestones.** If you make a synced issue block a milestone that it does not belong to on GitHub, the sync removes that link. It also removes links above its limit of 20 issues for each milestone. To block a milestone with something else, use a task that the sync did not create: the sync keeps those links.
- **The option in a single-select label field.** When the issue has a label that your config maps, that label's option replaces the one you picked. When the label is removed, the field becomes empty, and your choice does not come back. Leave such a field to the sync, or use a multi-select field, where the options that your config does not mention stay.
- **The other synced values** of its tasks: name, completion, section, a milestone's due date, and the fields that you name in the config.

## Set up

You need an Asana plan with custom fields, and the right to add them to the project.

### 1. Create the custom fields in Asana

Add these fields to the project. If several projects or repositories will use them, create them for the whole workspace, so that the same fields and IDs serve every project.

| Field | Type | Needed |
| --- | --- | --- |
| GitHub key | Text | Yes. Only this tool may write it: it ties each task to its issue or milestone. |
| Repository | Single-select, one option for each repository | No |
| Progress | Number, best as a percentage | No |
| GitHub URL | Text | No |
| Status | Single-select, with options for open, closed and, if you want, in progress | No |
| Labels | Single-select or multi-select, with an option for each label | No |

The names are up to you. The config uses IDs.

### 2. Create a token

Create a [personal access token](https://developers.asana.com/docs/personal-access-token) in Asana. It can do everything its user can, so use an account that sees only what it needs. Save it in the GitHub repository as an Actions secret named `ASANA_PAT`.

### 3. Write the config

`inspect` only reads Asana. It prints a config to start from and lists the IDs of the project's fields and options. The project's ID is the long number after `/project/` in its address, or after `/0/` in older ones.

Install the program. With Go:

```sh
go install github.com/C360Studio/gh-asana-sync/cmd/gh-asana-sync@v0.1.0
```

If your shell then cannot find `gh-asana-sync`, add Go's install folder to your `PATH`: the one that `go env GOBIN` prints, or if it prints nothing, `$(go env GOPATH)/bin`.

Without Go, download it from the [releases](https://github.com/C360Studio/gh-asana-sync/releases) into a folder outside your repository. `<system>` is `linux` or `darwin` (macOS), and `<processor>` is `amd64` (Intel, AMD) or `arm64` (ARM, Apple silicon). The last line makes this terminal find it:

```sh
curl -fLo gh-asana-sync https://github.com/C360Studio/gh-asana-sync/releases/download/v0.1.0/gh-asana-sync_<system>_<processor>
chmod +x gh-asana-sync
export PATH="$PWD:$PATH"
```

Then, in the top folder of your repository and with `ASANA_PAT` set in your shell:

```sh
mkdir -p .github/workflows
gh-asana-sync inspect --project <project GID> > .github/asana-sync.yaml
```

Fill in the IDs. **The printed config syncs nothing until you switch it on** under `filters`:

- `sync_milestones: true` syncs milestones.
- `sync_releases: true` lets releases complete them. It needs `sync_milestones` too.
- `issues: {}` syncs every issue. Add conditions to sync only some.

[`examples/asana-sync.yaml`](examples/asana-sync.yaml) shows every setting. Then check the config:

```sh
gh-asana-sync validate
```

### 4. Add the workflow

Save this as `.github/workflows/asana-sync.yml`. Replace the number in `group` with your project's ID. Then commit both files, this one and `.github/asana-sync.yaml`, to the default branch: GitHub and the sync read them from there.

```yaml
name: Asana sync

on:
  issues:
    types: [opened, edited, closed, reopened, labeled, unlabeled, milestoned, demilestoned]
  milestone:
    types: [created, edited, closed, opened, deleted]
  release:
    types: [published]
  schedule:
    - cron: '17 4 * * *' # a full sync every day; pick your own time
  workflow_dispatch:
    inputs:
      dry_run:
        description: Show what would change and write nothing
        type: boolean
        default: true

# Two syncs at once can create the same task twice. One runs at a time, and the
# others wait instead of being dropped.
concurrency:
  group: asana-sync-1200000000000002
  queue: max

permissions:
  contents: read
  issues: read

jobs:
  sync:
    runs-on: ubuntu-latest
    timeout-minutes: 30
    steps:
      - uses: actions/checkout@v7
        with:
          # A release event would otherwise read the config of the tagged commit.
          ref: ${{ github.event.repository.default_branch }}
          persist-credentials: false
      - uses: C360Studio/gh-asana-sync@v0.1.0
        with:
          dry_run: ${{ inputs.dry_run || false }}
        env:
          ASANA_PAT: ${{ secrets.ASANA_PAT }}
```

The workflow starts syncing with the first change to an issue, a milestone or a release. To preview before that, leave out `issues`, `milestone`, `release` and `schedule` until step 6.

### 5. Preview

On the repository's **Actions** tab, run **Asana sync** by hand with the dry run on. It reads GitHub and Asana, lists what it would change and writes nothing.

### 6. Sync

Run it again with the dry run off. Then run it once more: the second run should change nothing. If you left out the other events, add them now.

## The action

| Input | Default | |
| --- | --- | --- |
| `config` | `.github/asana-sync.yaml` | The config file |
| `mode` | `auto` | `event` syncs what the event changed, and `reconcile` the whole repository. `auto` uses `event` for `issues`, `milestone` and `release`, and `reconcile` for everything else. |
| `dry_run` | `false` | `true` shows what would change and writes nothing |
| `version` | | The release to run: a tag, or `latest` for the newest. By default the one you use the action at. |

`ASANA_PAT` goes in the step's `env`. The action takes GitHub's token from the job by itself.

Used at a release tag, the action downloads that release's program, for Linux and macOS runners, and checks its checksum. Used at a commit or a branch, it builds the program from that code. A full commit SHA is the safest choice, because nobody can change what it points to.

## Good to know

- **Which release completes a milestone:** one whose tag equals the milestone's title, ignoring case and one leading `v`. Tag `v1.2.0` completes the milestones `v1.2.0` and `1.2.0`. The release's own name does not count, and neither do drafts and pre-releases. Both `sync_milestones` and `sync_releases` must be on.
- **Waiting runs:** GitHub keeps at most 100 and cancels the rest, for example after a bulk edit. The daily full sync makes up for them, and for events that arrive out of order.
- **Several repositories in one Asana project:** GitHub queues runs only within one repository. Two repositories that start at the same moment can each create a section with the same title ([#17](https://github.com/C360Studio/gh-asana-sync/issues/17)). Tasks are not doubled. Do the first syncs one repository at a time, and give each its own daily time. If it happens, move the tasks into one section and delete the other.
- **Releases published by a workflow:** GitHub starts no workflow for what another one does with `GITHUB_TOKEN`. Such a release syncs with the next full sync.
- **Quiet public repositories:** GitHub switches schedules off after 60 days without activity. You can switch the workflow on again on the **Actions** tab.
- **Logs:** in a public repository everyone can read them. They show titles from GitHub, and warnings can show names and IDs of Asana tasks.
