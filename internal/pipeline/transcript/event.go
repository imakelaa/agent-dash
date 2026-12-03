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
)

var kindNames = [...]string{
	KindPrompt:     "Prompt",
	KindToolUse:    "ToolUse",
	KindToolResult: "ToolResult",
	KindFileChange: "FileChange",
	KindTurnEnd:    "TurnEnd",
	KindTitle:      "Title",
	KindAPIError:   "APIError",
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

	// Text is the prompt (Prompt), the title (Title) or the error message
	// (APIError).
	Text string

	// ToolID links a ToolUse to its ToolResult and FileChange events.
	ToolID  string
	Tool    string // ToolUse: tool name, such as "Bash" or "mcp__server__tool"
	Summary string // ToolUse: one-line description, such as "go test ./..."
	IsError bool   // ToolResult: the call failed or was denied

	// FileChange fields. Added and Removed count changed lines.
	Path    string
	Added   int
	Removed int

	Duration time.Duration // TurnEnd: wall time of the turn
}

// Meta describes a subagent, read from the .meta.json file next to its
// transcript.
type Meta struct {
	AgentType   string // such as "Explore" or "general-purpose"
	Description string // the short task description the parent gave it
	Finished    bool
}
