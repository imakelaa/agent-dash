package transcript

import (
	"path/filepath"
	"testing"
)

func TestSummarize(t *testing.T) {
	file := filepath.Join("repo", "cmd", "main.go")
	tests := []struct {
		tool, input, want string
	}{
		{"Bash", `{"command":"go test ./...","description":"run tests"}`, "go test ./..."},
		{"Bash", `{"command":"  cat <<EOF\nsecret\nEOF"}`, "cat <<EOF"},
		{"Edit", `{"file_path":` + quote(file) + `}`, "main.go"},
		{"Grep", `{"pattern":"TODO","path":"."}`, "pattern: TODO"},
		{"Task", `{"description":"find callers","prompt":"..."}`, "find callers"},
		{"mcp__srv__tool", `{"q":"x"}`, ""}, // unknown tool
		{"Read", `{"offset":3}`, ""},        // field missing
		{"Read", `{"file_path":7}`, ""},     // wrong type
		{"Bash", `not json`, ""},
		{"Bash", ``, ""},
	}
	for _, tt := range tests {
		if got := summarize(tt.tool, []byte(tt.input)); got != tt.want {
			t.Errorf("summarize(%s, %s) = %q, want %q", tt.tool, tt.input, got, tt.want)
		}
	}
}

// quote returns s as a JSON string literal, escaping Windows backslashes.
func quote(s string) string {
	b := []byte{'"'}
	for _, c := range []byte(s) {
		if c == '\\' || c == '"' {
			b = append(b, '\\')
		}
		b = append(b, c)
	}
	return string(append(b, '"'))
}
