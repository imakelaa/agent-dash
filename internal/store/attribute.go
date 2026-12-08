package store

import (
	"strings"
	"time"

	"github.com/imakelaa/agent-dash/internal/pipeline/attribution"
	"github.com/imakelaa/agent-dash/internal/pipeline/collector"
)

// userOtherPrefix starts the session ID of a worktree's user/other row.
// Real session IDs are UUIDs, so it can't collide with one.
const userOtherPrefix = "user/other "

// UserOtherKey returns the key of the pseudo-agent that holds changes in
// worktree no agent accounts for.
func UserOtherKey(worktree string) collector.AgentKey {
	return collector.AgentKey{SessionID: userOtherPrefix + worktree}
}

// IsUserOther reports whether a is a worktree's user/other row rather
// than a real agent.
func (a *Agent) IsUserOther() bool { return IsUserOtherSession(a.ID.SessionID) }

// IsUserOtherSession reports whether a session ID belongs to a user/other
// row, for code that has only the ID.
func IsUserOtherSession(id string) bool { return strings.HasPrefix(id, userOtherPrefix) }

// Attribute records who made a disk change, as attribution.Match decided.
//
//   - Exact: the agent already reported the change; nothing to add.
//   - Probable: the file is added to that agent, with git's line counts.
//   - UserOther: the file is added to the worktree's user/other row.
//
// A file keeps its strongest label: one the agent reported stays exact
// even if a later Bash call also changed it.
func (s *State) Attribute(c attribution.Change, r attribution.Result) {
	var a *Agent
	switch r.Confidence {
	case attribution.Probable:
		if a = s.agents[r.Agent]; a == nil {
			return // reset since it was matched; its transcript is re-read
		}
	case attribution.UserOther:
		a = s.agent(UserOtherKey(c.Worktree))
		a.Worktree = c.Worktree
		a.Task = "changes not reported by an agent"
	default:
		return
	}

	f, ok := a.Files[c.Path]
	if !ok {
		f = &FileStat{}
		a.Files[c.Path] = f
	}
	f.Added += c.Added
	f.Removed += c.Removed
	f.Changes++
	f.Unrecorded = true
	if f.Confidence == 0 || r.Confidence < f.Confidence {
		f.Confidence = r.Confidence
	}
	if c.Latest.After(f.Last) {
		f.Last = c.Latest
	}
	a.Added += c.Added
	a.Removed += c.Removed

	if a.IsUserOther() {
		if a.FirstSeen.IsZero() || c.Latest.Before(a.FirstSeen) {
			a.FirstSeen = c.Latest
		}
		if c.Latest.After(a.LastActive) {
			a.LastActive = c.Latest
		}
	}
}

// Busy reports whether an agent in worktree is mid-turn and was heard
// from within attribution.MaxRunning of now, so its files may still be
// changing even while it writes nothing to its transcript.
func (s *State) Busy(worktree string, now time.Time) bool {
	for _, a := range s.agents {
		if a.Worktree == worktree && a.TurnOpen && now.Sub(a.LastActive) < attribution.MaxRunning {
			return true
		}
	}
	return false
}
