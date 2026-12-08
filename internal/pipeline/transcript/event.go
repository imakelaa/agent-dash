package transcript

import "time"

// Kind identifies what an Event describes.
type Kind uint8

// Event kinds. The zero value is invalid so a forgotten Kind is easy to spot.
const (
	// KindPrompt is a message the human sent: the task for the turn.
	KindPrompt Kind = iota + 1
	// KindToolUse is the agent calling a tool.
	KindToolUse
	// KindToolResult is the outcome of a tool call.
	KindToolResult
	// KindFileChange is one file modified by a tool call.
	KindFileChange
	// KindTurnEnd marks the agent handing control back to the human.
	KindTurnEnd
	// KindTitle is the session's display title.
	KindTitle
	// KindAPIError is a failed request to the model API.
	KindAPIError
	// KindInterrupt is the agent being stopped before it finished; Cause
	// says by what.
	KindInterrupt
	// KindCommand is a slash command the human ran, such as "/clear".
	// Unlike a prompt it does not start a turn: built-in commands run
	// locally, and a command that does reach the model shows up through
	// the agent's own records.
	KindCommand
)

var kindNames = [...]string{
	KindPrompt:     "Prompt",
	KindToolUse:    "ToolUse",
	KindToolResult: "ToolResult",
	KindFileChange: "FileChange",
	KindTurnEnd:    "TurnEnd",
	KindTitle:      "Title",
	KindAPIError:   "APIError",
	KindInterrupt:  "Interrupt",
	KindCommand:    "Command",
}

// String returns the kind's name, such as "ToolUse".
func (k Kind) String() string {
	if int(k) < len(kindNames) && kindNames[k] != "" {
		return kindNames[k]
	}
	return "Kind(invalid)"
}

// Event is one normalized fact about a session. Kind says which of the
// optional fields are set; the rest are left at their zero value.
type Event struct {
	Kind        Kind
	Time        time.Time // zero for records without a timestamp (Title)
	SessionID   string
	UUID        string // the source record's uuid; empty for metadata records
	IsSidechain bool   // produced by a subagent rather than the main agent

	// Text is the prompt (Prompt), the command and its arguments
	// (Command), the title (Title) or the error message (APIError).
	Text string

	// ToolID links a ToolUse to its ToolResult and FileChange events.
	ToolID  string
	Tool    string // ToolUse: tool name, such as "Bash" or "mcp__server__tool"
	Summary string // ToolUse: one-line description, such as "go test ./..."
	IsError bool   // ToolResult: the call failed or was denied

	// FileChange fields. Added and Removed count changed lines; Hunks
	// are the change itself, nil if the tool reported only that the
	// file changed (such as a deletion).
	Path    string
	Added   int
	Removed int
	Hunks   []Hunk

	Duration time.Duration // TurnEnd: wall time of the turn

	Cause Cause // Interrupt: what stopped the agent
}

// Hunk is one unified-diff hunk of a file change. Each line starts with
// '+' (added), '-' (removed) or ' ' (context); a line starting with '\'
// is a marker such as "\ No newline at end of file". The positions are
// 1-based line numbers in the old and new file; they are zero when the
// tool did not report them.
type Hunk struct {
	OldStart int      `json:"oldStart"`
	OldLines int      `json:"oldLines"`
	NewStart int      `json:"newStart"`
	NewLines int      `json:"newLines"`
	Lines    []string `json:"lines"`
}

// Cause says what interrupted an agent. The zero value is invalid.
type Cause uint8

// Interrupt causes.
const (
	// CauseUser is the human stopping the agent (Esc) while it was
	// thinking or writing.
	CauseUser Cause = iota + 1
	// CauseUserToolUse is the human stopping the agent during a tool call,
	// including rejecting a permission prompt.
	CauseUserToolUse
	// CauseStopHook is a Stop hook preventing the agent from continuing.
	CauseStopHook
	// CauseAgentsKilled is the session's background agents being killed.
	CauseAgentsKilled
)

var causeNames = [...]string{
	CauseUser:         "user",
	CauseUserToolUse:  "user (tool use)",
	CauseStopHook:     "stop hook",
	CauseAgentsKilled: "agents killed",
}

// String returns a short description of the cause, such as "stop hook".
func (c Cause) String() string {
	if int(c) < len(causeNames) && causeNames[c] != "" {
		return causeNames[c]
	}
	return "Cause(invalid)"
}

// Meta describes a subagent, read from the .meta.json file next to its
// transcript.
type Meta struct {
	AgentType   string // such as "Explore" or "general-purpose"
	Description string // the short task description the parent gave it
	Finished    bool
}
