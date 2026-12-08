package gitscan

import (
	"context"
	"path/filepath"
)

// diffArgs keep the output plain whatever the user's git config says: no
// colour codes and no external diff tool.
var diffArgs = []string{"diff", "--no-color", "--no-ext-diff"}

// Diff returns the unified diff of path, an absolute path inside
// worktree: the file on disk compared with HEAD, whoever changed it. A
// file git does not track is shown as entirely added. An unchanged file
// returns "".
//
// It runs git once or twice, so call it on demand, not from a poll loop.
func Diff(ctx context.Context, worktree, path string) (string, error) {
	rel, err := filepath.Rel(worktree, path)
	if err != nil {
		return "", err
	}
	tracked, err := git(ctx, worktree, "ls-files", "--", rel)
	if err != nil {
		return "", err
	}
	if len(tracked) > 0 {
		out, err := git(ctx, worktree, append(diffArgs, "HEAD", "--", rel)...)
		return string(out), err
	}
	// git reads "/dev/null" as "no file" on every platform, Windows too.
	out, err := gitExit(ctx, worktree, 1, append(diffArgs, "--no-index", "--", "/dev/null", rel)...)
	return string(out), err
}
