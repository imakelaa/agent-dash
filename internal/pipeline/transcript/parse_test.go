package transcript

import (
	"bufio"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"
)

func TestParseLine(t *testing.T) {
	ts := time.Date(2026, 1, 1, 10, 0, 0, 0, time.UTC)
	tests := []struct {
		name string
		line string
		want []Event
	}{
		{
			name: "typed prompt",
			line: `{"type":"user","uuid":"u","sessionId":"s","timestamp":"2026-01-01T10:00:00Z","message":{"content":"fix the bug"}}`,
			want: []Event{{Kind: KindPrompt, Time: ts, SessionID: "s", UUID: "u", Text: "fix the bug"}},
		},
		{
			name: "prompt with text and image blocks",
			line: `{"type":"user","message":{"content":[{"type":"text","text":"look"},{"type":"image","source":{}},{"type":"text","text":"here"}]}}`,
			want: []Event{{Kind: KindPrompt, Text: "look\nhere"}},
		},
		{
			name: "subagent prompt is marked sidechain",
			line: `{"type":"user","isSidechain":true,"agentId":"x","message":{"content":"explore"}}`,
			want: []Event{{Kind: KindPrompt, IsSidechain: true, Text: "explore"}},
		},
		{
			name: "meta user record is not a prompt",
			line: `{"type":"user","isMeta":true,"message":{"content":"<local-command-stdout></local-command-stdout>"}}`,
		},
		{
			name: "slash command",
			line: `{"type":"user","timestamp":"2026-01-01T10:00:00Z","message":{"content":"<command-name>/clear</command-name>\n  <command-message>clear</command-message>\n  <command-args></command-args>"}}`,
			want: []Event{{Kind: KindCommand, Time: ts, Text: "/clear"}},
		},
		{
			name: "slash command with args, message tag first",
			line: `{"type":"user","message":{"content":"<command-message>cd</command-message>\n<command-name>/cd</command-name>\n<command-args> ../other\n dir </command-args>"}}`,
			want: []Event{{Kind: KindCommand, Text: "/cd ../other dir"}},
		},
		{
			name: "prompt that mentions a command tag is still a prompt",
			line: `{"type":"user","message":{"content":"why does <command-name>/clear</command-name> show up?"}}`,
			want: []Event{{Kind: KindPrompt, Text: "why does <command-name>/clear</command-name> show up?"}},
		},
		{
			name: "user interrupt",
			line: `{"type":"user","timestamp":"2026-01-01T10:00:00Z","message":{"content":[{"type":"text","text":"[Request interrupted by user]"}]}}`,
			want: []Event{{Kind: KindInterrupt, Time: ts, Cause: CauseUser}},
		},
		{
			name: "user interrupt during tool use",
			line: `{"type":"user","message":{"content":[{"type":"text","text":"[Request interrupted by user for tool use]"}]}}`,
			want: []Event{{Kind: KindInterrupt, Cause: CauseUserToolUse}},
		},
		{
			name: "stop hook that blocked the agent",
			line: `{"type":"system","subtype":"stop_hook_summary","preventedContinuation":true,"hookCount":1}`,
			want: []Event{{Kind: KindInterrupt, Cause: CauseStopHook}},
		},
		{
			name: "stop hook that let the agent stop is not an interrupt",
			line: `{"type":"system","subtype":"stop_hook_summary","preventedContinuation":false,"hookCount":1}`,
		},
		{
			name: "background agents killed",
			line: `{"type":"system","subtype":"agents_killed","sessionId":"s"}`,
			want: []Event{{Kind: KindInterrupt, SessionID: "s", Cause: CauseAgentsKilled}},
		},
		{
			name: "tool use with summary; text and thinking ignored",
			line: `{"type":"assistant","message":{"content":[{"type":"thinking","thinking":""},{"type":"text","text":"hi"},{"type":"tool_use","id":"t","name":"Grep","input":{"pattern":"TODO"}}]}}`,
			want: []Event{{Kind: KindToolUse, ToolID: "t", Tool: "Grep", Summary: "pattern: TODO"}},
		},
		{
			name: "api error",
			line: `{"type":"assistant","isApiErrorMessage":true,"message":{"model":"<synthetic>","content":[{"type":"text","text":"API Error: overloaded"}]}}`,
			want: []Event{{Kind: KindAPIError, Text: "API Error: overloaded"}},
		},
		{
			name: "errored tool result with string toolUseResult",
			line: `{"type":"user","message":{"content":[{"type":"tool_result","tool_use_id":"t","is_error":true,"content":"no"}]},"toolUseResult":"Error: denied"}`,
			want: []Event{{Kind: KindToolResult, ToolID: "t", IsError: true}},
		},
		{
			name: "Write create without a patch adds every content line",
			line: `{"type":"user","message":{"content":[{"type":"tool_result","tool_use_id":"t"}]},"toolUseResult":{"type":"create","filePath":"/r/new.go","content":"a\nb\nc","structuredPatch":[],"originalFile":null}}`,
			want: []Event{
				{Kind: KindToolResult, ToolID: "t"},
				{Kind: KindFileChange, ToolID: "t", Path: "/r/new.go", Added: 3,
					Hunks: []Hunk{{NewStart: 1, NewLines: 3, Lines: []string{"+a", "+b", "+c"}}}},
			},
		},
		{
			name: "Write create: a final newline ends the last line",
			line: `{"type":"user","message":{"content":[{"type":"tool_result","tool_use_id":"t"}]},"toolUseResult":{"type":"create","filePath":"/r/new.go","content":"a\n\n","structuredPatch":[]}}`,
			want: []Event{
				{Kind: KindToolResult, ToolID: "t"},
				{Kind: KindFileChange, ToolID: "t", Path: "/r/new.go", Added: 2,
					Hunks: []Hunk{{NewStart: 1, NewLines: 2, Lines: []string{"+a", "+"}}}},
			},
		},
		{
			name: "Bash edit diff yields one change per file",
			line: `{"type":"user","message":{"content":[{"type":"tool_result","tool_use_id":"t"}]},"toolUseResult":{"stdout":"","bashEditDiff":{"changedFiles":2,"moreFiles":0,"files":[{"filePath":"/r/a.go","hunks":[{"lines":[" x","-y","+z"]}]},{"filePath":"/r/b.go","deleted":true,"hunks":[]}]}}}`,
			want: []Event{
				{Kind: KindToolResult, ToolID: "t"},
				{Kind: KindFileChange, ToolID: "t", Path: "/r/a.go", Added: 1, Removed: 1,
					Hunks: []Hunk{{Lines: []string{" x", "-y", "+z"}}}},
				{Kind: KindFileChange, ToolID: "t", Path: "/r/b.go"}, // deleted: no hunks
			},
		},
		{
			name: "Read result has no file change",
			line: `{"type":"user","message":{"content":[{"type":"tool_result","tool_use_id":"t"}]},"toolUseResult":{"type":"text","file":{"filePath":"/r/a.go"}}}`,
			want: []Event{{Kind: KindToolResult, ToolID: "t"}},
		},
		{
			name: "custom title",
			line: `{"type":"custom-title","customTitle":"My session","sessionId":"s"}`,
			want: []Event{{Kind: KindTitle, SessionID: "s", Text: "My session"}},
		},
		{name: "other system subtype", line: `{"type":"system","subtype":"away_summary"}`},
		{name: "unknown type", line: `{"type":"something-new","x":1}`},
		{name: "blank line", line: "   "},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := ParseLine([]byte(tt.line))
			if err != nil {
				t.Fatalf("ParseLine: %v", err)
			}
			if !reflect.DeepEqual(got, tt.want) {
				t.Errorf("got\n%+v\nwant\n%+v", got, tt.want)
			}
		})
	}
}

func TestParseLineMalformed(t *testing.T) {
	for _, line := range []string{
		`not json`,
		`{"type":"user","message":{"content":42}}`,
		`{"type":"user","timestamp":"yesterday"}`,
	} {
		if _, err := ParseLine([]byte(line)); !errors.Is(err, ErrMalformed) {
			t.Errorf("ParseLine(%q) error = %v, want ErrMalformed", line, err)
		}
	}
}

// TestParseSession runs a whole synthetic session and checks the sequence
// of event kinds, plus the details that depend on more than one line.
func TestParseSession(t *testing.T) {
	f, err := os.Open(filepath.Join("testdata", "session.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()

	var events []Event
	malformed := 0
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		evs, err := ParseLine(sc.Bytes())
		if errors.Is(err, ErrMalformed) {
			malformed++
			continue
		}
		if err != nil {
			t.Fatal(err)
		}
		events = append(events, evs...)
	}
	if err := sc.Err(); err != nil {
		t.Fatal(err)
	}

	var kinds []Kind
	for _, e := range events {
		kinds = append(kinds, e.Kind)
	}
	wantKinds := []Kind{
		KindPrompt,
		KindToolUse, KindToolResult, KindFileChange, // Edit
		KindToolUse, KindToolResult, // failing Bash
		KindTurnEnd, KindTitle,
	}
	if !reflect.DeepEqual(kinds, wantKinds) {
		t.Fatalf("kinds = %v, want %v", kinds, wantKinds)
	}
	if malformed != 1 {
		t.Errorf("malformed = %d, want 1", malformed)
	}
	if fc := events[3]; fc.Path != "/repo/main.go" || fc.Added != 2 || fc.Removed != 1 || fc.ToolID != "t1" {
		t.Errorf("file change = %+v", fc)
	}
	wantHunks := []Hunk{{OldStart: 1, OldLines: 1, NewStart: 1, NewLines: 2, Lines: []string{"-a", "+b", "+c"}}}
	if !reflect.DeepEqual(events[3].Hunks, wantHunks) {
		t.Errorf("hunks = %+v, want %+v", events[3].Hunks, wantHunks)
	}
	if bash := events[4]; bash.Summary != "go test ./..." {
		t.Errorf("bash summary = %q", bash.Summary)
	}
	if res := events[5]; !res.IsError {
		t.Error("bash result: want IsError")
	}
	if d := events[6].Duration; d != 11*time.Second {
		t.Errorf("turn duration = %v, want 11s", d)
	}
}

func TestCountLines(t *testing.T) {
	added, removed := countLines([]Hunk{
		{Lines: []string{" ctx", "-old", "+new", "+more", `\ No newline at end of file`}},
		{Lines: []string{"-gone"}},
	})
	if added != 2 || removed != 2 {
		t.Errorf("countLines = +%d -%d, want +2 -2", added, removed)
	}
}

func TestParseMeta(t *testing.T) {
	got, err := ParseMeta([]byte(`{"agentType":"Explore","description":"find tests","model":"m","finished":true}`))
	if err != nil {
		t.Fatal(err)
	}
	want := Meta{AgentType: "Explore", Description: "find tests", Finished: true}
	if got != want {
		t.Errorf("ParseMeta = %+v, want %+v", got, want)
	}
	if _, err := ParseMeta([]byte(`{`)); !errors.Is(err, ErrMalformed) {
		t.Errorf("bad meta error = %v, want ErrMalformed", err)
	}
}

func TestKindString(t *testing.T) {
	if s := KindFileChange.String(); s != "FileChange" {
		t.Errorf("String() = %q", s)
	}
	if s := Kind(0).String(); s != "Kind(invalid)" {
		t.Errorf("zero Kind String() = %q", s)
	}
}

func TestCauseString(t *testing.T) {
	if s := CauseUserToolUse.String(); s != "user (tool use)" {
		t.Errorf("String() = %q", s)
	}
	if s := Cause(0).String(); s != "Cause(invalid)" {
		t.Errorf("zero Cause String() = %q", s)
	}
}
