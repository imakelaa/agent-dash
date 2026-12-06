// Package resolver finds which folders under the agent's projects
// directory belong to a project, with no input from the user (PRD §8).
//
// It asks git for the main repository root and its worktrees, encodes each
// path the way Claude Code names its transcript folders, matches folders by
// name, then confirms each match by reading the cwd recorded inside its
// transcripts. The encoding is lossy, so the name match alone is not enough.
package resolver

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// worktreeMarker follows the encoded main root in the folder names of
// worktrees Claude Code creates under <root>/.claude/worktrees/.
const worktreeMarker = "--claude-worktrees-"

// Limits on how much of a folder verify reads before giving up. Stub
// sessions can hold only metadata records without a cwd.
const (
	maxFilesToCheck = 5
	maxLinesToCheck = 20
)

// TranscriptDir is one transcript folder that belongs to the project.
type TranscriptDir struct {
	Path     string // absolute path of the folder under projects/
	Worktree string // checkout the agent worked in; may no longer exist
	Branch   string // branch of that worktree; empty if unknown or detached
}

// FindTranscriptDirs returns the folders under projectsDir that hold
// transcripts for the project containing projectDir. Any subfolder or
// worktree of a repository resolves to the same project. Finding no
// folders is not an error.
func FindTranscriptDirs(ctx context.Context, projectsDir, projectDir string) ([]TranscriptDir, error) {
	root := mainRoot(ctx, projectDir)
	return findTranscriptDirs(projectsDir, root, worktrees(ctx, root))
}

// findTranscriptDirs is FindTranscriptDirs after the git lookups, so tests
// can drive it with a synthetic projects directory.
func findTranscriptDirs(projectsDir, root string, wts []worktree) ([]TranscriptDir, error) {
	entries, err := os.ReadDir(projectsDir)
	if err != nil {
		return nil, fmt.Errorf("reading %s: %w", projectsDir, err)
	}

	exact := make(map[string]worktree, len(wts))
	for _, wt := range wts {
		exact[encode(wt.path)] = wt
	}
	prefix := encode(root) + worktreeMarker

	var dirs []TranscriptDir
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		name := e.Name()
		wt, isExact := exact[name]
		if !isExact && !strings.HasPrefix(name, prefix) {
			continue
		}

		path := filepath.Join(projectsDir, name)
		cwd, ok := verify(path, root, wts)
		switch {
		case ok:
			// The recorded cwd is the truth, even for an exact name match:
			// the session may have run in a subfolder of the worktree.
			dirs = append(dirs, TranscriptDir{Path: path, Worktree: cwd, Branch: branchFor(cwd, wts)})
		case cwd == "" && isExact:
			// No cwd to check yet (a brand-new or stub session). An exact
			// match on a live worktree is strong enough to keep.
			dirs = append(dirs, TranscriptDir{Path: path, Worktree: wt.path, Branch: wt.branch})
		}
		// Otherwise the cwd points elsewhere (an encoding collision) or a
		// prefix match can't be confirmed: drop it.
	}
	return dirs, nil
}

// encode turns an absolute path into the folder name Claude Code uses for
// it: every character outside [A-Za-z0-9-] becomes '-'. For example
// /Users/kay/code/telephoto becomes -Users-kay-code-telephoto.
func encode(path string) string {
	b := []byte(path)
	for i, c := range b {
		if !('a' <= c && c <= 'z' || 'A' <= c && c <= 'Z' || '0' <= c && c <= '9' || c == '-') {
			b[i] = '-'
		}
	}
	return string(b)
}

// verify reads the cwds recorded in dir's transcripts and reports whether
// any lies inside root or one of its worktrees. One matching transcript is
// enough: a session can start elsewhere and move into the project (e.g.
// with /cd), so its first cwd points outside even though the folder is
// ours. It returns the cwd it judged by (empty if none was found) so the
// caller can tell "no evidence" from "evidence against".
func verify(dir, root string, wts []worktree) (cwd string, ok bool) {
	cwds := readCwds(dir)
	for _, c := range cwds {
		if inProject(c, root, wts) {
			return c, true
		}
	}
	if len(cwds) == 0 {
		return "", false
	}
	return cwds[0], false
}

// inProject reports whether path lies inside root or one of its worktrees.
func inProject(path, root string, wts []worktree) bool {
	if within(root, path) {
		return true
	}
	for _, wt := range wts {
		if within(wt.path, path) {
			return true
		}
	}
	return false
}

// readCwds returns the first cwd field of each .jsonl file directly in dir,
// skipping files with none, within the read limits. Only the cwd field is
// decoded; transcript contents are never kept or logged.
func readCwds(dir string) []string {
	files, err := filepath.Glob(filepath.Join(dir, "*.jsonl"))
	if err != nil {
		return nil
	}
	sort.Strings(files) // deterministic choice
	if len(files) > maxFilesToCheck {
		files = files[:maxFilesToCheck]
	}
	var cwds []string
	for _, f := range files {
		if cwd := readCwdFromFile(f); cwd != "" {
			cwds = append(cwds, cwd)
		}
	}
	return cwds
}

// readCwdFromFile scans the first lines of a transcript for a cwd field.
func readCwdFromFile(path string) string {
	f, err := os.Open(path)
	if err != nil {
		return ""
	}
	defer f.Close()

	// bufio.Reader rather than Scanner: transcript lines holding large tool
	// output can exceed Scanner's default token limit.
	r := bufio.NewReader(f)
	for range maxLinesToCheck {
		line, err := r.ReadBytes('\n')
		var rec struct {
			Cwd string `json:"cwd"`
		}
		if json.Unmarshal(line, &rec) == nil && rec.Cwd != "" {
			return filepath.Clean(rec.Cwd)
		}
		if err != nil { // io.EOF or a read error: nothing more to scan
			return ""
		}
	}
	return ""
}

// branchFor returns the branch of the worktree containing path, or "".
func branchFor(path string, wts []worktree) string {
	for _, wt := range wts {
		if within(wt.path, path) {
			return wt.branch
		}
	}
	return ""
}

// within reports whether path is base or lies inside it. It compares whole
// path elements, so /x/telephoto-v2 is not within /x/telephoto. Symlinks
// are resolved where possible (e.g. macOS /tmp is /private/tmp).
func within(base, path string) bool {
	rel, err := filepath.Rel(canonical(base), canonical(path))
	if err != nil {
		return false
	}
	return rel == "." || (rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)))
}

// canonical resolves symlinks in p, falling back to the cleaned path when
// it doesn't exist (e.g. a deleted worktree).
func canonical(p string) string {
	if real, err := filepath.EvalSymlinks(p); err == nil {
		return real
	}
	return filepath.Clean(p)
}
