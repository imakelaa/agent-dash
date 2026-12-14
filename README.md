# agent-dash

A terminal dashboard for monitoring coding agents such as Claude
Code while they work on a project.

## Features

- Live view of every agent working on one project, including agents in git
  worktrees.
- File and line changes attributed to the agent that made them.
- Tool calls: what ran, why, and whether it succeeded.
- Read-only and fully local. See [Privacy](#privacy).

## Install

agent-dash is a single binary with no dependencies. You don't need Go.
It runs on macOS and Linux.

- **macOS:** `brew install imakelaa/tap/agent-dash`
- **macOS and Linux, without Homebrew:** download a binary from the
  [latest release](https://github.com/imakelaa/agent-dash/releases/latest).
  See [Install from a downloaded binary](docs/install.md).
- **Windows:** not supported natively. Run the Linux binary inside WSL, next
  to Claude Code.
- **Latest development version:** see [Development builds](docs/edge-builds.md).
- **With Go:** `go install github.com/imakelaa/agent-dash/cmd/agent-dash@latest`.
  To build from a clone and contribute, see [CONTRIBUTING.md](CONTRIBUTING.md).

## Run

```sh
cd path/to/your/project
agent-dash
```

Or point it at a project without changing directory:

```sh
agent-dash --project-dir path/to/your/project
```

Run it from anywhere inside your project: a subfolder or a worktree shows the
same project. If no agents have run yet, it shows "Waiting for agents…".

## Setup
agent-dash reads your agent's local data folder, which for Claude Code is
`~/.claude`. On first run it finds this folder and asks you to confirm it. If
yours is somewhere else, or detection fails, point it there yourself:

```sh
agent-dash init --agent-home path/to/.claude
```

The choice is saved, so you only do this once. Press `q` to quit; the keys are
listed at the bottom of the screen.

Run `agent-dash -h` for all flags.

| Flag             | Default                                   | Purpose                                    |
| ---------------- | ----------------------------------------- | ------------------------------------------ |
| `--agent-home`   | auto-detect                               | (`init` only) where agent data lives       |
| `--project-dir`  | current directory                         | project to monitor                         |
| `--idle-after`   | `2m`                                      | inactivity before an agent shows as idle   |
| `--debug-events` | off                                       | print normalized events instead of the TUI |
| `--version`      |                                           | print version and exit                     |

### Configuration

Settings are saved in `~/.config/agent-dash/config.toml` (respects
`XDG_CONFIG_HOME`):

```toml
agent_home = "~/.claude"
```

## Reviewing changes

Press `enter` on an agent to open its detail view, move to a file with `j`/`k`,
and press `enter` again to see its diff:

- **Recorded edits**: what the agent changed, one block per tool call, with the
  prompt it was working on. Each edit shows at most 200 lines.
- **No recorded edit** (a probable or user/other change): the file's on-disk
  diff against `HEAD`, marked as possibly including changes by others.

Diffs are held in memory only and never written to disk.

For what each status mark and attribution label means, see
[Reading the dashboard](docs/reading-the-dashboard.md).

## Privacy

Agent transcripts can contain source code, secrets and personal data.
agent-dash is built to handle them carefully:

- **Local only.** It makes no network calls and has no telemetry.
- **Read-only.** It never writes to the agent home or your project. It writes
  only its own config file and a diagnostic log.
- **No transcript contents in logs.** Diagnostic logs record events and
  errors, not what the agent said or read.

Parsed activity is held in memory only and is gone when you quit.

## Develop

```sh
make help     # list targets
make check    # vet, tests (with -race), gofmt and go.mod checks
```

To build from source, run the tests and open a pull request, see
[CONTRIBUTING.md](CONTRIBUTING.md).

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

## License

Copyright (c) 2026 Pakhi Sinha. Released under the [MIT License](LICENSE).

You may use, copy, modify and distribute agent-dash, including in commercial
work, as long as you keep the copyright and license notice. It comes with no
warranty.
