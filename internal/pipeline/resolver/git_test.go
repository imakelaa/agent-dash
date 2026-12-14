package resolver

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"testing"
)

func TestParsePorcelain(t *testing.T) {
	text := `worktree /repo
HEAD 1111111111111111111111111111111111111111
branch refs/heads/main

worktree /elsewhere/feat
HEAD 2222222222222222222222222222222222222222
branch refs/heads/feat/auth
locked

worktree /repo/.claude/worktrees/scratch
HEAD 3333333333333333333333333333333333333333
detached

worktree /bare.git
bare
`
	want := []worktree{
		{path: filepath.FromSlash("/repo"), branch: "main"},
		{path: filepath.FromSlash("/elsewhere/feat"), branch: "feat/auth"},
		{path: filepath.FromSlash("/repo/.claude/worktrees/scratch")},
	}
	if got := parsePorcelain(text); !reflect.DeepEqual(got, want) {
		t.Errorf("parsePorcelain() =\n%+v\nwant\n%+v", got, want)
	}
}

func TestParsePorcelainEdgeCases(t *testing.T) {
	tests := []struct {
		name string
		text string
		want []worktree
	}{
		{"empty", "", nil},
		{"CRLF and no trailing blank", "worktree /r\r\nbranch refs/heads/x\r\n", []worktree{{path: filepath.FromSlash("/r"), branch: "x"}}},
		{"missing blank between blocks", "worktree /a\nworktree /b\n", []worktree{{path: filepath.FromSlash("/a")}, {path: filepath.FromSlash("/b")}}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := parsePorcelain(tt.text); !reflect.DeepEqual(got, tt.want) {
				t.Errorf("got %+v, want %+v", got, tt.want)
			}
		})
	}
}

// gitRepo creates a repository with one commit and a linked worktree
// outside it, isolated from the user's git config. It skips the test when
// git is not installed.
func gitRepo(t *testing.T) (root, linked string) {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}
	t.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")

	base := canonical(t.TempDir())
	root = filepath.Join(base, "repo")
	linked = filepath.Join(base, "linked")
	run := func(dir string, args ...string) {
		t.Helper()
		cmd := exec.Command("git", args...)
		cmd.Dir = dir
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	if err := os.MkdirAll(filepath.Join(root, "sub"), 0o755); err != nil {
		t.Fatal(err)
	}
	run(root, "init", "-q", "-b", "main")
	run(root, "-c", "user.name=test", "-c", "user.email=test@example.com", "commit", "-q", "--allow-empty", "-m", "init")
	run(root, "worktree", "add", "-q", "-b", "feat", linked)
	return root, linked
}

func TestMainRoot(t *testing.T) {
	root, linked := gitRepo(t)
	ctx := context.Background()
	for _, dir := range []string{root, filepath.Join(root, "sub"), linked} {
		if got := mainRoot(ctx, dir); got != root {
			t.Errorf("mainRoot(%q) = %q, want %q", dir, got, root)
		}
	}
}

func TestMainRootOutsideRepo(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}
	// Reached through a symlink, the result is the real path: that is the
	// path Claude Code encodes into the transcript folder name.
	base := t.TempDir()
	real := filepath.Join(base, "real")
	link := filepath.Join(base, "link")
	if err := os.Mkdir(real, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(real, link); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}
	if got, want := mainRoot(context.Background(), link), canonical(real); got != want {
		t.Errorf("mainRoot(%q) = %q, want the real path %q", link, got, want)
	}
}

func TestWorktrees(t *testing.T) {
	root, linked := gitRepo(t)
	got := worktrees(context.Background(), root)
	want := []worktree{{path: root, branch: "main"}, {path: linked, branch: "feat"}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("worktrees() = %+v, want %+v", got, want)
	}
}
