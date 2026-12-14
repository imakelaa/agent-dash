# Reading the dashboard

What the marks and labels in agent-dash mean. For setup and keys, see the
[README](../README.md).

## Status

The STATUS column and the header counts:

| Mark        | Meaning                                                                 |
| ----------- | ----------------------------------------------------------------------- |
| `● active`  | working on a turn                                                       |
| `✓ done`    | finished: a main agent whose turn ended in the last 20 minutes, or a subagent that completed |
| `○ idle`    | waiting on you, or silent for longer than `--idle-after`                |
| `✗ errored` | stopped by an API error or a Stop hook                                  |
| `—`         | no value. On the user/other row, STATUS, FAIL and ACT are always `—`: it isn't an agent |

## Who changed a file

The FILES list in the detail view (`enter` on a row):

| Label        | Meaning                                                                                  |
| ------------ | ---------------------------------------------------------------------------------------- |
| `exact`      | the agent reported the change itself (Edit, Write, or a shell command whose diff Claude Code recorded) |
| `probable`   | the file changed while one of the agent's Bash calls was running in the same worktree   |
| `user/other` | no agent accounts for it: usually your own edits, but also editors, formatters and other tools |

The **user/other** row, pinned to the top of the table, collects every
`user/other` change in a worktree.

### Limits

- A command run in the background (`run_in_background`) returns at once, so
  files it writes later are labelled `user/other`.
- A `cd` inside a Bash call isn't visible: "same worktree" means the worktree
  the agent's session runs in.
- A file changed by several agents or people is labelled for its latest
  change.
- At startup, files changed more than a day ago (older than the transcripts
  read) are labelled `user/other`.
