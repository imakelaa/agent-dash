package collector

import (
	"context"
	"errors"
	"io/fs"
	"log/slog"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/imakelaa/agent-dash/internal/fswatch"
	"github.com/imakelaa/agent-dash/internal/pipeline/resolver"
	"github.com/imakelaa/agent-dash/internal/pipeline/transcript"
)

// Timing defaults. Tests shorten them.
const (
	// defaultPoll is how often the collector rescans as a safety net for
	// events fsnotify missed (overflow, network drives, WSL).
	defaultPoll = 2 * time.Second
	// defaultRecent is how old a transcript can be and still be read at
	// startup. Older ones are read in full only if they grow again (a
	// resumed session).
	defaultRecent = 24 * time.Hour
	// defaultPending is how long a new folder under projects/ is retried
	// with the resolver before it is treated as another project's.
	defaultPending = 30 * time.Second
)

// Names in Claude Code's transcript layout:
//
//	projects/<encoded cwd>/<session>.jsonl                          main agent
//	projects/<encoded cwd>/<session>/subagents/agent-<id>.jsonl     subagent
//	projects/<encoded cwd>/<session>/subagents/agent-<id>.meta.json
const (
	transcriptExt = ".jsonl"
	metaExt       = ".meta.json"
	subagentsDir  = "subagents"
	agentPrefix   = "agent-"
)

// AgentKey uniquely identifies an agent. It is comparable, so it can be
// used as a map key.
type AgentKey struct {
	SessionID  string
	SubagentID string // empty for the main agent
}

// Source describes the agent an Update came from and where it works.
// Worktree and Branch are attributes, not identity: the branch can change
// during a session.
type Source struct {
	Agent    AgentKey
	Path     string // the transcript file
	Worktree string // checkout the agent worked in; may no longer exist
	Branch   string // empty if unknown or detached
}

// Update is what one read of one file produced. Exactly one of the
// following is set: Events (possibly with Reset or Skipped), Meta, or
// BackfillDone.
type Update struct {
	Source Source
	Events []transcript.Event
	// Meta is a subagent's metadata, read from its .meta.json file.
	Meta *transcript.Meta
	// Reset means the transcript shrank or was replaced and was read again
	// from the start. State built from this agent's earlier events is
	// stale.
	Reset bool
	// Skipped counts lines that were malformed or too long. Their
	// contents are not reported.
	Skipped int
	// Backfill is set on updates from the startup read of existing
	// transcripts, as opposed to live activity.
	Backfill bool
	// BackfillDone marks the end of the startup read. It carries nothing
	// else; every later update is live.
	BackfillDone bool
}

// ResolveFunc returns the project's transcript folders. The collector
// calls it at startup and again when new folders appear under projects/.
type ResolveFunc func(ctx context.Context) ([]resolver.TranscriptDir, error)

// dirKind says what a watched directory holds.
type dirKind uint8

const (
	kindTranscript dirKind = iota + 1 // <session>.jsonl files and session folders
	kindSession                       // a session's folder; holds subagents/
	kindSubagents                     // agent-<id>.jsonl and .meta.json files
)

// watchedDir is a directory the collector watches.
type watchedDir struct {
	kind    dirKind
	td      resolver.TranscriptDir // the transcript folder it belongs to
	session string                 // session ID; empty for kindTranscript
}

// tracked is one transcript file and its read position.
type tracked struct {
	t      *tailer
	src    Source
	seen   int64 // file size when last read or, if never read, when found
	loaded bool  // read at least once
}

// Collector streams Updates for every transcript of one project. It is
// driven by a single goroutine, so its maps need no locks.
type Collector struct {
	projectsDir string
	resolve     ResolveFunc
	log         *slog.Logger
	w           *fswatch.Watcher
	out         chan Update

	poll    time.Duration
	recent  time.Duration
	pending time.Duration
	now     func() time.Time

	dirs        map[string]watchedDir // watched directory → what it holds
	files       map[string]*tracked   // transcript path → its tailer
	metas       map[string]time.Time  // .meta.json path → mod time when last read
	entries     map[string]bool       // folder names under projects/ already considered
	unresolved  map[string]time.Time  // new projects/ folders the resolver has not accepted yet
	backfilling bool                  // inside the startup read
}

// New creates a Collector for the transcript folders under projectsDir
// that resolve selects. log receives diagnostics (paths and errors, never
// transcript contents); nil discards them.
func New(projectsDir string, resolve ResolveFunc, log *slog.Logger) (*Collector, error) {
	w, err := fswatch.New()
	if err != nil {
		return nil, err
	}
	if log == nil {
		log = slog.New(slog.DiscardHandler)
	}
	return &Collector{
		projectsDir: projectsDir,
		resolve:     resolve,
		log:         log,
		w:           w,
		out:         make(chan Update, 64),
		poll:        defaultPoll,
		recent:      defaultRecent,
		pending:     defaultPending,
		now:         time.Now,
		dirs:        make(map[string]watchedDir),
		files:       make(map[string]*tracked),
		metas:       make(map[string]time.Time),
		entries:     make(map[string]bool),
		unresolved:  make(map[string]time.Time),
	}, nil
}

// Run starts collecting and returns the stream of updates. It first reads
// existing transcripts (updates marked Backfill, then one BackfillDone),
// then follows changes until ctx is cancelled, when the channel is closed.
// Call Run once.
func (c *Collector) Run(ctx context.Context) <-chan Update {
	go func() {
		defer close(c.out)
		defer c.w.Close()
		c.startup(ctx)
		c.loop(ctx)
	}()
	return c.out
}

// startup reads what is already on disk.
func (c *Collector) startup(ctx context.Context) {
	c.backfilling = true
	for _, name := range c.listProjects() {
		c.entries[name] = true
	}
	dirs, err := c.resolve(ctx)
	if err != nil {
		// Usually projects/ does not exist yet; the poll keeps looking.
		c.log.Warn("resolving transcript folders", "err", err)
	}
	for _, td := range dirs {
		c.addTranscriptDir(ctx, td)
	}
	c.backfilling = false
	c.send(ctx, Update{BackfillDone: true})
}

// loop handles watcher batches and poll ticks until ctx is cancelled.
func (c *Collector) loop(ctx context.Context) {
	tick := time.NewTicker(c.poll)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-c.w.Ready():
			c.handle(ctx, c.w.Drain())
		case <-tick.C:
			c.rescan(ctx)
		}
	}
}

// send delivers u unless ctx is cancelled first.
func (c *Collector) send(ctx context.Context, u Update) {
	select {
	case c.out <- u:
	case <-ctx.Done():
	}
}

// handle applies one batch of filesystem changes.
func (c *Collector) handle(ctx context.Context, b fswatch.Batch) {
	for _, err := range b.Errs {
		c.log.Warn("watcher error", "err", err)
	}
	if b.Overflow {
		c.log.Warn("watcher dropped events; rescanning")
		c.rescan(ctx)
	}
	// Sorted, so a new directory is handled before files inside it.
	for _, path := range slices.Sorted(maps.Keys(b.Changes)) {
		op := b.Changes[path]
		if op.Has(fswatch.Remove) && !exists(path) {
			c.forget(path)
			continue
		}
		wd, ok := c.dirs[filepath.Dir(path)]
		if !ok {
			continue
		}
		if tr, ok := c.files[path]; ok {
			c.read(ctx, tr)
			continue
		}
		// Something new appeared: it is live, so read it whatever its age.
		c.discover(ctx, wd, path, false)
	}
}

// rescan is the safety net for missed events: it looks for new project
// folders, new files in watched directories, and files that grew.
func (c *Collector) rescan(ctx context.Context) {
	c.checkProjects(ctx)
	for _, dir := range slices.Sorted(maps.Keys(c.dirs)) {
		wd, ok := c.dirs[dir]
		if !ok {
			continue // forgotten during this rescan
		}
		entries, err := os.ReadDir(dir)
		if err != nil {
			if errors.Is(err, fs.ErrNotExist) {
				c.forget(dir)
			}
			continue
		}
		for _, e := range entries {
			path := filepath.Join(dir, e.Name())
			if _, ok := c.files[path]; !ok {
				c.discover(ctx, wd, path, true)
			}
		}
	}
	for _, path := range slices.Sorted(maps.Keys(c.files)) {
		tr, ok := c.files[path]
		if !ok {
			continue
		}
		fi, err := os.Stat(path)
		switch {
		case errors.Is(err, fs.ErrNotExist):
			c.forget(path)
		case err == nil && fi.Size() != tr.seen:
			c.read(ctx, tr)
		}
	}
}

// checkProjects looks for new folders under projects/ and asks the
// resolver whether they belong to this project. A new worktree's folder
// may hold no transcript yet, so unaccepted folders are retried for a
// while before being dropped.
func (c *Collector) checkProjects(ctx context.Context) {
	now := c.now()
	for _, name := range c.listProjects() {
		if !c.entries[name] {
			c.entries[name] = true
			c.unresolved[filepath.Join(c.projectsDir, name)] = now
		}
	}
	if len(c.unresolved) == 0 {
		return
	}
	dirs, err := c.resolve(ctx)
	if err != nil {
		c.log.Warn("resolving transcript folders", "err", err)
	}
	for _, td := range dirs {
		delete(c.unresolved, td.Path)
		c.addTranscriptDir(ctx, td)
	}
	for path, since := range c.unresolved {
		if now.Sub(since) > c.pending {
			delete(c.unresolved, path)
		}
	}
}

// listProjects returns the folder names under projects/. projects/ itself
// is polled rather than watched: on macOS a watch costs one file
// descriptor per entry, and it holds every project on the machine.
func (c *Collector) listProjects() []string {
	entries, err := os.ReadDir(c.projectsDir)
	if err != nil {
		return nil
	}
	var names []string
	for _, e := range entries {
		if e.IsDir() {
			names = append(names, e.Name())
		}
	}
	return names
}

// addTranscriptDir starts watching a transcript folder and registers the
// transcripts in it. A no-op if it is already watched.
func (c *Collector) addTranscriptDir(ctx context.Context, td resolver.TranscriptDir) {
	wd := watchedDir{kind: kindTranscript, td: td}
	if !c.watch(td.Path, wd) {
		return
	}
	c.scan(ctx, td.Path, wd)
}

// scan registers every entry of a newly watched directory.
func (c *Collector) scan(ctx context.Context, dir string, wd watchedDir) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		c.log.Warn("reading directory", "path", dir, "err", err)
		return
	}
	// Files before folders: a session folder is only activated once its
	// main transcript is known.
	slices.SortFunc(entries, func(a, b fs.DirEntry) int {
		if a.IsDir() != b.IsDir() {
			if a.IsDir() {
				return 1
			}
			return -1
		}
		return strings.Compare(a.Name(), b.Name())
	})
	for _, e := range entries {
		c.discover(ctx, wd, filepath.Join(dir, e.Name()), true)
	}
}

// discover handles a path in watched directory wd that the collector has
// not seen before. scanned is true when it was found by listing the
// directory rather than by a create event: such files are only read if
// they are recent, and session folders only followed if their session
// has been read.
func (c *Collector) discover(ctx context.Context, wd watchedDir, path string, scanned bool) {
	name := filepath.Base(path)
	switch wd.kind {
	case kindTranscript:
		if session, ok := strings.CutSuffix(name, transcriptExt); ok {
			src := Source{
				Agent:    AgentKey{SessionID: session},
				Path:     path,
				Worktree: wd.td.Worktree,
				Branch:   wd.td.Branch,
			}
			c.track(ctx, path, src, scanned)
			return
		}
		// A folder named after a session. Others, such as memory/, are not
		// sessions.
		main, ok := c.files[path+transcriptExt]
		if !ok || (scanned && !main.loaded) {
			return
		}
		c.addSessionDir(ctx, wd.td, name)

	case kindSession:
		if name == subagentsDir {
			c.addSubagentsDir(ctx, wd.td, wd.session)
		}

	case kindSubagents:
		id, ok := strings.CutPrefix(name, agentPrefix)
		if !ok {
			return
		}
		src := Source{
			Path:     path,
			Worktree: wd.td.Worktree,
			Branch:   wd.td.Branch,
		}
		if id, ok := strings.CutSuffix(id, metaExt); ok {
			src.Agent = AgentKey{SessionID: wd.session, SubagentID: id}
			src.Path = strings.TrimSuffix(path, metaExt) + transcriptExt
			c.readMeta(ctx, path, src, scanned)
			return
		}
		if id, ok := strings.CutSuffix(id, transcriptExt); ok {
			src.Agent = AgentKey{SessionID: wd.session, SubagentID: id}
			c.track(ctx, path, src, scanned)
		}
	}
}

// addSessionDir starts following a session's folder, where subagents/
// appears once the session starts a subagent.
func (c *Collector) addSessionDir(ctx context.Context, td resolver.TranscriptDir, session string) {
	dir := filepath.Join(td.Path, session)
	wd := watchedDir{kind: kindSession, td: td, session: session}
	if !c.watch(dir, wd) {
		return
	}
	if exists(filepath.Join(dir, subagentsDir)) {
		c.addSubagentsDir(ctx, td, session)
	}
}

// addSubagentsDir starts following a session's subagents/ folder.
func (c *Collector) addSubagentsDir(ctx context.Context, td resolver.TranscriptDir, session string) {
	dir := filepath.Join(td.Path, session, subagentsDir)
	wd := watchedDir{kind: kindSubagents, td: td, session: session}
	if !c.watch(dir, wd) {
		return
	}
	c.scan(ctx, dir, wd)
}

// watch adds dir to the watcher and records what it holds. It reports
// false if dir was already watched or could not be watched.
func (c *Collector) watch(dir string, wd watchedDir) bool {
	if _, ok := c.dirs[dir]; ok {
		return false
	}
	// Watch before listing, so a file created in between is not missed.
	if err := c.w.Add(dir); err != nil {
		if !errors.Is(err, fs.ErrNotExist) {
			c.log.Warn("watching directory", "path", dir, "err", err)
		}
		return false
	}
	c.dirs[dir] = wd
	return true
}

// track registers a transcript and reads it, unless it was found by a
// scan and is too old: then it waits until it grows.
func (c *Collector) track(ctx context.Context, path string, src Source, scanned bool) {
	fi, err := os.Stat(path)
	if err != nil || fi.IsDir() {
		return
	}
	tr := &tracked{t: newTailer(path), src: src, seen: fi.Size()}
	c.files[path] = tr
	if scanned && c.now().Sub(fi.ModTime()) > c.recent {
		return
	}
	c.read(ctx, tr)
}

// read parses the lines appended to tr since the last read and sends them.
func (c *Collector) read(ctx context.Context, tr *tracked) {
	u := Update{Source: tr.src, Backfill: c.backfilling}
	res, err := tr.t.read(func(line []byte) {
		evs, err := transcript.ParseLine(line)
		if err != nil {
			u.Skipped++
			return
		}
		u.Events = append(u.Events, evs...)
	})
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			c.forget(tr.src.Path)
		} else {
			c.log.Warn("reading transcript", "path", tr.src.Path, "err", err)
		}
		return
	}
	tr.seen = tr.t.offset
	u.Reset = res.Reset
	u.Skipped += res.Oversized
	if u.Skipped > 0 {
		c.log.Info("skipped transcript lines", "path", tr.src.Path, "count", u.Skipped)
	}
	if len(u.Events) > 0 || u.Reset || u.Skipped > 0 {
		c.send(ctx, u)
	}

	// The first read of a main transcript makes its session active:
	// follow its folder for subagents. Sent after the parent's events, so
	// a consumer sees the parent first.
	if !tr.loaded && tr.src.Agent.SubagentID == "" {
		td := resolver.TranscriptDir{Path: filepath.Dir(tr.src.Path), Worktree: tr.src.Worktree, Branch: tr.src.Branch}
		c.addSessionDir(ctx, td, tr.src.Agent.SessionID)
	}
	tr.loaded = true
}

// readMeta reads a subagent's .meta.json and sends it. The file is small
// and rewritten in place (for example when the subagent finishes), so it
// is read whole each time. A scan skips it if it has not changed.
func (c *Collector) readMeta(ctx context.Context, path string, src Source, scanned bool) {
	fi, err := os.Stat(path)
	if err != nil {
		return
	}
	if scanned && fi.ModTime().Equal(c.metas[path]) {
		return
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return
	}
	m, err := transcript.ParseMeta(data)
	if err != nil {
		// Possibly caught mid-write; the next change event retries.
		c.log.Info("skipped subagent metadata", "path", path)
		return
	}
	c.metas[path] = fi.ModTime()
	c.send(ctx, Update{Source: src, Meta: &m, Backfill: c.backfilling})
}

// forget drops path and, if it is a directory, everything under it.
func (c *Collector) forget(path string) {
	delete(c.files, path)
	delete(c.metas, path)
	under := path + string(filepath.Separator)
	for p := range c.files {
		if strings.HasPrefix(p, under) {
			delete(c.files, p)
		}
	}
	for p := range c.metas {
		if strings.HasPrefix(p, under) {
			delete(c.metas, p)
		}
	}
	for d := range c.dirs {
		if d == path || strings.HasPrefix(d, under) {
			delete(c.dirs, d)
			_ = c.w.Remove(d) // usually already dropped by the OS
		}
	}
}

// exists reports whether path is present on disk.
func exists(path string) bool {
	_, err := os.Lstat(path)
	return err == nil
}
