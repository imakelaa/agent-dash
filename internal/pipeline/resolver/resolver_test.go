package resolver

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func TestEncode(t *testing.T) {
	tests := []struct{ in, want string }{
		{"/Users/kay/code/telephoto", "-Users-kay-code-telephoto"},
		{"/a/b/.claude/worktrees/feat-auth", "-a-b--claude-worktrees-feat-auth"},
		{"/x/my_repo v2", "-x-my-repo-v2"},
		{`C:\Users\kay\repo`, "C--Users-kay-repo"},
		{"/x/café", "-x-caf--"}, // each byte of a multi-byte rune becomes '-'
	}
	for _, tt := range tests {
		if got := encode(tt.in); got != tt.want {
			t.Errorf("encode(%q) = %q, want %q", tt.in, got, tt.want)
		}
	}
}

func TestWithin(t *testing.T) {
	base := filepath.FromSlash("/x/telephoto")
	tests := []struct {
		path string
		want bool
	}{
		{"/x/telephoto", true},
		{"/x/telephoto/sub/dir", true},
		{"/x/telephoto-v2", false},
		{"/x", false},
		{"/y/telephoto", false},
	}
	for _, tt := range tests {
		if got := within(base, filepath.FromSlash(tt.path)); got != tt.want {
			t.Errorf("within(%q, %q) = %v, want %v", base, tt.path, got, tt.want)
		}
	}
}

// writeTranscript creates projectsDir/<name>/session.jsonl. Each record
// becomes one JSON line; a record without "cwd" mimics a stub session.
func writeTranscript(t *testing.T, projectsDir, name string, records ...map[string]string) string {
	t.Helper()
	dir := filepath.Join(projectsDir, name)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	var data []byte
	for _, r := range records {
		line, err := json.Marshal(r)
		if err != nil {
			t.Fatal(err)
		}
		data = append(append(data, line...), '\n')
	}
	if err := os.WriteFile(filepath.Join(dir, "session.jsonl"), data, 0o644); err != nil {
		t.Fatal(err)
	}
	return dir
}

func TestFindTranscriptDirs(t *testing.T) {
	base := canonical(t.TempDir())
	projects := filepath.Join(base, "projects")
	root := filepath.Join(base, "code", "tele-photo")
	linked := filepath.Join(base, "elsewhere", "feat")
	claudeWt := filepath.Join(root, ".claude", "worktrees", "gone")
	wts := []worktree{{path: root, branch: "main"}, {path: linked, branch: "feat"}}

	stub := map[string]string{"type": "ai-title"}
	cwd := func(p string) map[string]string { return map[string]string{"cwd": p} }

	mainDir := writeTranscript(t, projects, encode(root), stub, cwd(root))
	linkedDir := writeTranscript(t, projects, encode(linked), cwd(filepath.Join(linked, "pkg")))
	goneDir := writeTranscript(t, projects, encode(claudeWt), cwd(claudeWt))
	// Prefix match whose cwd is unknown: can't be confirmed, dropped.
	writeTranscript(t, projects, encode(root)+worktreeMarker+"nocwd", stub)
	// A sibling project sharing the name prefix.
	writeTranscript(t, projects, encode(root)+"-v2", cwd(root+"-v2"))
	// A stray file in projects/ is ignored.
	if err := os.WriteFile(filepath.Join(projects, "note.txt"), nil, 0o644); err != nil {
		t.Fatal(err)
	}

	got, err := findTranscriptDirs(projects, root, wts)
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]TranscriptDir{
		mainDir:   {Path: mainDir, Worktree: root, Branch: "main"},
		linkedDir: {Path: linkedDir, Worktree: filepath.Join(linked, "pkg"), Branch: "feat"},
		goneDir:   {Path: goneDir, Worktree: claudeWt, Branch: "main"}, // inside root's tree
	}
	if !reflect.DeepEqual(byPath(got), want) {
		t.Errorf("findTranscriptDirs() =\n%+v\nwant\n%+v", byPath(got), want)
	}
}

func TestFindTranscriptDirsRejectsCollidingCwd(t *testing.T) {
	base := canonical(t.TempDir())
	projects := filepath.Join(base, "projects")
	root := filepath.Join(base, "tele-photo")
	other := filepath.Join(base, "tele.photo") // encodes to the same name
	if encode(other) != encode(root) {
		t.Fatal("test setup: expected an encoding collision")
	}
	writeTranscript(t, projects, encode(root), map[string]string{"cwd": other})

	got, err := findTranscriptDirs(projects, root, []worktree{{path: root}})
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 0 {
		t.Errorf("got %+v, want the colliding folder rejected", got)
	}
}

// A session that started outside the project and moved in (e.g. with /cd)
// records an outside cwd first. It must not hide the folder's other
// sessions, even when it sorts first.
func TestFindTranscriptDirsKeepsFolderWithMixedCwds(t *testing.T) {
	base := canonical(t.TempDir())
	projects := filepath.Join(base, "projects")
	root := filepath.Join(base, "code", "repo")
	dir := filepath.Join(projects, encode(root))
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	files := map[string]string{
		"aaa-moved-in.jsonl": `{"cwd":"` + base + `"}` + "\n",
		"bbb-native.jsonl":   `{"cwd":"` + root + `"}` + "\n",
	}
	for name, data := range files {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(data), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	got, err := findTranscriptDirs(projects, root, []worktree{{path: root, branch: "main"}})
	if err != nil {
		t.Fatal(err)
	}
	want := []TranscriptDir{{Path: dir, Worktree: root, Branch: "main"}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %+v, want %+v", got, want)
	}
}

func TestFindTranscriptDirsKeepsUnverifiedExactMatch(t *testing.T) {
	base := canonical(t.TempDir())
	projects := filepath.Join(base, "projects")
	root := filepath.Join(base, "repo")
	dir := writeTranscript(t, projects, encode(root), map[string]string{"type": "ai-title"})

	got, err := findTranscriptDirs(projects, root, []worktree{{path: root, branch: "main"}})
	if err != nil {
		t.Fatal(err)
	}
	want := []TranscriptDir{{Path: dir, Worktree: root, Branch: "main"}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %+v, want %+v", got, want)
	}
}

func TestFindTranscriptDirsMissingProjectsDir(t *testing.T) {
	if _, err := findTranscriptDirs(filepath.Join(t.TempDir(), "nope"), "/r", nil); err == nil {
		t.Error("want an error for a missing projects dir")
	}
}

func byPath(dirs []TranscriptDir) map[string]TranscriptDir {
	m := make(map[string]TranscriptDir, len(dirs))
	for _, d := range dirs {
		m[d.Path] = d
	}
	return m
}
