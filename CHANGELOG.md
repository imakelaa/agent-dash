# Changelog

All notable changes to this project are documented in this file.

The format is based on [Keep a Changelog](https://keepachangelog.com/en/1.1.0/),
and this project adheres to [Semantic Versioning](https://semver.org/spec/v2.0.0.html).

The public API covered by this changelog is the CLI (commands and flags), the
config file format and the tool's output.

## [Unreleased]

## [0.1.1] - 2026-12-14

### Fixed

- `brew install imakelaa/tap/agent-dash` now works: the Homebrew cask was
  not published for 0.1.0.

## [0.1.0] - 2026-12-14

First release.

### Added

- Live dashboard of every Claude Code agent working on a project, including
  subagents and agents in git worktrees. Works from any subfolder or worktree
  of the project, and through symlinked paths.
- Agent status: active, done, idle (including waiting for your answer or plan
  approval) and errored, with header counts. Sort (`<` `>`, `r`), filter by
  status (`f`) or worktree (`w`) and show recent events (`e`).
- Detail view (`enter`): the files an agent changed, newest first, with
  added/removed line counts.
- Attribution of file changes: `exact` (the agent reported the change),
  `probable` (changed while the agent's command ran) or `user/other`. A pinned
  `user/other` row collects changes no agent accounts for.
- Diff view (`enter` on a file): the agent's recorded edits, one block per
  tool call with the prompt it was working on, capped at 200 lines each. For
  changes with no recorded edit, the on-disk diff against `HEAD`.
- `agent-dash init [--agent-home PATH]` to set where agent data lives. The
  first run detects it and asks you to confirm.
- Config file at `~/.config/agent-dash/config.toml` (respects
  `XDG_CONFIG_HOME`) with the `agent_home` key.
- Flags: `--project-dir`, `--idle-after`, `--debug-events`, `--version`.
- Prebuilt binaries for macOS and Linux (amd64, arm64), a Homebrew cask
  (`brew install imakelaa/tap/agent-dash`) and rolling `edge` builds from
  `main`.

[Unreleased]: https://github.com/imakelaa/agent-dash/compare/v0.1.1...HEAD
[0.1.1]: https://github.com/imakelaa/agent-dash/compare/v0.1.0...v0.1.1
[0.1.0]: https://github.com/imakelaa/agent-dash/releases/tag/v0.1.0
