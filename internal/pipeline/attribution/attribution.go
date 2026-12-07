// Package attribution decides which agent changed a file on disk.
//
// Agents report some changes themselves (Edit, Write, and Bash commands
// whose diff Claude Code recorded); those are exact. Other changes are
// found by comparing the working tree over time, and are matched to agents
// by path, time and worktree: a Bash call that was running when the file
// changed is a probable cause, and a change with no candidate belongs to
// the user or another program.
//
// The package does no I/O. The store records agent activity in an Index;
// the pipeline matches disk changes against it.
package attribution

// Confidence says how sure the dashboard is about who changed a file. The
// zero value means not yet labelled.
type Confidence uint8

// Confidence levels.
const (
	// Exact is a change the agent reported itself.
	Exact Confidence = iota + 1
	// Probable is a change that happened while one of the agent's Bash
	// calls was running in the same worktree.
	Probable
	// UserOther is a change no agent accounts for: the human, an editor,
	// a formatter or another program.
	UserOther
)

var confidenceNames = [...]string{
	Exact:     "exact",
	Probable:  "probable",
	UserOther: "user/other",
}

// String returns the label shown in the dashboard, such as "probable".
func (c Confidence) String() string {
	if int(c) < len(confidenceNames) && confidenceNames[c] != "" {
		return confidenceNames[c]
	}
	return "Confidence(invalid)"
}
