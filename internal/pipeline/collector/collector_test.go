package collector

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/imakelaa/agent-dash/internal/pipeline/resolver"
	"github.com/imakelaa/agent-dash/internal/pipeline/transcript"
)

// Synthetic transcript lines. A prompt record is the smallest line that
// yields exactly one event, with its text as a visible marker.
func prompt(text string) string {
	return fmt.Sprintf(`{"type":"user","sessionId":"s","timestamp":"2026-01-02T03:04:05Z","message":{"role":"user","content":%q}}`+"\n", text)
}

const metaJSON = `{"agentType":"Explore","description":"find the parser","finished":false}`

// fakeProjects is a synthetic projects/ directory with a resolver whose
// answer the test can change while the collector runs.
type fakeProjects struct {
	root string
	mu   sync.Mutex
	dirs []resolver.TranscriptDir
}

func newFakeProjects(t *testing.T) *fakeProjects {
	t.Helper()
	p := &fakeProjects{root: t.TempDir()}
	p.addDir(t, "-repo", "/repo", "main")
	return p
}

// addDir creates a transcript folder and makes the resolver accept it.
func (p *fakeProjects) addDir(t *testing.T, name, worktree, branch string) string {
	t.Helper()
	dir := filepath.Join(p.root, name)
	mkdir(t, dir)
	p.mu.Lock()
	defer p.mu.Unlock()
	p.dirs = append(p.dirs, resolver.TranscriptDir{Path: dir, Worktree: worktree, Branch: branch})
	return dir
}

func (p *fakeProjects) resolve(context.Context) ([]resolver.TranscriptDir, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	return slices.Clone(p.dirs), nil
}

// repo returns the path of a file in the default transcript folder.
func (p *fakeProjects) repo(elem ...string) string {
	return filepath.Join(append([]string{p.root, "-repo"}, elem...)...)
}

func mkdir(t *testing.T, dir string) {
	t.Helper()
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
}

// makeOld backdates a file past the startup read window.
func makeOld(t *testing.T, path string) {
	t.Helper()
	old := time.Now().Add(-2 * defaultRecent)
	if err := os.Chtimes(path, old, old); err != nil {
		t.Fatal(err)
	}
}

// newCollector returns a collector over p with a fast poll.
func newCollector(t *testing.T, p *fakeProjects) *Collector {
	t.Helper()
	c, err := New(p.root, p.resolve, nil)
	if err != nil {
		t.Fatal(err)
	}
	c.poll = 50 * time.Millisecond
	return c
}

// start runs c and stops it when the test ends, waiting for the channel
// to close so no goroutine outlives the test.
func start(t *testing.T, c *Collector) <-chan Update {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	ch := c.Run(ctx)
	t.Cleanup(func() {
		cancel()
		for range ch {
		}
	})
	return ch
}

// next returns the first update matching match, failing after a timeout.
// Updates that don't match are discarded.
func next(t *testing.T, ch <-chan Update, what string, match func(Update) bool) Update {
	t.Helper()
	deadline := time.After(5 * time.Second)
	for {
		select {
		case u, ok := <-ch:
			if !ok {
				t.Fatalf("channel closed waiting for %s", what)
			}
			if match(u) {
				return u
			}
		case <-deadline:
			t.Fatalf("timed out waiting for %s", what)
		}
	}
}

// from matches event updates from the given agent.
func from(session, subagent string) func(Update) bool {
	return func(u Update) bool {
		return u.Source.Agent == AgentKey{session, subagent} && len(u.Events) > 0
	}
}

func texts(u Update) []string {
	var out []string
	for _, e := range u.Events {
		out = append(out, e.Text)
	}
	return out
}

func expectTexts(t *testing.T, u Update, want ...string) {
	t.Helper()
	if got := texts(u); !slices.Equal(got, want) {
		t.Errorf("%v: texts = %q, want %q", u.Source.Agent, got, want)
	}
}

func TestBackfill(t *testing.T) {
	p := newFakeProjects(t)
	appendFile(t, p.repo("s1.jsonl"), prompt("recent-1")+prompt("recent-2"))
	appendFile(t, p.repo("s0.jsonl"), prompt("old"))
	makeOld(t, p.repo("s0.jsonl"))
	// Not a session folder: must be ignored.
	mkdir(t, p.repo("memory", "subagents"))
	appendFile(t, p.repo("memory", "subagents", "agent-x.jsonl"), prompt("not-an-agent"))

	ch := start(t, newCollector(t, p))

	// Everything before BackfillDone is the startup read.
	var got []Update
	for u := range ch {
		if u.BackfillDone {
			break
		}
		got = append(got, u)
	}
	if len(got) != 1 {
		t.Fatalf("got %d backfill updates, want 1 (only the recent session): %+v", len(got), got)
	}
	u := got[0]
	want := Source{Agent: AgentKey{SessionID: "s1"}, Path: p.repo("s1.jsonl"), Worktree: "/repo", Branch: "main"}
	if u.Source != want {
		t.Errorf("Source = %+v, want %+v", u.Source, want)
	}
	if !u.Backfill {
		t.Error("Backfill = false during startup")
	}
	expectTexts(t, u, "recent-1", "recent-2")
	if u.Events[0].Kind != transcript.KindPrompt {
		t.Errorf("Kind = %v, want Prompt", u.Events[0].Kind)
	}

	// An old session that resumes is read from the start.
	appendFile(t, p.repo("s0.jsonl"), prompt("resumed"))
	u = next(t, ch, "resumed old session", from("s0", ""))
	expectTexts(t, u, "old", "resumed")
	if u.Backfill {
		t.Error("Backfill = true for live update")
	}
}

func TestLive(t *testing.T) {
	p := newFakeProjects(t)
	appendFile(t, p.repo("s1.jsonl"), prompt("before"))
	ch := start(t, newCollector(t, p))
	next(t, ch, "backfill done", func(u Update) bool { return u.BackfillDone })

	// Only appended lines are sent.
	appendFile(t, p.repo("s1.jsonl"), prompt("after"))
	expectTexts(t, next(t, ch, "append", from("s1", "")), "after")

	// A session started after startup.
	appendFile(t, p.repo("s2.jsonl"), prompt("new session"))
	expectTexts(t, next(t, ch, "new session", from("s2", "")), "new session")
}

func TestSubagents(t *testing.T) {
	p := newFakeProjects(t)
	// One subagent exists at startup, one starts later.
	appendFile(t, p.repo("s1.jsonl"), prompt("main"))
	mkdir(t, p.repo("s1", "subagents"))
	appendFile(t, p.repo("s1", "subagents", "agent-a1.jsonl"), prompt("sub-1"))
	ch := start(t, newCollector(t, p))
	expectTexts(t, next(t, ch, "existing subagent", from("s1", "a1")), "sub-1")
	next(t, ch, "backfill done", func(u Update) bool { return u.BackfillDone })

	appendFile(t, p.repo("s1", "subagents", "agent-a2.jsonl"), prompt("sub-2"))
	u := next(t, ch, "new subagent", from("s1", "a2"))
	expectTexts(t, u, "sub-2")
	if u.Source.Branch != "main" {
		t.Errorf("subagent Branch = %q, want main", u.Source.Branch)
	}

	appendFile(t, p.repo("s1", "subagents", "agent-a2.meta.json"), metaJSON)
	u = next(t, ch, "subagent meta", func(u Update) bool { return u.Meta != nil })
	if u.Source.Agent != (AgentKey{"s1", "a2"}) {
		t.Errorf("meta Agent = %+v, want s1/a2", u.Source.Agent)
	}
	if u.Source.Path != p.repo("s1", "subagents", "agent-a2.jsonl") {
		t.Errorf("meta Path = %q, want the transcript path", u.Source.Path)
	}
	if u.Meta.AgentType != "Explore" {
		t.Errorf("AgentType = %q, want Explore", u.Meta.AgentType)
	}
}

func TestSubagentsOfNewSession(t *testing.T) {
	p := newFakeProjects(t)
	ch := start(t, newCollector(t, p))
	next(t, ch, "backfill done", func(u Update) bool { return u.BackfillDone })

	// The session, its folder and subagents/ all appear while running.
	appendFile(t, p.repo("s1.jsonl"), prompt("main"))
	next(t, ch, "main", from("s1", ""))
	mkdir(t, p.repo("s1", "subagents"))
	appendFile(t, p.repo("s1", "subagents", "agent-a1.jsonl"), prompt("sub"))
	expectTexts(t, next(t, ch, "subagent", from("s1", "a1")), "sub")
}

func TestNewWorktreeFolder(t *testing.T) {
	p := newFakeProjects(t)
	ch := start(t, newCollector(t, p))
	next(t, ch, "backfill done", func(u Update) bool { return u.BackfillDone })

	// A worktree created after startup: its folder is found by the poll.
	dir := p.addDir(t, "-repo-wt", "/repo-wt", "feature")
	appendFile(t, filepath.Join(dir, "s9.jsonl"), prompt("in worktree"))
	u := next(t, ch, "worktree session", from("s9", ""))
	if u.Source.Branch != "feature" || u.Source.Worktree != "/repo-wt" {
		t.Errorf("Source = %+v, want worktree /repo-wt on feature", u.Source)
	}
}

func TestSkippedAndReset(t *testing.T) {
	p := newFakeProjects(t)
	path := p.repo("s1.jsonl")
	appendFile(t, path, prompt("one")+"not json\n")
	ch := start(t, newCollector(t, p))

	u := next(t, ch, "first read", from("s1", ""))
	expectTexts(t, u, "one")
	if u.Skipped != 1 {
		t.Errorf("Skipped = %d, want 1", u.Skipped)
	}

	write(t, path, prompt("rewritten"), os.O_TRUNC)
	u = next(t, ch, "reset", from("s1", ""))
	if !u.Reset {
		t.Error("Reset = false after truncation")
	}
	expectTexts(t, u, "rewritten")
}

// TestRescanWithoutEvents drives the collector by hand, never handling
// watcher events, to show the poll alone finds new and grown files.
func TestRescanWithoutEvents(t *testing.T) {
	p := newFakeProjects(t)
	appendFile(t, p.repo("s1.jsonl"), prompt("start"))
	c := newCollector(t, p)
	t.Cleanup(func() { c.w.Close() })
	ctx := context.Background()

	c.startup(ctx)
	drain := func() []Update {
		var us []Update
		for len(c.out) > 0 {
			us = append(us, <-c.out)
		}
		return us
	}
	drain()

	appendFile(t, p.repo("s1.jsonl"), prompt("grown"))
	appendFile(t, p.repo("s2.jsonl"), prompt("created"))
	c.rescan(ctx)
	var got []string
	for _, u := range drain() {
		got = append(got, fmt.Sprintf("%s:%v", u.Source.Agent.SessionID, texts(u)))
	}
	slices.Sort(got)
	want := []string{"s1:[grown]", "s2:[created]"}
	if !slices.Equal(got, want) {
		t.Errorf("rescan updates = %q, want %q", got, want)
	}

	// Nothing changed: a second rescan sends nothing.
	c.rescan(ctx)
	if us := drain(); len(us) != 0 {
		t.Errorf("idle rescan sent %d updates: %+v", len(us), us)
	}
}

func TestRemovedSessionForgotten(t *testing.T) {
	p := newFakeProjects(t)
	appendFile(t, p.repo("s1.jsonl"), prompt("x"))
	c := newCollector(t, p)
	t.Cleanup(func() { c.w.Close() })
	ctx := context.Background()
	c.startup(ctx)

	if err := os.Remove(p.repo("s1.jsonl")); err != nil {
		t.Fatal(err)
	}
	c.rescan(ctx)
	if _, ok := c.files[p.repo("s1.jsonl")]; ok {
		t.Error("deleted transcript still tracked")
	}
}
