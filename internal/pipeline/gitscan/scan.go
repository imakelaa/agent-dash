package gitscan

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/imakelaa/agent-dash/internal/pipeline/attribution"
)

// maxCountSize is the largest untracked file whose lines are counted.
// Bigger files, like build outputs, still count as changed, with no lines.
const maxCountSize = 1 << 20

// file is what a scan knows about one changed file.
type file struct {
	added, removed int       // lines, compared with HEAD
	mtime          time.Time // zero if the file is gone
	size           int64
	untracked      bool
}

// tree is the result of one scan of a worktree.
type tree struct {
	head   string          // commit ID, or "(initial)" before the first commit
	branch string          // empty when detached
	files  map[string]file // changed files, by path relative to the worktree
	// cleaned holds files changed in the previous scan that are clean now,
	// with their modification time (zero if gone).
	cleaned map[string]time.Time
	at      time.Time // when the scan ran
}

// scanner compares successive scans of one worktree.
type scanner struct {
	worktree string
	now      func() time.Time
	prev     *tree // nil before the first scan
}

// scan reads the worktree and returns what changed since the previous
// scan. The first scan is the baseline: every file already changed is
// returned, with its lines compared with HEAD. A new commit or branch
// (commit, checkout, pull, stash) starts a new baseline and returns
// nothing, as those changes are git's, not an agent's or the user's.
func (s *scanner) scan(ctx context.Context) ([]attribution.Change, error) {
	cur, err := s.read(ctx)
	if err != nil {
		return nil, err
	}
	prev := s.prev
	s.prev = cur
	switch {
	case prev == nil:
		return s.diff(&tree{files: map[string]file{}}, cur, true), nil
	case prev.head != cur.head || prev.branch != cur.branch:
		return nil, nil
	}
	return s.diff(prev, cur, false), nil
}

// diff returns the files that differ between prev and cur, sorted by
// path. In a baseline, a file's time has no lower bound when its
// modification time is unknown.
func (s *scanner) diff(prev, cur *tree, baseline bool) []attribution.Change {
	var out []attribution.Change
	change := func(path string, old, now file, mtime time.Time) {
		c := attribution.Change{
			Worktree: s.worktree,
			Path:     filepath.Join(s.worktree, filepath.FromSlash(path)),
			Latest:   cur.at,
		}
		c.Added, c.Removed = delta(old, now)
		switch {
		case !mtime.IsZero():
			c.Earliest, c.Latest = mtime, mtime
		case !baseline:
			c.Earliest = prev.at // somewhere between the two scans
		}
		out = append(out, c)
	}
	for path, f := range cur.files {
		if old, ok := prev.files[path]; !ok || old != f {
			change(path, old, f, f.mtime)
		}
	}
	for path, mtime := range cur.cleaned {
		change(path, prev.files[path], file{}, mtime)
	}
	slices.SortFunc(out, func(a, b attribution.Change) int { return strings.Compare(a.Path, b.Path) })
	return out
}

// delta turns two line counts against HEAD into lines added and removed
// between them. Fewer added lines than before means lines were removed,
// and fewer removed lines means lines were restored.
func delta(old, now file) (added, removed int) {
	da, dr := now.added-old.added, now.removed-old.removed
	return max(da, 0) + max(-dr, 0), max(dr, 0) + max(-da, 0)
}

// read runs git and stats the changed files.
func (s *scanner) read(ctx context.Context) (*tree, error) {
	at := s.now()
	out, err := git(ctx, s.worktree, "status", "--porcelain=v2", "-z", "--branch",
		"--untracked-files=all", "--no-renames")
	if err != nil {
		return nil, err
	}
	t := &tree{files: make(map[string]file), cleaned: make(map[string]time.Time), at: at}
	untracked := parseStatus(out, t)

	var counts map[string][2]int
	if t.head != "(initial)" && len(untracked) < len(t.files) {
		out, err := git(ctx, s.worktree, "diff", "HEAD", "--numstat", "-z", "--no-renames")
		if err != nil {
			return nil, err
		}
		counts = parseNumstat(out)
	}

	for path, f := range t.files {
		abs := filepath.Join(s.worktree, filepath.FromSlash(path))
		if fi, err := os.Lstat(abs); err == nil {
			f.mtime, f.size = fi.ModTime(), fi.Size()
		}
		f.untracked = untracked[path]
		old, seen := s.prevFile(path)
		switch c, ok := counts[path]; {
		case ok:
			f.added, f.removed = c[0], c[1]
		case f.mtime.IsZero():
			// Gone, and git has no count for it: nothing to count.
		case seen && old.mtime.Equal(f.mtime) && old.size == f.size:
			f.added, f.removed = old.added, old.removed // not touched since it was counted
		default:
			f.added = countLines(abs, f.size) // untracked, or no commit yet
		}
		t.files[path] = f
	}

	if s.prev != nil {
		for path := range s.prev.files {
			if _, ok := t.files[path]; ok {
				continue
			}
			var mtime time.Time
			if fi, err := os.Lstat(filepath.Join(s.worktree, filepath.FromSlash(path))); err == nil {
				mtime = fi.ModTime()
			}
			t.cleaned[path] = mtime
		}
	}
	return t, nil
}

// prevFile returns path's entry in the previous scan.
func (s *scanner) prevFile(path string) (file, bool) {
	if s.prev == nil {
		return file{}, false
	}
	f, ok := s.prev.files[path]
	return f, ok
}

// parseStatus reads "git status --porcelain=v2 -z --branch" output into t
// and returns the untracked paths. Each record ends in NUL; a path is the
// rest of its record, so spaces in names are kept.
func parseStatus(out []byte, t *tree) (untracked map[string]bool) {
	untracked = make(map[string]bool)
	recs := strings.Split(string(out), "\x00")
	for i := 0; i < len(recs); i++ {
		r := recs[i]
		if r == "" {
			continue
		}
		var path string
		switch r[0] {
		case '#':
			if v, ok := strings.CutPrefix(r, "# branch.oid "); ok {
				t.head = v
			} else if v, ok := strings.CutPrefix(r, "# branch.head "); ok && v != "(detached)" {
				t.branch = v
			}
			continue
		case '1': // ordinary change: 8 fields, then the path
			path = field(r, 8)
		case '2': // rename or copy: 9 fields, the path, then the old path
			path = field(r, 9)
			i++
		case 'u': // unmerged: 10 fields, then the path
			path = field(r, 10)
		case '?':
			path = r[2:]
			untracked[path] = true
		default:
			continue
		}
		if path != "" {
			t.files[path] = file{}
		}
	}
	return untracked
}

// field returns what follows the first n space-separated fields of r.
func field(r string, n int) string {
	parts := strings.SplitN(r, " ", n+1)
	if len(parts) <= n {
		return ""
	}
	return parts[n]
}

// parseNumstat reads "git diff --numstat -z --no-renames" output: one
// "added<TAB>removed<TAB>path" record per file. Binary files show "-" and
// count as zero lines.
func parseNumstat(out []byte) map[string][2]int {
	counts := make(map[string][2]int)
	for r := range strings.SplitSeq(string(out), "\x00") {
		parts := strings.SplitN(r, "\t", 3)
		if len(parts) != 3 {
			continue
		}
		a, _ := strconv.Atoi(parts[0])
		d, _ := strconv.Atoi(parts[1])
		counts[parts[2]] = [2]int{a, d}
	}
	return counts
}

// countLines counts the lines in a new file, like the transcript parser
// does for a created file. Large and binary files count as zero.
func countLines(path string, size int64) int {
	if size > maxCountSize {
		return 0
	}
	f, err := os.Open(path)
	if err != nil {
		return 0
	}
	defer f.Close()
	b, err := io.ReadAll(io.LimitReader(f, maxCountSize))
	if err != nil || bytes.IndexByte(b[:min(len(b), 8000)], 0) >= 0 {
		return 0
	}
	n := bytes.Count(b, []byte{'\n'})
	if len(b) > 0 && b[len(b)-1] != '\n' {
		n++
	}
	return n
}

// git runs git in dir and returns its stdout. GIT_OPTIONAL_LOCKS=0 stops
// "git status" from refreshing the index, which would write to .git: the
// dashboard must never write to the project.
func git(ctx context.Context, dir string, args ...string) ([]byte, error) {
	return gitExit(ctx, dir, 0, args...)
}

// gitExit is git for commands that also succeed with exit code okExit,
// such as "git diff --no-index", which exits 1 when the files differ.
func gitExit(ctx context.Context, dir string, okExit int, args ...string) ([]byte, error) {
	cmd := exec.CommandContext(ctx, "git", append([]string{"-C", dir}, args...)...)
	cmd.Env = append(os.Environ(), "GIT_OPTIONAL_LOCKS=0")
	out, err := cmd.Output()
	if err != nil {
		if ee, ok := errors.AsType[*exec.ExitError](err); ok {
			if okExit != 0 && ee.ExitCode() == okExit {
				return out, nil
			}
			msg, _, _ := strings.Cut(strings.TrimSpace(string(ee.Stderr)), "\n")
			return nil, fmt.Errorf("git %s: %s", args[0], msg)
		}
		return nil, fmt.Errorf("git %s: %w", args[0], err)
	}
	return out, nil
}
