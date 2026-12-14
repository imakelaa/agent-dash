package config

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// fakeHome points the home, config, data and cache dirs at a temp directory
// so tests never touch the real user's files.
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

func mkdir(t *testing.T, path string) {
	t.Helper()
	if err := os.MkdirAll(path, 0o755); err != nil {
		t.Fatal(err)
	}
}

func TestDefaults(t *testing.T) {
	home := fakeHome(t)

	cfg, err := Defaults()
	if err != nil {
		t.Fatalf("Defaults() error = %v", err)
	}

	if cfg.LocalCodingAgentDir != "" {
		t.Errorf("LocalCodingAgentDir = %q, want empty (comes from config file)", cfg.LocalCodingAgentDir)
	}
	cwd, _ := os.Getwd()
	if cfg.ProjectDir != cwd {
		t.Errorf("ProjectDir = %q, want %q", cfg.ProjectDir, cwd)
	}
	if want := filepath.Join(home, ".local", "share", "agent-dash", "agent-dash.db"); cfg.DBPath != want {
		t.Errorf("DBPath = %q, want %q", cfg.DBPath, want)
	}
	if !strings.HasPrefix(cfg.LogPath, home) || filepath.Base(cfg.LogPath) != "agent-dash.log" {
		t.Errorf("LogPath = %q, want agent-dash.log under %q", cfg.LogPath, home)
	}
	if cfg.IdleAfter != DefaultIdleAfter {
		t.Errorf("IdleAfter = %v, want %v", cfg.IdleAfter, DefaultIdleAfter)
	}
	if cfg.RawRetention != DefaultRawRetention {
		t.Errorf("RawRetention = %v, want %v", cfg.RawRetention, DefaultRawRetention)
	}
	if cfg.DebugEvents {
		t.Error("DebugEvents = true, want false")
	}
}

func TestDefaultsXDGDataHome(t *testing.T) {
	home := fakeHome(t)
	data := filepath.Join(home, "data")
	t.Setenv("XDG_DATA_HOME", data)

	cfg, err := Defaults()
	if err != nil {
		t.Fatal(err)
	}
	if want := filepath.Join(data, "agent-dash", "agent-dash.db"); cfg.DBPath != want {
		t.Errorf("DBPath = %q, want %q", cfg.DBPath, want)
	}
}

func TestNormalize(t *testing.T) {
	home := fakeHome(t)
	cfg := Config{
		LocalCodingAgentDir: "~/.claude",
		ProjectDir:          "rel",
		DBPath:              "~/db/x.db",
	}
	if err := cfg.Normalize(); err != nil {
		t.Fatal(err)
	}
	if want := filepath.Join(home, ".claude"); cfg.LocalCodingAgentDir != want {
		t.Errorf("LocalCodingAgentDir = %q, want %q", cfg.LocalCodingAgentDir, want)
	}
	if !filepath.IsAbs(cfg.ProjectDir) {
		t.Errorf("ProjectDir = %q, want absolute", cfg.ProjectDir)
	}
	if want := filepath.Join(home, "db", "x.db"); cfg.DBPath != want {
		t.Errorf("DBPath = %q, want %q", cfg.DBPath, want)
	}
	if cfg.LogPath != "" {
		t.Errorf("LogPath = %q, want it left empty", cfg.LogPath)
	}
}

func TestFilePath(t *testing.T) {
	home := fakeHome(t)

	got, err := FilePath()
	if err != nil {
		t.Fatal(err)
	}
	if want := filepath.Join(home, ".config", "agent-dash", "config.toml"); got != want {
		t.Errorf("FilePath() = %q, want %q", got, want)
	}

	xdg := filepath.Join(home, "xdg")
	t.Setenv("XDG_CONFIG_HOME", xdg)
	got, _ = FilePath()
	if want := filepath.Join(xdg, "agent-dash", "config.toml"); got != want {
		t.Errorf("FilePath() with XDG_CONFIG_HOME = %q, want %q", got, want)
	}

	t.Setenv("XDG_CONFIG_HOME", "relative") // ignored per XDG spec
	got, _ = FilePath()
	if want := filepath.Join(home, ".config", "agent-dash", "config.toml"); got != want {
		t.Errorf("FilePath() with relative XDG_CONFIG_HOME = %q, want %q", got, want)
	}
}

func TestSaveLoadRoundTrip(t *testing.T) {
	path := filepath.Join(t.TempDir(), "nested", "config.toml")
	want := File{LocalCodingAgentDir: filepath.FromSlash("/agents/home"), RawRetentionDays: 7}

	if err := Save(path, want); err != nil {
		t.Fatalf("Save() error = %v", err)
	}
	got, err := Load(path)
	if err != nil {
		t.Fatalf("Load() error = %v", err)
	}
	if got != want {
		t.Errorf("Load() = %+v, want %+v", got, want)
	}

	// Saving again overwrites.
	want.LocalCodingAgentDir = filepath.FromSlash("/other")
	if err := Save(path, want); err != nil {
		t.Fatal(err)
	}
	if got, _ = Load(path); got != want {
		t.Errorf("after overwrite Load() = %+v, want %+v", got, want)
	}
}

func TestLoadMissing(t *testing.T) {
	_, err := Load(filepath.Join(t.TempDir(), "config.toml"))
	if !errors.Is(err, ErrNoConfig) {
		t.Errorf("Load() error = %v, want ErrNoConfig", err)
	}
}

func TestLoadMalformed(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.toml")
	if err := os.WriteFile(path, []byte("agent_home = [unterminated"), 0o644); err != nil {
		t.Fatal(err)
	}
	_, err := Load(path)
	if err == nil || errors.Is(err, ErrNoConfig) {
		t.Errorf("Load() error = %v, want a parse error", err)
	}
}

func TestLoadNegativeRetention(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.toml")
	if err := os.WriteFile(path, []byte("raw_retention_days = -1\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := Load(path); err == nil {
		t.Error("Load() error = nil, want error for negative raw_retention_days")
	}
}

func TestSaveOmitsUnsetRetention(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.toml")
	if err := Save(path, File{LocalCodingAgentDir: "/a"}); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(data), "raw_retention_days") {
		t.Errorf("config file %q should omit unset raw_retention_days", data)
	}
}

func TestFileApply(t *testing.T) {
	base := Config{LocalCodingAgentDir: "/old", RawRetention: DefaultRawRetention}

	// Zero-valued fields leave the config alone.
	cfg := base
	File{}.Apply(&cfg)
	if cfg != base {
		t.Errorf("empty File.Apply changed config: %+v, want %+v", cfg, base)
	}

	cfg = base
	File{LocalCodingAgentDir: "/new", RawRetentionDays: 7}.Apply(&cfg)
	if cfg.LocalCodingAgentDir != "/new" {
		t.Errorf("LocalCodingAgentDir = %q, want /new", cfg.LocalCodingAgentDir)
	}
	if want := 7 * 24 * time.Hour; cfg.RawRetention != want {
		t.Errorf("RawRetention = %v, want %v", cfg.RawRetention, want)
	}
}

func TestValidateAgentHome(t *testing.T) {
	dir := t.TempDir()

	err := ValidateAgentHome(dir)
	if err == nil {
		t.Fatal("ValidateAgentHome() = nil, want error for missing projects dir")
	}
	if !strings.Contains(err.Error(), "--agent-home") {
		t.Errorf("error %q should suggest --agent-home", err)
	}

	mkdir(t, filepath.Join(dir, "projects"))
	if err := ValidateAgentHome(dir); err != nil {
		t.Errorf("ValidateAgentHome() = %v, want nil", err)
	}
}

func TestValidateProjectDir(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "file.txt")
	if err := os.WriteFile(file, nil, 0o644); err != nil {
		t.Fatal(err)
	}

	tests := []struct {
		name    string
		path    string
		wantErr string // substring; empty means no error
	}{
		{"existing dir", dir, ""},
		{"missing", filepath.Join(dir, "typo"), "does not exist"},
		{"regular file", file, "not a directory"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := ValidateProjectDir(tt.path)
			if tt.wantErr == "" {
				if err != nil {
					t.Errorf("ValidateProjectDir() = %v, want nil", err)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), tt.wantErr) || !strings.Contains(err.Error(), "--project-dir") {
				t.Errorf("ValidateProjectDir() = %v, want error mentioning %q and --project-dir", err, tt.wantErr)
			}
		})
	}
}

func TestDetectAgentHome(t *testing.T) {
	home := fakeHome(t)

	if got, ok := DetectAgentHome(); ok {
		t.Fatalf("DetectAgentHome() = %q, true; want not found", got)
	}

	mkdir(t, filepath.Join(home, ".claude", "projects"))
	if got, ok := DetectAgentHome(); !ok || got != filepath.Join(home, ".claude") {
		t.Errorf("DetectAgentHome() = %q, %v; want ~/.claude", got, ok)
	}

	// CLAUDE_CONFIG_DIR wins when valid.
	custom := filepath.Join(home, "custom")
	mkdir(t, filepath.Join(custom, "projects"))
	t.Setenv("CLAUDE_CONFIG_DIR", custom)
	if got, ok := DetectAgentHome(); !ok || got != custom {
		t.Errorf("DetectAgentHome() = %q, %v; want %q", got, ok, custom)
	}
}

func TestExpandPath(t *testing.T) {
	home := filepath.FromSlash("/home/test")
	if abs, _ := filepath.Abs(home); abs != home {
		home = abs // Windows adds a drive letter
	}

	tests := []struct {
		in, want string
	}{
		{"~", home},
		{"~/.claude", filepath.Join(home, ".claude")},
		{filepath.Join(home, "x"), filepath.Join(home, "x")},
	}
	for _, tt := range tests {
		got, err := expandPath(tt.in, home)
		if err != nil {
			t.Errorf("expandPath(%q) error = %v", tt.in, err)
			continue
		}
		if got != tt.want {
			t.Errorf("expandPath(%q) = %q, want %q", tt.in, got, tt.want)
		}
	}

	// Relative paths become absolute.
	got, _ := expandPath("rel", home)
	if !filepath.IsAbs(got) {
		t.Errorf("expandPath(%q) = %q, want absolute path", "rel", got)
	}
}

func TestExpandPathUsesUserHome(t *testing.T) {
	home := fakeHome(t)
	got, err := ExpandPath("~/agent")
	if err != nil {
		t.Fatal(err)
	}
	if want := filepath.Join(home, "agent"); got != want {
		t.Errorf("ExpandPath(~/agent) = %q, want %q", got, want)
	}
}
