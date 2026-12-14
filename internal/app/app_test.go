package app

import (
	"bytes"
	"context"
	"flag"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/imakelaa/agent-dash/internal/config"
)

// fakeHome points every directory agent-dash reads or writes at a temp
// directory so tests never touch the real user's files.
func fakeHome(t *testing.T) string {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home) // Windows
	t.Setenv("XDG_CONFIG_HOME", "")
	t.Setenv("XDG_DATA_HOME", "")
	t.Setenv("XDG_CACHE_HOME", filepath.Join(home, ".cache")) // Linux
	t.Setenv("LocalAppData", filepath.Join(home, "LocalAppData"))
	t.Setenv("CLAUDE_CONFIG_DIR", "")
	return home
}

// makeAgentHome creates a valid agent home (one with a projects dir).
func makeAgentHome(t *testing.T, dir string) string {
	t.Helper()
	if err := os.MkdirAll(filepath.Join(dir, "projects"), 0o755); err != nil {
		t.Fatal(err)
	}
	return dir
}

// run calls Run with the given stdin text and returns the exit code and
// captured output.
func run(t *testing.T, ctx context.Context, stdin string, args ...string) (int, string, string) {
	t.Helper()
	var out, errOut bytes.Buffer
	code := Run(ctx, args, strings.NewReader(stdin), &out, &errOut)
	return code, out.String(), errOut.String()
}

func loadConfig(t *testing.T) config.File {
	t.Helper()
	path, err := config.FilePath()
	if err != nil {
		t.Fatal(err)
	}
	f, err := config.Load(path)
	if err != nil {
		t.Fatal(err)
	}
	return f
}

func TestVersionNeedsNoSetup(t *testing.T) {
	fakeHome(t)
	code, out, _ := run(t, context.Background(), "", "--version")
	if code != exitOK || !strings.Contains(out, "agent-dash "+Version) {
		t.Fatalf("code=%d out=%q", code, out)
	}
}

func TestInitWithFlag(t *testing.T) {
	home := fakeHome(t)
	agent := makeAgentHome(t, filepath.Join(home, "custom-agent"))

	code, _, errOut := run(t, context.Background(), "", "init", "--agent-home", agent)
	if code != exitOK {
		t.Fatalf("code=%d stderr=%q", code, errOut)
	}
	if got := loadConfig(t).LocalCodingAgentDir; got != agent {
		t.Errorf("saved agent home = %q, want %q", got, agent)
	}
}

func TestInitWithFlagExpandsTilde(t *testing.T) {
	home := fakeHome(t)
	agent := makeAgentHome(t, filepath.Join(home, "agent"))

	if code, _, errOut := run(t, context.Background(), "", "init", "--agent-home", "~/agent"); code != exitOK {
		t.Fatalf("code=%d stderr=%q", code, errOut)
	}
	if got := loadConfig(t).LocalCodingAgentDir; got != agent {
		t.Errorf("saved agent home = %q, want %q", got, agent)
	}
}

func TestInitWithInvalidFlag(t *testing.T) {
	home := fakeHome(t)
	code, _, errOut := run(t, context.Background(), "", "init", "--agent-home", filepath.Join(home, "missing"))
	if code != exitError || !strings.Contains(errOut, "--agent-home") {
		t.Fatalf("code=%d stderr=%q", code, errOut)
	}
}

func TestInitDetectPrompt(t *testing.T) {
	tests := []struct {
		name     string
		stdin    string
		wantCode int
		wantSave bool
	}{
		{"enter accepts", "\n", exitOK, true},
		{"y accepts", "y\n", exitOK, true},
		{"YES accepts without newline", "YES", exitOK, true},
		{"n declines", "n\n", exitError, false},
		{"closed stdin declines", "", exitError, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			home := fakeHome(t)
			agent := makeAgentHome(t, filepath.Join(home, ".claude"))

			code, out, errOut := run(t, context.Background(), tt.stdin, "init")
			if code != tt.wantCode {
				t.Fatalf("code=%d want %d; stderr=%q", code, tt.wantCode, errOut)
			}
			if !strings.Contains(out, "Use "+agent+" as the agent home? [Y/n]") {
				t.Errorf("prompt missing from stdout %q", out)
			}
			path, _ := config.FilePath()
			_, err := config.Load(path)
			if saved := err == nil; saved != tt.wantSave {
				t.Errorf("config saved = %v, want %v", saved, tt.wantSave)
			}
		})
	}
}

func TestInitNothingDetected(t *testing.T) {
	fakeHome(t)
	code, _, errOut := run(t, context.Background(), "\n", "init")
	if code != exitError || !strings.Contains(errOut, "--agent-home") {
		t.Fatalf("code=%d stderr=%q", code, errOut)
	}
}

func TestInitKeepsOtherSettings(t *testing.T) {
	home := fakeHome(t)
	agent := makeAgentHome(t, filepath.Join(home, "agent"))
	path, _ := config.FilePath()
	if err := config.Save(path, config.File{LocalCodingAgentDir: "/old", RawRetentionDays: 7}); err != nil {
		t.Fatal(err)
	}

	if code, _, errOut := run(t, context.Background(), "", "init", "--agent-home", agent); code != exitOK {
		t.Fatalf("code=%d stderr=%q", code, errOut)
	}
	if f := loadConfig(t); f.LocalCodingAgentDir != agent || f.RawRetentionDays != 7 {
		t.Errorf("config = %+v, want agent home replaced and retention kept", f)
	}
}

func TestBadFlagIsUsageError(t *testing.T) {
	fakeHome(t)
	for _, args := range [][]string{{"--nope"}, {"init", "--nope"}, {"stray-arg"}} {
		if code, _, _ := run(t, context.Background(), "", args...); code != exitUsage {
			t.Errorf("Run(%q) code = %d, want %d", args, code, exitUsage)
		}
	}
}

func TestHelpIsSuccess(t *testing.T) {
	fakeHome(t)
	if code, _, errOut := run(t, context.Background(), "", "-h"); code != exitOK || !strings.Contains(errOut, "-project-dir") {
		t.Fatalf("code=%d stderr=%q", code, errOut)
	}
}

// cancelled returns an already-cancelled context so debug mode returns at
// once instead of waiting for Ctrl-C.
func cancelled() context.Context {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	return ctx
}

func TestDashFirstRunRunsInit(t *testing.T) {
	home := fakeHome(t)
	agent := makeAgentHome(t, filepath.Join(home, ".claude"))

	code, out, errOut := run(t, cancelled(), "\n", "--debug-events")
	if code != exitOK {
		t.Fatalf("code=%d stderr=%q", code, errOut)
	}
	if !strings.Contains(out, "first-time setup") {
		t.Errorf("stdout %q does not mention setup", out)
	}
	if got := loadConfig(t).LocalCodingAgentDir; got != agent {
		t.Errorf("saved agent home = %q, want %q", got, agent)
	}
	if !strings.Contains(errOut, "debug events") {
		t.Errorf("stderr %q: debug mode did not start", errOut)
	}
}

func TestDashStaleAgentHome(t *testing.T) {
	home := fakeHome(t)
	path, _ := config.FilePath()
	if err := config.Save(path, config.File{LocalCodingAgentDir: filepath.Join(home, "gone")}); err != nil {
		t.Fatal(err)
	}
	if code, _, errOut := run(t, cancelled(), "", "--debug-events"); code != exitError || !strings.Contains(errOut, "--agent-home") {
		t.Fatalf("code=%d stderr=%q", code, errOut)
	}
}

func TestDashRejectsMissingProjectDir(t *testing.T) {
	home := fakeHome(t)
	agent := makeAgentHome(t, filepath.Join(home, "agent"))
	path, _ := config.FilePath()
	if err := config.Save(path, config.File{LocalCodingAgentDir: agent}); err != nil {
		t.Fatal(err)
	}
	missing := filepath.Join(home, "no-such-project")
	code, _, errOut := run(t, cancelled(), "", "--debug-events", "--project-dir", missing)
	if code != exitError || !strings.Contains(errOut, "does not exist") {
		t.Fatalf("code=%d stderr=%q", code, errOut)
	}
}

func TestDashRejectsNonPositiveIdleAfter(t *testing.T) {
	home := fakeHome(t)
	agent := makeAgentHome(t, filepath.Join(home, "agent"))
	path, _ := config.FilePath()
	if err := config.Save(path, config.File{LocalCodingAgentDir: agent}); err != nil {
		t.Fatal(err)
	}
	if code, _, errOut := run(t, cancelled(), "", "--debug-events", "--idle-after", "0s"); code != exitError || !strings.Contains(errOut, "idle-after") {
		t.Fatalf("code=%d stderr=%q", code, errOut)
	}
}

func TestApplyFlagsOnlyTypedFlags(t *testing.T) {
	fileValues := config.Config{ProjectDir: "/from/file", DBPath: "/file.db", IdleAfter: 5 * time.Minute}

	tests := []struct {
		name string
		args []string
		want config.Config
	}{
		{"no flags keeps file values", nil, fileValues},
		{
			"typed flags override",
			[]string{"--db", "/flag.db", "--idle-after", "30s", "--debug-events"},
			config.Config{ProjectDir: "/from/file", DBPath: "/flag.db", IdleAfter: 30 * time.Second, DebugEvents: true},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var fl dashFlags
			fs := flag.NewFlagSet("test", flag.ContinueOnError)
			fs.StringVar(&fl.projectDir, "project-dir", "", "")
			fs.StringVar(&fl.dbPath, "db", "", "")
			fs.DurationVar(&fl.idleAfter, "idle-after", config.DefaultIdleAfter, "")
			fs.BoolVar(&fl.debugEvents, "debug-events", false, "")
			if err := fs.Parse(tt.args); err != nil {
				t.Fatal(err)
			}
			cfg := fileValues
			applyFlags(&cfg, fs, fl)
			if cfg != tt.want {
				t.Errorf("got %+v, want %+v", cfg, tt.want)
			}
		})
	}
}

func TestSetupLogging(t *testing.T) {
	path := filepath.Join(t.TempDir(), "nested", "agent-dash.log")
	logger, closeLog, err := setupLogging(path)
	if err != nil {
		t.Fatal(err)
	}
	logger.Info("hello", "k", "v")
	closeLog()

	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), "msg=hello") {
		t.Errorf("log = %q, want the logged message", data)
	}
}
