# Contributing to agent-dash

Thanks for helping. This guide covers building agent-dash from source,
running the tests and opening a pull request. To just use agent-dash, see
[Install](README.md#install): you don't need anything here.

## Reporting a bug

Open an issue with:

- the output of `agent-dash --version`
- your OS and terminal
- what you did, what you expected and what happened

**Don't paste agent transcripts or `--debug-events` output from real work.**
They can contain source code, secrets and personal data. Describe the problem,
or reproduce it on a throwaway project.

For a larger change, open an issue first so we can agree on the approach
before you write the code.

## Setup

You need:

- **Go**, at the version in [`go.mod`](go.mod) or newer
- **git**
- **a C compiler**, only for `make test`: the race detector needs cgo.
  On macOS run `xcode-select --install`; on Debian/Ubuntu install
  `build-essential`. agent-dash itself builds without one.
- optional: [golangci-lint](https://golangci-lint.run) for `make lint`

```sh
git clone https://github.com/imakelaa/agent-dash.git
cd agent-dash
make build              # builds ./bin/agent-dash
./bin/agent-dash --version
make help               # lists every target
```

Run it against a project with `make run ARGS="--project-dir path/to/project"`.

## Making a change

1. Branch from `main`.
2. Make the change, with tests (see below).
3. Run `make check` (vet, tests with `-race`, gofmt, `go mod tidy`) and,
   if you have it, `make lint`. CI runs `make check` on macOS and Linux and
   compiles for Windows; a pull request must pass it.
4. Open a pull request.

### Code layout

All implementation lives under `internal/`, so it can change freely.

| Path                            | What it does                                              |
| ------------------------------- | --------------------------------------------------------- |
| `cmd/agent-dash/`               | entry point; calls `app.Run`, no logic                    |
| `internal/app/`                 | flags, init flow, config layering                         |
| `internal/config/`              | resolve the project path and agent data directory         |
| `internal/fswatch/`             | file watching, batched change notifications               |
| `internal/pipeline/`            | wires resolver → watcher → parser → store                 |
| `internal/pipeline/attribution/`| works out which agent changed a file (pure, no I/O)       |
| `internal/pipeline/gitscan/`    | polls git for files changed on disk                       |
| `internal/pipeline/collector/`  | tails transcripts and tags events with their agent        |
| `internal/pipeline/resolver/`   | finds the project's transcript directories                |
| `internal/pipeline/transcript/` | parses Claude Code `.jsonl` transcripts (pure, no I/O)    |
| `internal/store/`               | stores parsed activity                                    |
| `internal/ui/`                  | the Bubble Tea TUI                                        |

### Guidelines

- **Tests.** New logic comes with tests. Cover the decisions and edge cases,
  not every line. Fixtures go under `testdata/` and must be small and
  synthetic: never copy a real transcript. The TUI (`internal/ui/`) has no
  unit tests; for UI changes, say in the pull request how you checked them
  and add a screenshot.
- **Privacy.** agent-dash runs locally only. Don't add network calls or
  telemetry, and never log transcript contents.
- **Portability.** macOS and Linux are supported; Windows only has to
  compile. Use `path/filepath` and `os.UserHomeDir()`; never hardcode `~` or
  `/`.
- **Dependencies.** Prefer the standard library. A new dependency must be
  maintained, MIT/BSD/Apache-2.0 licensed and pure Go (the build uses
  `CGO_ENABLED=0`). Explain why it's needed in the pull request.
- **Docs.** Every package has a package doc comment and every exported
  identifier has a doc comment. Update the README when user-facing behavior
  changes.
- **Public interface.** CLI flags, the config file format and the output are
  the public API. Change them deliberately and add a line under
  `[Unreleased]` in [CHANGELOG.md](CHANGELOG.md).
- **No personal data in the repo**: no local paths, usernames or secrets in
  code, tests, fixtures or screenshots.

### Commits and pull requests

- Use [conventional commits](https://www.conventionalcommits.org):
  `feat:`, `fix:`, `docs:`, `refactor:`, `test:`, `chore:`, `ci:`.
- Keep commits and pull requests small and focused on one change.
- In the pull request, say what changed and why, and link the issue.

## Releases

For maintainers:

- **Stable:** add a `## [X.Y.Z] - YYYY-MM-DD` entry to `CHANGELOG.md`, then
  push a `vX.Y.Z` tag from a clean `main`. The release workflow runs CI,
  publishes the binaries with the changelog entry as release notes and
  updates the Homebrew tap. A `vX.Y.Z-rc.N` tag makes a prerelease and
  leaves Homebrew alone.
- **Edge:** automatic. Every push to `main` that passes CI rebuilds the
  `edge` prerelease.

## License

By contributing, you agree that your contributions are licensed under the
[MIT License](LICENSE).
