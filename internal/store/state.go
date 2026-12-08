package store

import (
	"path/filepath"
	"slices"
	"time"

	"github.com/imakelaa/agent-dash/internal/pipeline/attribution"
	"github.com/imakelaa/agent-dash/internal/pipeline/collector"
	"github.com/imakelaa/agent-dash/internal/pipeline/transcript"
)

// maxTools is how many recent tool calls each agent keeps in memory. Older
// calls still count towards ToolCalls and Failures.
const maxTools = 200

// pruneEvery is how far event time must move on before the activity index
// is pruned again, so pruning doesn't run on every update.
const pruneEvery = time.Minute

// bashTool is the tool whose calls can change files without reporting it.
const bashTool = "Bash"

// FileStat is what one agent did to one file.
type FileStat struct {
	Added   int // lines added, summed over all changes
	Removed int // lines removed, summed over all changes
	Changes int // number of tool calls that modified the file

	// Confidence says how sure the dashboard is that this agent made
	// the change. Changes the agent reported itself are attribution.Exact.
	Confidence attribution.Confidence
	Last       time.Time // time of the latest change

	// Edits are the agent's own recorded changes, oldest first. They are
	// only ever appended to, never changed, so snapshots share them.
	Edits []Edit
	// Unrecorded means something changed the file without a recorded
	// diff: a probable or user/other change found on disk.
	Unrecorded bool
}

// maxEditLines caps the diff lines kept for one edit: past that it is not
// reviewable on screen, and a huge Write would hold memory for nothing.
const maxEditLines = 200

// Edit is one change a tool call made to a file, as the agent reported it.
type Edit struct {
	Time   time.Time
	Prompt int    // which of the agent's prompts it was working on, from 1; 0 if before any
	Tool   string // such as "Edit"; empty if the call is no longer known
	// Hunks is the diff, cut to at most maxEditLines lines. It is nil
	// if the tool reported no diff, such as for a deleted file.
	Hunks   []transcript.Hunk
	Omitted int // diff lines cut by the cap
}

// Outcome says how a tool call ended.
type Outcome uint8

// Tool call outcomes.
const (
	// Pending is a call still waiting for its result.
	Pending Outcome = iota
	// Succeeded is a call whose result was not an error.
	Succeeded
	// Failed is a call that errored or was denied.
	Failed
	// Abandoned is a call whose turn ended (an interrupt) before a result
	// arrived.
	Abandoned
)

// ToolCall is one tool call and its outcome.
type ToolCall struct {
	ID      string // links the call to its result
	Tool    string // such as "Bash"
	Summary string // one-line description, such as "go test ./..."
	Start   time.Time
	End     time.Time // zero while pending or if abandoned
	Outcome Outcome
}

// Duration is how long the call took, or zero if it has not ended.
func (c ToolCall) Duration() time.Duration {
	if c.End.IsZero() || c.Start.IsZero() {
		return 0
	}
	return c.End.Sub(c.Start)
}

// Agent is everything the dashboard shows about one agent: a main session
// or a subagent.
type Agent struct {
	ID       collector.AgentKey
	Type     string // subagent type, such as "Explore"; empty for a main agent
	Worktree string // checkout the agent works in
	Branch   string // empty if unknown or detached

	// Task is what the agent was asked to do: a subagent's description
	// from its parent, else the first prompt, else the first slash
	// command, such as "/clear".
	Task  string
	Title string // the session's display title; empty if none yet

	taskIsCommand bool // Task came from a slash command; a prompt replaces it

	CurrentTool string // the latest call still running; empty if none

	Files   map[string]*FileStat // by absolute, cleaned path
	Prompts int                  // prompts received; numbers each Edit
	Added   int                  // lines added across all files
	Removed int                  // lines removed across all files

	ToolCalls int        // calls made, including those trimmed from Tools
	Failures  int        // calls that failed
	Tools     []ToolCall // the most recent calls, oldest first

	FirstSeen  time.Time // earliest event time
	LastActive time.Time // latest event time

	// Inputs to Status.
	TurnOpen bool // working on a prompt: not handed back to the human
	// Interrupted means the human stopped the last turn, so it ended
	// without being completed.
	Interrupted bool
	Error       string // why the agent is errored; empty if it is not
	Finished    bool   // a subagent's metadata says it is done
	Killed      bool   // a subagent stopped by its session killing agents
}

// Parent returns the main agent of a subagent's session. ok is false for
// a main agent.
func (a *Agent) Parent() (parent collector.AgentKey, ok bool) {
	if a.ID.SubagentID == "" {
		return collector.AgentKey{}, false
	}
	return collector.AgentKey{SessionID: a.ID.SessionID}, true
}

// clearCommand is the slash command that starts a fresh session.
const clearCommand = "/clear"

// OnlyCleared reports whether a is a main session that holds nothing but
// /clear: Claude Code opens a new session on /clear, and one the human
// never typed into has nothing to show. A prompt, tool call or file
// change makes it a real session again.
func (a *Agent) OnlyCleared() bool {
	return a.ID.SubagentID == "" && a.taskIsCommand && a.Task == clearCommand &&
		a.ToolCalls == 0 && len(a.Files) == 0
}

// Blank reports whether a has nothing to show: no event with a time and
// no lines changed. Claude Code can leave a session file holding only
// untimed records, such as its title.
func (a *Agent) Blank() bool {
	return a.LastActive.IsZero() && a.Added == 0 && a.Removed == 0
}

// Hidden reports whether the dashboard leaves a out of the table and
// the status counts: it is OnlyCleared or Blank.
func (a *Agent) Hidden() bool { return a.OnlyCleared() || a.Blank() }

// State is the live picture of every agent. The zero value is not usable;
// call NewState. It is not safe for concurrent use: one goroutine applies
// updates and takes snapshots.
type State struct {
	agents map[collector.AgentKey]*Agent
	metas  map[collector.AgentKey]transcript.Meta
	// kills records when each session last killed its background agents.
	kills map[string]time.Time
	ready bool // the startup read is done

	activity *attribution.Index // recent Bash calls and reported changes
	latest   time.Time          // newest event time seen
	pruning  bool               // StartPruning was called
	pruned   time.Time          // latest, when activity was last pruned
}

// NewState returns an empty State.
func NewState() *State {
	return &State{
		agents:   make(map[collector.AgentKey]*Agent),
		metas:    make(map[collector.AgentKey]transcript.Meta),
		kills:    make(map[string]time.Time),
		activity: attribution.NewIndex(),
	}
}

// Ready reports whether the startup read of existing transcripts is done.
func (s *State) Ready() bool { return s.ready }

// Len returns the number of agents.
func (s *State) Len() int { return len(s.agents) }

// Activity returns the index of recent agent activity, for matching disk
// changes. Like State, it belongs to the goroutine that applies updates.
//
// It keeps everything until StartPruning, so changes already on disk at
// startup can be matched against the whole startup read.
func (s *State) Activity() *attribution.Index { return s.activity }

// StartPruning lets the activity index drop old entries from now on. Call
// it once the changes already on disk at startup have been matched.
func (s *State) StartPruning() { s.pruning = true }

// Agent returns the live record for key, or nil. The record belongs to
// State: callers outside the owning goroutine must use a snapshot.
func (s *State) Agent(key collector.AgentKey) *Agent { return s.agents[key] }

// Apply folds one collector update into the state.
func (s *State) Apply(u collector.Update) {
	if u.BackfillDone {
		s.ready = true
		return
	}
	key := u.Source.Agent
	if u.Reset {
		s.reset(key)
	}
	a := s.agent(key)
	// Worktree and branch are attributes; the latest source wins.
	a.Worktree, a.Branch = u.Source.Worktree, u.Source.Branch

	if u.Meta != nil {
		s.metas[key] = *u.Meta
		applyMeta(a, *u.Meta)
	}
	for i := range u.Events {
		s.applyEvent(a, &u.Events[i])
	}
	if key.SubagentID != "" {
		s.updateKilled(a)
	}
	s.prune()
}

// prune drops old activity once pruning has started, at most once per
// pruneEvery of event time. Event time, not the wall clock, keeps State
// deterministic.
func (s *State) prune() {
	if !s.pruning || s.latest.Sub(s.pruned) < pruneEvery {
		return
	}
	s.activity.Prune(s.latest)
	s.pruned = s.latest
}

// agent returns the record for key, creating it if needed.
func (s *State) agent(key collector.AgentKey) *Agent {
	a, ok := s.agents[key]
	if !ok {
		a = &Agent{ID: key, Files: make(map[string]*FileStat)}
		s.agents[key] = a
	}
	return a
}

// reset discards what was built from key's transcript, which is about to
// be read again from the start. Metadata comes from a separate file, so it
// is kept and applied again.
func (s *State) reset(key collector.AgentKey) {
	delete(s.agents, key)
	s.activity.RemoveAgent(key)
	if key.SubagentID == "" {
		delete(s.kills, key.SessionID)
		s.refreshKilled(key.SessionID)
	}
	if m, ok := s.metas[key]; ok {
		applyMeta(s.agent(key), m)
	}
}

// applyMeta copies a subagent's metadata onto its record.
func applyMeta(a *Agent, m transcript.Meta) {
	a.Type = m.AgentType
	a.Finished = m.Finished
	if m.Description != "" {
		a.Task, a.taskIsCommand = m.Description, false
	}
}

// applyEvent folds one event into a.
func (s *State) applyEvent(a *Agent, e *transcript.Event) {
	if !e.Time.IsZero() {
		if a.FirstSeen.IsZero() || e.Time.Before(a.FirstSeen) {
			a.FirstSeen = e.Time
		}
		if e.Time.After(a.LastActive) {
			a.LastActive = e.Time
		}
		if e.Time.After(s.latest) {
			s.latest = e.Time
		}
	}

	switch e.Kind {
	case transcript.KindPrompt:
		a.Prompts++
		if a.Task == "" || a.taskIsCommand {
			a.Task, a.taskIsCommand = e.Text, false
		}
		a.TurnOpen, a.Interrupted, a.Error = true, false, ""

	case transcript.KindCommand:
		// A command is the task only until a prompt or a parent's
		// description arrives. It leaves the turn state alone, so a
		// local command such as /clear does not mark the agent active.
		if a.Task == "" {
			a.Task, a.taskIsCommand = e.Text, true
		}

	case transcript.KindToolUse:
		a.TurnOpen, a.Interrupted, a.Error = true, false, ""
		a.ToolCalls++
		a.Tools = append(a.Tools, ToolCall{ID: e.ToolID, Tool: e.Tool, Summary: e.Summary, Start: e.Time})
		if n := len(a.Tools) - maxTools; n > 0 {
			a.Tools = append(a.Tools[:0], a.Tools[n:]...)
		}
		a.CurrentTool = e.Tool
		if e.Tool == bashTool {
			s.activity.StartBash(a.Worktree, a.ID, e.ToolID, e.Time)
		}

	case transcript.KindToolResult:
		a.Error = ""
		if e.IsError {
			a.Failures++
		}
		if c := findPending(a.Tools, e.ToolID); c != nil {
			c.End, c.Outcome = e.Time, Succeeded
			if e.IsError {
				c.Outcome = Failed
			}
		}
		a.CurrentTool = latestPending(a.Tools)
		s.activity.EndBash(a.ID, e.ToolID, e.Time)

	case transcript.KindFileChange:
		a.Error = ""
		path := absPath(a.Worktree, e.Path)
		f, ok := a.Files[path]
		if !ok {
			f = &FileStat{}
			a.Files[path] = f
		}
		f.Added += e.Added
		f.Removed += e.Removed
		f.Changes++
		f.Confidence = attribution.Exact
		hunks, omitted := capHunks(e.Hunks, maxEditLines)
		f.Edits = append(f.Edits, Edit{
			Time: e.Time, Prompt: a.Prompts, Tool: toolName(a.Tools, e.ToolID),
			Hunks: hunks, Omitted: omitted,
		})
		if e.Time.After(f.Last) {
			f.Last = e.Time
		}
		a.Added += e.Added
		a.Removed += e.Removed
		s.activity.AddExact(a.Worktree, a.ID, path, e.Time)

	case transcript.KindTurnEnd:
		s.closeTurn(a, e.Time)

	case transcript.KindTitle:
		a.Title = e.Text

	case transcript.KindAPIError:
		a.Error = "API error"

	case transcript.KindInterrupt:
		switch e.Cause {
		case transcript.CauseAgentsKilled:
			// Recorded in the main transcript; it stops the session's
			// subagents, not the main agent's turn.
			if a.ID.SubagentID == "" && e.Time.After(s.kills[a.ID.SessionID]) {
				s.kills[a.ID.SessionID] = e.Time
				s.refreshKilled(a.ID.SessionID)
			}
		case transcript.CauseStopHook:
			s.closeTurn(a, e.Time)
			a.Error = "stopped by a Stop hook"
		default: // the human stopped it
			s.closeTurn(a, e.Time)
			a.Interrupted = true
		}
	}
}

// closeTurn marks a's turn as handed back to the human at t. Calls still
// pending will get no result; their Bash windows end at t.
func (s *State) closeTurn(a *Agent, t time.Time) {
	if t.IsZero() {
		t = a.LastActive // a window must not end at the zero time
	}
	s.activity.EndRunning(a.ID, t)
	a.TurnOpen = false
	a.CurrentTool = ""
	for i := range a.Tools {
		if a.Tools[i].Outcome == Pending {
			a.Tools[i].Outcome = Abandoned
		}
	}
}

// refreshKilled recomputes Killed for every subagent of session, after
// the session's kill time changed.
func (s *State) refreshKilled(session string) {
	for key, a := range s.agents {
		if key.SessionID == session && key.SubagentID != "" {
			s.updateKilled(a)
		}
	}
}

// updateKilled recomputes Killed for subagent a. It counts as killed if
// its session killed agents after a's last activity and a had not
// finished. Transcripts are read in any order, so a kill can be seen
// before or after the subagent's own events.
func (s *State) updateKilled(a *Agent) {
	kill, ok := s.kills[a.ID.SessionID]
	a.Killed = ok && !a.Finished && !a.LastActive.After(kill)
}

// findPending returns the pending call with id, searching newest first, or
// nil if it is not there (never seen, or trimmed).
func findPending(tools []ToolCall, id string) *ToolCall {
	for i, c := range slices.Backward(tools) {
		if c.ID == id && c.Outcome == Pending {
			return &tools[i]
		}
	}
	return nil
}

// latestPending returns the tool name of the newest pending call, or "".
func latestPending(tools []ToolCall) string {
	for _, c := range slices.Backward(tools) {
		if c.Outcome == Pending {
			return c.Tool
		}
	}
	return ""
}

// absPath returns path as an absolute, cleaned path, so the same file has
// one key whichever tool reported it. Claude Code records absolute paths;
// a relative one is taken as relative to the agent's worktree.
func absPath(worktree, path string) string {
	if path == "" {
		return ""
	}
	if !filepath.IsAbs(path) && worktree != "" {
		path = filepath.Join(worktree, path)
	}
	return filepath.Clean(path)
}

// toolName returns the tool of the call with the given ID, or "" if it is
// not among the recent calls.
func toolName(calls []ToolCall, id string) string {
	for i := len(calls) - 1; i >= 0; i-- {
		if calls[i].ID == id {
			return calls[i].Tool
		}
	}
	return ""
}

// capHunks keeps the first limit lines of hunks and returns how many lines
// it cut. A hunk cut part way is copied, so the cut lines can be freed.
func capHunks(hunks []transcript.Hunk, limit int) (kept []transcript.Hunk, omitted int) {
	room := limit
	for _, h := range hunks {
		switch {
		case room <= 0:
			omitted += len(h.Lines)
		case len(h.Lines) > room:
			omitted += len(h.Lines) - room
			h.Lines = slices.Clone(h.Lines[:room])
			kept = append(kept, h)
			room = 0
		default:
			kept = append(kept, h)
			room -= len(h.Lines)
		}
	}
	return kept, omitted
}
