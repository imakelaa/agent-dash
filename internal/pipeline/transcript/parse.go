// Package transcript parses Claude Code session transcripts (.jsonl files)
// into a small set of typed events.
//
// Each line is decoded into a loose record, its type is inspected, and zero
// or more Events are emitted. The rest of the program depends only on
// Event, never on the raw format, so a format change in Claude Code is
// absorbed here. The package does no I/O: callers pass in bytes.
package transcript

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"
)

// ErrMalformed is returned (wrapped) for a line that is not valid JSON or
// does not match the expected shape. Callers can skip and count such lines.
var ErrMalformed = errors.New("transcript: malformed line")

// record holds the fields of a transcript line that the parser uses.
// Message and ToolUseResult stay raw and are decoded only when needed.
type record struct {
	Type          string          `json:"type"`
	Subtype       string          `json:"subtype"`
	UUID          string          `json:"uuid"`
	SessionID     string          `json:"sessionId"`
	Timestamp     time.Time       `json:"timestamp"`
	IsSidechain   bool            `json:"isSidechain"`
	IsMeta        bool            `json:"isMeta"`
	IsAPIError    bool            `json:"isApiErrorMessage"`
	Message       json.RawMessage `json:"message"`
	ToolUseResult json.RawMessage `json:"toolUseResult"`
	AITitle       string          `json:"aiTitle"`
	CustomTitle   string          `json:"customTitle"`
	DurationMs    int64           `json:"durationMs"`
	// PreventedContinuation is set on stop_hook_summary records when a
	// Stop hook blocked the agent.
	PreventedContinuation bool `json:"preventedContinuation"`
}

// message is the API message inside user and assistant records. Content
// is a plain string for typed prompts and a list of blocks otherwise.
type message struct {
	Content json.RawMessage `json:"content"`
}

// block is one content block: text, thinking, image, tool_use or
// tool_result. Only the fields the parser reads are listed.
type block struct {
	Type      string          `json:"type"`
	Text      string          `json:"text"`
	ID        string          `json:"id"`    // tool_use
	Name      string          `json:"name"`  // tool_use
	Input     json.RawMessage `json:"input"` // tool_use
	ToolUseID string          `json:"tool_use_id"`
	IsError   bool            `json:"is_error"`
}

// toolUseResult is Claude Code's structured copy of a tool result. Its
// shape depends on the tool; only file-changing fields are listed.
type toolUseResult struct {
	Type            string `json:"type"` // Write: "create" or "update"
	FilePath        string `json:"filePath"`
	Content         string `json:"content"` // Write: the new file
	StructuredPatch []Hunk `json:"structuredPatch"`
	BashEditDiff    *struct {
		Files []struct {
			FilePath string `json:"filePath"`
			Hunks    []Hunk `json:"hunks"`
		} `json:"files"`
	} `json:"bashEditDiff"`
}

// fileDiff is one file changed by a tool call.
type fileDiff struct {
	path           string
	added, removed int
	hunks          []Hunk
}

// newFileDiff returns the change to path described by hunks.
func newFileDiff(path string, hunks []Hunk) fileDiff {
	if len(hunks) == 0 {
		hunks = nil // an empty patch has nothing to show
	}
	added, removed := countLines(hunks)
	return fileDiff{path, added, removed, hunks}
}

// Synthetic user messages Claude Code writes when the human stops the
// agent. They are interrupts, not prompts. The tool-use form is checked
// first because it starts with the general one.
const (
	interruptPrefix        = "[Request interrupted"
	interruptToolUsePrefix = "[Request interrupted by user for tool use"
)

// Tags Claude Code wraps a slash command in when it records it as a user
// message, such as "<command-name>/clear</command-name>". The tags come in
// either order, so a record is a command when it starts with any of them.
var (
	commandNameRe = regexp.MustCompile(`(?s)<command-name>(.*?)</command-name>`)
	commandArgsRe = regexp.MustCompile(`(?s)<command-args>(.*?)</command-args>`)
)

const commandTagPrefix = "<command-"

// ParseLine translates one transcript line into events. Blank lines and
// record types the parser does not know return no events and no error, so
// new record kinds are ignored. Invalid JSON returns an error wrapping
// ErrMalformed.
func ParseLine(line []byte) ([]Event, error) {
	line = bytes.TrimSpace(line)
	if len(line) == 0 {
		return nil, nil
	}
	var rec record
	if err := json.Unmarshal(line, &rec); err != nil {
		return nil, fmt.Errorf("%w: %v", ErrMalformed, err)
	}
	base := Event{
		Time:        rec.Timestamp,
		SessionID:   rec.SessionID,
		UUID:        rec.UUID,
		IsSidechain: rec.IsSidechain,
	}

	switch rec.Type {
	case "assistant":
		return parseAssistant(&rec, base)
	case "user":
		return parseUser(&rec, base)
	case "system":
		return parseSystem(&rec, base), nil
	case "ai-title", "custom-title":
		// custom-title is a rename by the human; it arrives later than
		// ai-title, so the last Title event seen wins.
		base.Kind, base.Text = KindTitle, rec.AITitle
		if rec.Type == "custom-title" {
			base.Text = rec.CustomTitle
		}
		return []Event{base}, nil
	}
	return nil, nil
}

// parseSystem emits TurnEnd for a turn's duration record, and Interrupt
// for a Stop hook that blocked the agent or for killed background agents.
// Other system records are ignored.
func parseSystem(rec *record, base Event) []Event {
	switch rec.Subtype {
	case "turn_duration":
		base.Kind = KindTurnEnd
		base.Duration = time.Duration(rec.DurationMs) * time.Millisecond
	case "stop_hook_summary":
		if !rec.PreventedContinuation {
			return nil
		}
		base.Kind, base.Cause = KindInterrupt, CauseStopHook
	case "agents_killed":
		base.Kind, base.Cause = KindInterrupt, CauseAgentsKilled
	default:
		return nil
	}
	return []Event{base}
}

// parseAssistant emits a ToolUse for each tool_use block, or an APIError
// for a synthetic error message. Text and thinking blocks are ignored.
func parseAssistant(rec *record, base Event) ([]Event, error) {
	blocks, _, err := decodeContent(rec.Message)
	if err != nil {
		return nil, err
	}
	if rec.IsAPIError {
		base.Kind, base.Text = KindAPIError, joinText(blocks)
		return []Event{base}, nil
	}
	var events []Event
	for _, b := range blocks {
		if b.Type != "tool_use" {
			continue
		}
		e := base
		e.Kind, e.ToolID, e.Tool = KindToolUse, b.ID, b.Name
		e.Summary = summarize(b.Name, b.Input)
		events = append(events, e)
	}
	return events, nil
}

// parseUser tells a human prompt from a tool result. A tool result also
// yields one FileChange per file its tool modified.
func parseUser(rec *record, base Event) ([]Event, error) {
	blocks, text, err := decodeContent(rec.Message)
	if err != nil {
		return nil, err
	}

	var events []Event
	for _, b := range blocks {
		if b.Type != "tool_result" {
			continue
		}
		e := base
		e.Kind, e.ToolID, e.IsError = KindToolResult, b.ToolUseID, b.IsError
		events = append(events, e)
	}
	if len(events) > 0 {
		// A record carries one toolUseResult, for its first tool_result.
		for _, d := range parseToolUseResult(rec.ToolUseResult) {
			e := base
			e.Kind, e.ToolID = KindFileChange, events[0].ToolID
			e.Path, e.Added, e.Removed, e.Hunks = d.path, d.added, d.removed, d.hunks
			events = append(events, e)
		}
		return events, nil
	}

	// Not a tool result, so a prompt, unless Claude Code generated it.
	if rec.IsMeta {
		return nil, nil
	}
	if blocks != nil {
		text = joinText(blocks)
	}
	switch {
	case strings.HasPrefix(text, interruptToolUsePrefix):
		base.Kind, base.Cause = KindInterrupt, CauseUserToolUse
		return []Event{base}, nil
	case strings.HasPrefix(text, interruptPrefix):
		base.Kind, base.Cause = KindInterrupt, CauseUser
		return []Event{base}, nil
	}
	if cmd, ok := parseCommand(text); ok {
		base.Kind, base.Text = KindCommand, cmd
		return []Event{base}, nil
	}
	base.Kind, base.Text = KindPrompt, text
	return []Event{base}, nil
}

// parseCommand turns a recorded slash command into the line the human
// typed, such as "/cd ../other". It reports false for text that is not a
// command, including prompts that merely mention one.
func parseCommand(text string) (string, bool) {
	if !strings.HasPrefix(strings.TrimSpace(text), commandTagPrefix) {
		return "", false
	}
	m := commandNameRe.FindStringSubmatch(text)
	if m == nil {
		return "", false
	}
	name := strings.TrimSpace(m[1])
	if name == "" {
		return "", false
	}
	if !strings.HasPrefix(name, "/") {
		name = "/" + name
	}
	if a := commandArgsRe.FindStringSubmatch(text); a != nil {
		name += " " + a[1]
	}
	return strings.Join(strings.Fields(name), " "), true
}

// parseToolUseResult returns the files a tool call changed: Edit and Write
// report a structuredPatch, Bash reports bashEditDiff. Other tools, and
// errored calls (where raw is a string), return nil.
func parseToolUseResult(raw json.RawMessage) []fileDiff {
	if len(raw) == 0 || raw[0] != '{' {
		return nil
	}
	var r toolUseResult
	if err := json.Unmarshal(raw, &r); err != nil {
		return nil // an unexpected shape loses the diff, not the event
	}

	if r.BashEditDiff != nil {
		diffs := make([]fileDiff, 0, len(r.BashEditDiff.Files))
		for _, f := range r.BashEditDiff.Files {
			diffs = append(diffs, newFileDiff(f.FilePath, f.Hunks))
		}
		return diffs
	}
	if r.FilePath == "" || r.StructuredPatch == nil && r.Type != "create" {
		return nil // not a file-changing tool
	}
	hunks := r.StructuredPatch
	if r.Type == "create" && len(hunks) == 0 {
		hunks = createHunks(r.Content)
	}
	return []fileDiff{newFileDiff(r.FilePath, hunks)}
}

// createHunks returns the patch for a newly created file, which Write
// reports as its content with no patch: one hunk in which every line is
// added. Empty content has no hunks.
func createHunks(content string) []Hunk {
	if content == "" {
		return nil
	}
	// A final newline ends the last line rather than starting a new one.
	lines := strings.Split(strings.TrimSuffix(content, "\n"), "\n")
	for i, l := range lines {
		lines[i] = "+" + l
	}
	return []Hunk{{NewStart: 1, NewLines: len(lines), Lines: lines}}
}

// countLines counts the added and removed lines across hunks.
func countLines(hunks []Hunk) (added, removed int) {
	for _, h := range hunks {
		for _, l := range h.Lines {
			switch {
			case strings.HasPrefix(l, "+"):
				added++
			case strings.HasPrefix(l, "-"):
				removed++
			}
		}
	}
	return added, removed
}

// decodeContent decodes a message's content, which is either a string
// (returned as text) or a list of blocks.
func decodeContent(raw json.RawMessage) (blocks []block, text string, err error) {
	if len(raw) == 0 {
		return nil, "", nil
	}
	var m message
	if err := json.Unmarshal(raw, &m); err != nil {
		return nil, "", fmt.Errorf("%w: message: %v", ErrMalformed, err)
	}
	c := bytes.TrimSpace(m.Content)
	switch {
	case len(c) == 0 || string(c) == "null":
		return nil, "", nil
	case c[0] == '"':
		err = json.Unmarshal(c, &text)
	default:
		err = json.Unmarshal(c, &blocks)
	}
	if err != nil {
		return nil, "", fmt.Errorf("%w: content: %v", ErrMalformed, err)
	}
	return blocks, text, nil
}

// joinText joins the text blocks, separated by newlines.
func joinText(blocks []block) string {
	var parts []string
	for _, b := range blocks {
		if b.Type == "text" && b.Text != "" {
			parts = append(parts, b.Text)
		}
	}
	return strings.Join(parts, "\n")
}

// ParseMeta decodes a subagent's .meta.json file.
func ParseMeta(data []byte) (Meta, error) {
	var m struct {
		AgentType   string `json:"agentType"`
		Description string `json:"description"`
		Finished    bool   `json:"finished"`
	}
	if err := json.Unmarshal(data, &m); err != nil {
		return Meta{}, fmt.Errorf("%w: meta: %v", ErrMalformed, err)
	}
	return Meta(m), nil
}
