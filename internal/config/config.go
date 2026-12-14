// Package config resolves agent-dash's runtime settings and manages its
// config file.
//
// Settings come from three layers, lowest priority first:
//
//  1. Built-in defaults (see Defaults).
//  2. The config file written by "agent-dash init" (see Load and Save),
//     applied with File.Apply. It holds the agent home and optional
//     settings such as raw event retention.
//  3. Command-line flags, applied by the caller.
//
// After the layers are applied, call Config.Normalize to expand ~ and make
// every path absolute.
package config

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/BurntSushi/toml"
)

// appName names the per-user config and data subdirectories.
const appName = "agent-dash"

// Default values for durations.
const (
	DefaultIdleAfter    = 2 * time.Minute
	DefaultRawRetention = 30 * 24 * time.Hour
)

// ErrNoConfig is returned by Load when the config file does not exist,
// which means "agent-dash init" has not run yet.
var ErrNoConfig = errors.New("no config file")

// Config holds the resolved runtime settings.
type Config struct {
	LocalCodingAgentDir string        // agent home, from the config file (e.g. ~/.claude)
	ProjectDir          string        // project to monitor; default: current directory
	DBPath              string        // SQLite history; default: ~/.local/share/agent-dash/agent-dash.db
	IdleAfter           time.Duration // inactivity before an agent shows as idle
	RawRetention        time.Duration // how long raw events are kept before pruning
	LogPath             string        // diagnostic log; default: <user cache dir>/agent-dash/agent-dash.log
	DebugEvents         bool          // print normalized events to stderr instead of the TUI
}

// File is the on-disk config file format. Its keys are part of the public
// API: rename them only with a migration and a changelog entry.
type File struct {
	// LocalCodingAgentDir is the coding agent's data directory.
	LocalCodingAgentDir string `toml:"agent_home"`
	// RawRetentionDays is how many days raw events are kept. Zero or
	// absent means DefaultRawRetention.
	RawRetentionDays int `toml:"raw_retention_days,omitzero"`
}

// Apply copies the settings that are set in f onto c. Settings left at
// their zero value in f keep the value already in c.
func (f File) Apply(c *Config) {
	if f.LocalCodingAgentDir != "" {
		c.LocalCodingAgentDir = f.LocalCodingAgentDir
	}
	if f.RawRetentionDays > 0 {
		c.RawRetention = time.Duration(f.RawRetentionDays) * 24 * time.Hour
	}
}

// Defaults returns the built-in settings. LocalCodingAgentDir is left empty
// because it must come from the config file. Paths may still contain ~;
// call Normalize after applying the config file and flags.
func Defaults() (Config, error) {
	cwd, err := os.Getwd()
	if err != nil {
		return Config{}, fmt.Errorf("finding current directory: %w", err)
	}
	dataDir, err := dataHome()
	if err != nil {
		return Config{}, err
	}
	cacheDir, err := os.UserCacheDir()
	if err != nil {
		return Config{}, fmt.Errorf("finding user cache directory: %w", err)
	}
	return Config{
		ProjectDir:   cwd,
		DBPath:       filepath.Join(dataDir, appName, appName+".db"),
		IdleAfter:    DefaultIdleAfter,
		RawRetention: DefaultRawRetention,
		LogPath:      filepath.Join(cacheDir, appName, appName+".log"),
	}, nil
}

// Normalize expands a leading ~ in every path field and makes it absolute.
// It does not touch the filesystem.
func (c *Config) Normalize() error {
	home, err := os.UserHomeDir()
	if err != nil {
		return fmt.Errorf("finding home directory: %w", err)
	}
	for _, p := range []*string{&c.LocalCodingAgentDir, &c.ProjectDir, &c.DBPath, &c.LogPath} {
		if *p == "" {
			continue
		}
		if *p, err = expandPath(*p, home); err != nil {
			return err
		}
	}
	return nil
}

// FilePath returns the config file location:
// $XDG_CONFIG_HOME/agent-dash/config.toml, falling back to
// ~/.config/agent-dash/config.toml on every platform.
func FilePath() (string, error) {
	base := os.Getenv("XDG_CONFIG_HOME")
	if !filepath.IsAbs(base) { // the XDG spec says to ignore relative values
		home, err := os.UserHomeDir()
		if err != nil {
			return "", fmt.Errorf("finding home directory: %w", err)
		}
		base = filepath.Join(home, ".config")
	}
	return filepath.Join(base, appName, "config.toml"), nil
}

// Load reads the config file at path. It returns an error wrapping
// ErrNoConfig if the file does not exist.
func Load(path string) (File, error) {
	var f File
	if _, err := toml.DecodeFile(path, &f); err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return File{}, fmt.Errorf("%w at %s", ErrNoConfig, path)
		}
		return File{}, fmt.Errorf("reading config %s: %w", path, err)
	}
	if f.RawRetentionDays < 0 {
		return File{}, fmt.Errorf("config %s: raw_retention_days must not be negative, got %d", path, f.RawRetentionDays)
	}
	return f, nil
}

// Save writes f to path, creating parent directories and replacing any
// existing file. The write is atomic: readers see the old file or the new
// one, never a partial write.
func Save(path string, f File) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return fmt.Errorf("creating config directory: %w", err)
	}
	tmp, err := os.CreateTemp(dir, ".config-*.toml")
	if err != nil {
		return fmt.Errorf("writing config: %w", err)
	}
	defer os.Remove(tmp.Name()) // no-op after a successful rename

	if err := toml.NewEncoder(tmp).Encode(f); err != nil {
		tmp.Close()
		return fmt.Errorf("writing config: %w", err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("writing config: %w", err)
	}
	if err := os.Rename(tmp.Name(), path); err != nil {
		return fmt.Errorf("writing config: %w", err)
	}
	return nil
}

// DetectAgentHome returns the first known agent home location that passes
// ValidateAgentHome: $CLAUDE_CONFIG_DIR if set, then ~/.claude. It returns
// false if none is found.
func DetectAgentHome() (string, bool) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", false
	}
	var candidates []string
	if env := os.Getenv("CLAUDE_CONFIG_DIR"); env != "" {
		candidates = append(candidates, env)
	}
	candidates = append(candidates, filepath.Join(home, ".claude"))

	for _, c := range candidates {
		p, err := expandPath(c, home)
		if err != nil {
			continue
		}
		if ValidateAgentHome(p) == nil {
			return p, true
		}
	}
	return "", false
}

// ProjectsDir returns the folder under the agent home that holds one
// transcript folder per working directory.
func (c Config) ProjectsDir() string { return projectsDir(c.LocalCodingAgentDir) }

// projectsDir returns agentHome's projects folder.
func projectsDir(agentHome string) string { return filepath.Join(agentHome, "projects") }

// ValidateAgentHome checks that dir contains a projects subdirectory, where
// the coding agent keeps its transcripts.
func ValidateAgentHome(dir string) error {
	projects := projectsDir(dir)
	info, err := os.Stat(projects)
	switch {
	case err == nil && info.IsDir():
		return nil
	case err == nil || errors.Is(err, fs.ErrNotExist):
		return fmt.Errorf(
			"no agent projects directory at %s; run \"agent-dash init --agent-home PATH\" to point at your coding agent's data directory",
			projects)
	default:
		return fmt.Errorf("checking %s: %w", projects, err)
	}
}

// ValidateProjectDir checks that dir exists and is a directory. Without
// this, a mistyped project path would show an empty dashboard that looks
// the same as "no agents running".
func ValidateProjectDir(dir string) error {
	info, err := os.Stat(dir)
	switch {
	case err == nil && info.IsDir():
		return nil
	case err == nil:
		return fmt.Errorf("project directory %s is not a directory; check --project-dir", dir)
	case errors.Is(err, fs.ErrNotExist):
		return fmt.Errorf("project directory %s does not exist; check --project-dir", dir)
	default:
		return fmt.Errorf("checking project directory %s: %w", dir, err)
	}
}

// dataHome returns $XDG_DATA_HOME, falling back to ~/.local/share.
func dataHome() (string, error) {
	if d := os.Getenv("XDG_DATA_HOME"); filepath.IsAbs(d) {
		return d, nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", fmt.Errorf("finding home directory: %w", err)
	}
	return filepath.Join(home, ".local", "share"), nil
}

// ExpandPath replaces a leading ~ in p with the user's home directory and
// makes the result absolute. It does not touch the filesystem.
func ExpandPath(p string) (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", fmt.Errorf("finding home directory: %w", err)
	}
	return expandPath(p, home)
}

// expandPath replaces a leading ~ with home and makes the path absolute.
// Only "~" and "~/..." are expanded; "~user" forms are left alone.
func expandPath(p, home string) (string, error) {
	if p == "~" {
		p = home
	} else if strings.HasPrefix(p, "~/") || strings.HasPrefix(p, `~\`) {
		p = filepath.Join(home, p[2:])
	}
	abs, err := filepath.Abs(p)
	if err != nil {
		return "", fmt.Errorf("resolving path %q: %w", p, err)
	}
	return abs, nil
}
