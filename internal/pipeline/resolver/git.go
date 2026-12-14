package resolver

import (
	"context"
	"os/exec"
	"path/filepath"
	"strings"
)

// worktree is one checkout of the repository.
type worktree struct {
	path   string // absolute path of the checkout
	branch string // short branch name; empty when detached
}

// mainRoot returns the main repository root for dir, so a subfolder or a
// linked worktree resolves to the same project. When git is unavailable or
// dir is not inside a repository it returns dir with symlinks resolved, as
// git would: Claude Code names transcript folders after the real path.
func mainRoot(ctx context.Context, dir string) string {
	// --git-common-dir is shared by every worktree: for a normal repo it
	// is <root>/.git, and its parent is the main root.
	if out, err := git(ctx, dir, "rev-parse", "--path-format=absolute", "--git-common-dir"); err == nil {
		if common := filepath.Clean(out); filepath.Base(common) == ".git" {
			return filepath.Dir(common)
		}
	}
	// Submodules and unusual layouts keep the common dir elsewhere; fall
	// back to the current checkout's top level.
	if out, err := git(ctx, dir, "rev-parse", "--show-toplevel"); err == nil {
		return filepath.Clean(out)
	}
	return canonical(dir)
}

// worktrees lists every worktree of the repository at root, including ones
// created outside the project folder. Without git it returns root alone.
func worktrees(ctx context.Context, root string) []worktree {
	out, err := git(ctx, root, "worktree", "list", "--porcelain")
	if err != nil {
		return []worktree{{path: root}}
	}
	wts := parsePorcelain(out)
	if len(wts) == 0 {
		return []worktree{{path: root}}
	}
	return wts
}

// parsePorcelain parses the output of "git worktree list --porcelain":
// blocks of "key value" lines separated by blank lines. Bare entries are
// skipped because they have no checkout for an agent to work in.
func parsePorcelain(text string) []worktree {
	var (
		wts  []worktree
		cur  worktree
		bare bool
	)
	flush := func() {
		if cur.path != "" && !bare {
			wts = append(wts, cur)
		}
		cur, bare = worktree{}, false
	}
	for line := range strings.SplitSeq(text, "\n") {
		line = strings.TrimRight(line, "\r")
		key, value, _ := strings.Cut(line, " ")
		switch key {
		case "":
			flush()
		case "worktree":
			flush() // tolerate a missing blank line between blocks
			cur.path = filepath.Clean(filepath.FromSlash(value))
		case "branch":
			cur.branch = strings.TrimPrefix(value, "refs/heads/")
		case "bare":
			bare = true
		}
	}
	flush()
	return wts
}

// git runs git with args in dir and returns its trimmed stdout.
func git(ctx context.Context, dir string, args ...string) (string, error) {
	cmd := exec.CommandContext(ctx, "git", append([]string{"-C", dir}, args...)...)
	out, err := cmd.Output()
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(string(out)), nil
}
