# agent-dash

A terminal dashboard for monitoring coding agents such as Claude
Code while they work on a project.

> **Status: early development.** Not yet released.

## Run

Requires Go 1.26 or later.

```sh
make build                 # builds bin/agent-dash
cd path/to/your/project
/path/to/agent-dash/bin/agent-dash
```

Or point it at a project without changing directory:

```sh
bin/agent-dash --project-dir path/to/your/project
```

## Setup
agent-dash reads your agent's local data folder, which for Claude Code is
`~/.claude`. On first run it finds this folder and asks you to confirm it. If
yours is somewhere else, or detection fails, point it there yourself:

```sh
bin/agent-dash init --agent-home path/to/.claude
```

The choice is saved, so you only do this once. Press `q` to quit; the keys are
listed at the bottom of the screen.

Run `bin/agent-dash -h` for all flags.

## Reviewing changes

Press `enter` on an agent to open its detail view, move to a file with `j`/`k`,
and press `enter` again to see its diff:

- **Recorded edits**: what the agent changed, one block per tool call, with the
  prompt it was working on. Each edit shows at most 200 lines.
- **No recorded edit** (a probable or user/other change): the file's on-disk
  diff against `HEAD`, marked as possibly including changes by others.

Diffs are held in memory only and never written to disk.

## Develop

```sh
make help     # list targets
make check    # vet, tests (with -race), gofmt and go.mod checks
```

## Dashboard Screenshots
Dashboard:
![image](./images/readme/dashview.png)
Detail View:
![image](./images/readme/detailview.png)
![image](./images/readme/fileview.png)
## Current Scope
Currently (as of Dec 5 2026):
- only for Claude Code
- Built/tested/developed for Linux/MacOS or WSL on Windows
- Only built, NOT tested for windows