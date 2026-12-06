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

## Current Scope
Currently (as of Dec 5 2026):
- only for Claude Code
- Built/tested/developed for Linux/MacOS or WSL on Windows
- Only built, NOT tested for windows