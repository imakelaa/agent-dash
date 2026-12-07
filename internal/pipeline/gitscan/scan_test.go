package gitscan

import (
	"bytes"
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"github.com/imakelaa/agent-dash/internal/pipeline/attribution"
)

var t0 = time.Date(2026, 1, 2, 10, 0, 0, 0, time.UTC)

// repo creates a repository with a committed three-line a.txt, isolated
// from the user's git config, and a scanner for it whose clock reads t0
// plus the number of scans so far, in minutes.
func repo(t *testing.T) (dir string, s *scanner) {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}
	t.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	run(t, dir, "init", "-q", "-b", "main")
	write(t, dir, "a.txt", "1\n2\n3\n", t0)
	run(t, dir, "add", "a.txt")
	commit(t, dir)

	n := 0
	s = &scanner{worktree: dir, now: func() time.Time {
		n++
		return t0.Add(time.Duration(n) * time.Minute)
	}}
	return dir, s
}

func run(t *testing.T, dir string, args ...string) {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
}

func commit(t *testing.T, dir string) {
	t.Helper()
	run(t, dir, "-c", "user.name=test", "-c", "user.email=test@example.com", "commit", "-q", "-am", "c")
}

// write writes name with content and sets its modification time.
func write(t *testing.T, dir, name, content string, mtime time.Time) {
	t.Helper()
	p := filepath.Join(dir, name)
	if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(p, mtime, mtime); err != nil {
		t.Fatal(err)
	}
}

func scan(t *testing.T, s *scanner) []attribution.Change {
	t.Helper()
	got, err := s.scan(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	return got
}

// check compares changes, ignoring Worktree.
func check(t *testing.T, step string, got, want []attribution.Change) {
	t.Helper()
	if len(got) != len(want) {
		t.Fatalf("%s: got %d changes %+v, want %d %+v", step, len(got), got, len(want), want)
	}
	for i := range want {
		want[i].Worktree = got[i].Worktree
		if !got[i].Earliest.Equal(want[i].Earliest) || !got[i].Latest.Equal(want[i].Latest) {
			t.Errorf("%s: change %d times = %v..%v, want %v..%v", step, i,
				got[i].Earliest, got[i].Latest, want[i].Earliest, want[i].Latest)
		}
		got[i].Earliest, got[i].Latest = want[i].Earliest, want[i].Latest
		if got[i] != want[i] {
			t.Errorf("%s: change %d = %+v, want %+v", step, i, got[i], want[i])
		}
	}
}

func TestScanChangesBetweenScans(t *testing.T) {
	dir, s := repo(t)
	a, bc := filepath.Join(dir, "a.txt"), filepath.Join(dir, "b c.txt")
	mtime := func(min int) time.Time { return t0.Add(time.Duration(min)*time.Minute - time.Second) }

	// Baseline: a file already changed at startup, compared with HEAD.
	write(t, dir, "a.txt", "1\n2\n3\n4\n", mtime(1))
	check(t, "baseline", scan(t, s), []attribution.Change{
		{Path: a, Added: 1, Earliest: mtime(1), Latest: mtime(1)},
	})

	// Nothing touched: nothing to report.
	check(t, "idle", scan(t, s), nil)

	// Edit a tracked file and create an untracked one, with a space in
	// its name. Only the new line in a.txt counts.
	write(t, dir, "a.txt", "1\n2\n3\n4\n5\n", mtime(3))
	write(t, dir, "b c.txt", "x\ny", mtime(3))
	check(t, "edit", scan(t, s), []attribution.Change{
		{Path: a, Added: 1, Earliest: mtime(3), Latest: mtime(3)},
		{Path: bc, Added: 2, Earliest: mtime(3), Latest: mtime(3)},
	})

	// Revert a.txt to HEAD: the two added lines are removed.
	write(t, dir, "a.txt", "1\n2\n3\n", mtime(4))
	check(t, "revert", scan(t, s), []attribution.Change{
		{Path: a, Removed: 2, Earliest: mtime(4), Latest: mtime(4)},
	})

	// Delete a file: it has no modification time, so the change is
	// placed between the two scans (minutes 4 and 5).
	if err := os.Remove(a); err != nil {
		t.Fatal(err)
	}
	check(t, "delete", scan(t, s), []attribution.Change{
		{Path: a, Removed: 3, Earliest: t0.Add(4 * time.Minute), Latest: t0.Add(5 * time.Minute)},
	})
}

func TestScanNewCommitRebaselines(t *testing.T) {
	dir, s := repo(t)
	scan(t, s)
	write(t, dir, "a.txt", "changed\n", t0)
	commit(t, dir)
	write(t, dir, "a.txt", "changed again\n", t0)
	if got := scan(t, s); got != nil {
		t.Errorf("after a commit: %+v, want nothing (new baseline)", got)
	}
	if got := scan(t, s); got != nil {
		t.Errorf("after the new baseline: %+v, want nothing", got)
	}
}

func TestScanDoesNotWriteIndex(t *testing.T) {
	dir, s := repo(t)
	index := filepath.Join(dir, ".git", "index")
	// Touch a tracked file without changing it: a plain "git status"
	// would refresh its cached stat data in the index.
	write(t, dir, "a.txt", "1\n2\n3\n", t0.Add(time.Hour))
	before, err := os.ReadFile(index)
	if err != nil {
		t.Fatal(err)
	}
	fi, _ := os.Stat(index)

	scan(t, s)
	scan(t, s)

	after, err := os.ReadFile(index)
	if err != nil {
		t.Fatal(err)
	}
	fi2, _ := os.Stat(index)
	if !bytes.Equal(before, after) || !fi.ModTime().Equal(fi2.ModTime()) {
		t.Error("scanning modified .git/index")
	}
}

func TestInterval(t *testing.T) {
	const idle = 2 * time.Minute
	tests := []struct {
		since time.Duration
		busy  bool
		want  time.Duration
	}{
		{since: time.Second, want: Fast},
		{since: idle - time.Second, want: Fast},
		{since: idle, want: Slow},
		{since: SlowFor - time.Second, want: Slow},
		{since: SlowFor, want: Dormant},
		{since: SlowFor + time.Minute, busy: true, want: Fast},     // a long command mid-turn
		{since: attribution.MaxRunning, busy: true, want: Dormant}, // crashed mid-turn
	}
	for _, tt := range tests {
		if got := interval(tt.since, tt.busy, idle); got != tt.want {
			t.Errorf("interval(%v, busy=%v) = %v, want %v", tt.since, tt.busy, got, tt.want)
		}
	}
}
