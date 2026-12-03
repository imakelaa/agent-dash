package transcript

import (
	"encoding/json"
	"path/filepath"
	"strings"
)

// summaryField says which input field describes a tool call, and how.
type summaryField struct {
	key   string
	label string // shown before the value, such as "pattern: "
	base  bool   // show only the last path element
}

// summaryFields maps built-in tools to the input field that best says
// what the call does. Tools not listed get an empty summary.
var summaryFields = map[string]summaryField{
	"Bash":         {key: "command"},
	"Read":         {key: "file_path", base: true},
	"Edit":         {key: "file_path", base: true},
	"Write":        {key: "file_path", base: true},
	"NotebookEdit": {key: "notebook_path", base: true},
	"Grep":         {key: "pattern", label: "pattern: "},
	"Glob":         {key: "pattern"},
	"WebFetch":     {key: "url"},
	"WebSearch":    {key: "query"},
	"ToolSearch":   {key: "query"},
	"Task":         {key: "description"},
	"Agent":        {key: "description"},
	"Skill":        {key: "skill"},
}

// summarize returns a one-line description of a tool call, such as
// "go test ./...", "main.go" or "pattern: TODO". Only the first line of a
// multi-line value is kept; truncating to the column width is the UI's job.
func summarize(tool string, input json.RawMessage) string {
	f, ok := summaryFields[tool]
	if !ok || len(input) == 0 {
		return ""
	}
	var fields map[string]json.RawMessage
	if json.Unmarshal(input, &fields) != nil {
		return ""
	}
	var v string
	if json.Unmarshal(fields[f.key], &v) != nil || v == "" {
		return ""
	}
	v, _, _ = strings.Cut(strings.TrimSpace(v), "\n")
	if f.base {
		v = filepath.Base(v)
	}
	return f.label + v
}
