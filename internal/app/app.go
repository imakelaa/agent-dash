// Package app wires agent-dash together: it parses the command line,
// resolves settings, runs first-time setup and starts either the dashboard
// or the debug event stream. It holds no UI code.
//
// Run is the single entry point. It takes its input and output streams as
// arguments and returns an exit code, so tests can drive it end to end
// without touching the real terminal or exiting the test process.
package app

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/imakelaa/agent-dash/internal/config"
	"github.com/imakelaa/agent-dash/internal/pipeline"
	"github.com/imakelaa/agent-dash/internal/pipeline/collector"
	"github.com/imakelaa/agent-dash/internal/pipeline/gitscan"
	"github.com/imakelaa/agent-dash/internal/pipeline/resolver"
	"github.com/imakelaa/agent-dash/internal/store"
	"github.com/imakelaa/agent-dash/internal/ui"
)

// Version is the program version printed by --version. The main package
// sets it from its build-time version string.
var Version = "dev"

// Exit codes returned by Run.
const (
	exitOK    = 0
	exitError = 1 // runtime failure
	exitUsage = 2 // bad flags or arguments, matching the flag package
)

// cli carries the I/O streams shared by every subcommand.
type cli struct {
	stdin  io.Reader
	stdout io.Writer
	stderr io.Writer
}

// Run executes agent-dash with args (the command line without the program
// name) and returns the process exit code. "init" as the first argument
// runs setup; anything else runs the dashboard.
func Run(ctx context.Context, args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	c := &cli{stdin: stdin, stdout: stdout, stderr: stderr}
	if len(args) > 0 && args[0] == "init" {
		return c.runInit(args[1:])
	}
	return c.runDash(ctx, args)
}

// runInit implements "agent-dash init [--agent-home PATH]".
func (c *cli) runInit(args []string) int {
	fs := flag.NewFlagSet("agent-dash init", flag.ContinueOnError)
	fs.SetOutput(c.stderr)
	agentHome := fs.String("agent-home", "", "coding agent data directory (default: auto-detect)")
	if code, done := c.parse(fs, args); done {
		return code
	}

	if _, err := c.setupAgentHome(*agentHome); err != nil {
		return c.fail(err)
	}
	return exitOK
}

// setupAgentHome is the init flow: it picks the agent home (from the flag,
// or by detection plus confirmation), validates it and saves it to the
// config file. It is the only code that writes the config file.
func (c *cli) setupAgentHome(flagValue string) (config.File, error) {
	var dir string
	if flagValue != "" {
		p, err := config.ExpandPath(flagValue)
		if err != nil {
			return config.File{}, err
		}
		dir = p
	} else {
		p, err := c.detectAndConfirm()
		if err != nil {
			return config.File{}, err
		}
		dir = p
	}

	if err := config.ValidateAgentHome(dir); err != nil {
		return config.File{}, err
	}

	path, err := config.FilePath()
	if err != nil {
		return config.File{}, err
	}
	// Load keeps any other settings already in the file; init only
	// replaces the agent home.
	f, err := config.Load(path)
	if err != nil && !errors.Is(err, config.ErrNoConfig) {
		return config.File{}, err
	}
	f.LocalCodingAgentDir = dir
	if err := config.Save(path, f); err != nil {
		return config.File{}, err
	}
	fmt.Fprintf(c.stdout, "Saved agent home %s to %s\n", dir, path)
	return f, nil
}

// detectAndConfirm finds a known agent home and asks the user to confirm
// it. An empty answer accepts the default.
func (c *cli) detectAndConfirm() (string, error) {
	dir, ok := config.DetectAgentHome()
	if !ok {
		return "", errors.New(`no coding agent data directory found; run "agent-dash init --agent-home PATH"`)
	}

	fmt.Fprintf(c.stdout, "Use %s as the agent home? [Y/n] ", dir)
	answer, err := readLine(c.stdin)
	if err != nil {
		// No answer at all (e.g. stdin closed): don't guess.
		fmt.Fprintln(c.stdout)
		return "", errors.New(`no answer to the confirmation prompt; run "agent-dash init --agent-home PATH"`)
	}
	switch strings.ToLower(strings.TrimSpace(answer)) {
	case "", "y", "yes":
		return dir, nil
	default:
		return "", errors.New(`setup cancelled; run "agent-dash init --agent-home PATH" to choose a different directory`)
	}
}

// readLine reads one line from r, one byte at a time. It deliberately
// avoids bufio: a buffered reader could swallow input typed after the
// newline, which belongs to the TUI that reads the same stdin next. It
// returns io.EOF only if r ends before any byte is read.
func readLine(r io.Reader) (string, error) {
	var sb strings.Builder
	buf := make([]byte, 1)
	for {
		n, err := r.Read(buf)
		if n == 1 {
			if buf[0] == '\n' {
				return sb.String(), nil
			}
			sb.WriteByte(buf[0])
		}
		if errors.Is(err, io.EOF) && sb.Len() > 0 {
			return sb.String(), nil
		}
		if err != nil {
			return sb.String(), err
		}
	}
}

// dashFlags holds the run flags' parsed values.
type dashFlags struct {
	projectDir  string
	dbPath      string
	idleAfter   time.Duration
	debugEvents bool
	version     bool
}

// runDash implements "agent-dash [flags]": it resolves the final Config and
// starts the dashboard or the debug event stream.
func (c *cli) runDash(ctx context.Context, args []string) int {
	var fl dashFlags
	fs := flag.NewFlagSet("agent-dash", flag.ContinueOnError)
	fs.SetOutput(c.stderr)
	fs.StringVar(&fl.projectDir, "project-dir", "", "project to monitor (default: current directory)")
	fs.StringVar(&fl.dbPath, "db", "", "SQLite history location (default: ~/.local/share/agent-dash/agent-dash.db)")
	fs.DurationVar(&fl.idleAfter, "idle-after", config.DefaultIdleAfter, "inactivity before an agent shows as idle")
	fs.BoolVar(&fl.debugEvents, "debug-events", false, "print normalized events to stderr instead of the TUI")
	fs.BoolVar(&fl.version, "version", false, "print version and exit")
	if code, done := c.parse(fs, args); done {
		return code
	}
	if fs.NArg() > 0 {
		fmt.Fprintf(c.stderr, "agent-dash: unexpected argument %q\n", fs.Arg(0))
		fs.Usage()
		return exitUsage
	}
	// --version must work before setup, so check it first.
	if fl.version {
		fmt.Fprintln(c.stdout, "agent-dash", Version)
		return exitOK
	}

	cfg, err := c.resolveConfig(fs, fl)
	if err != nil {
		return c.fail(err)
	}

	logger, closeLog, err := setupLogging(cfg.LogPath)
	if err != nil {
		return c.fail(err)
	}
	defer closeLog()
	logger.Info("starting",
		"version", Version,
		"project_dir", cfg.ProjectDir,
		"agent_home", cfg.LocalCodingAgentDir,
		"debug_events", cfg.DebugEvents)

	if cfg.DebugEvents {
		err = runDebugEvents(ctx, cfg, logger, c.stderr)
	} else {
		err = runTUI(ctx, cfg, logger, c.stdin, c.stdout)
	}
	if err != nil {
		logger.Error("exited with error", "err", err)
		return c.fail(err)
	}
	return exitOK
}

// resolveConfig builds the final Config in layers, lowest priority first:
// built-in defaults, the config file, then flags the user typed. With no
// config file it runs the init flow first (PRD §7.3).
func (c *cli) resolveConfig(fs *flag.FlagSet, fl dashFlags) (config.Config, error) {
	cfg, err := config.Defaults()
	if err != nil {
		return config.Config{}, err
	}

	path, err := config.FilePath()
	if err != nil {
		return config.Config{}, err
	}
	file, err := config.Load(path)
	if errors.Is(err, config.ErrNoConfig) {
		fmt.Fprintln(c.stdout, "agent-dash is not set up yet; running first-time setup.")
		file, err = c.setupAgentHome("")
	}
	if err != nil {
		return config.Config{}, err
	}
	file.Apply(&cfg)

	applyFlags(&cfg, fs, fl)

	if cfg.IdleAfter <= 0 {
		return config.Config{}, fmt.Errorf("--idle-after must be positive, got %v", cfg.IdleAfter)
	}
	if err := cfg.Normalize(); err != nil {
		return config.Config{}, err
	}
	if err := config.ValidateProjectDir(cfg.ProjectDir); err != nil {
		return config.Config{}, err
	}
	// The saved agent home may have moved or been deleted since init.
	if err := config.ValidateAgentHome(cfg.LocalCodingAgentDir); err != nil {
		return config.Config{}, err
	}
	return cfg, nil
}

// applyFlags copies onto cfg only the flags the user actually typed.
// fs.Visit walks just those, so a flag's default can never overwrite a
// value that came from the config file.
func applyFlags(cfg *config.Config, fs *flag.FlagSet, fl dashFlags) {
	fs.Visit(func(f *flag.Flag) {
		switch f.Name {
		case "project-dir":
			cfg.ProjectDir = fl.projectDir
		case "db":
			cfg.DBPath = fl.dbPath
		case "idle-after":
			cfg.IdleAfter = fl.idleAfter
		case "debug-events":
			cfg.DebugEvents = fl.debugEvents
		}
	})
}

// setupLogging opens (or creates) the diagnostic log at path and returns a
// logger writing to it, plus a function that closes the file. The TUI owns
// the terminal, so diagnostics can't go to stderr.
func setupLogging(path string) (*slog.Logger, func(), error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return nil, nil, fmt.Errorf("creating log directory: %w", err)
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		return nil, nil, fmt.Errorf("opening log file: %w", err)
	}
	logger := slog.New(slog.NewTextHandler(f, nil))
	return logger, func() { f.Close() }, nil
}

// newCollector returns a collector for the project's transcripts.
func newCollector(cfg config.Config, log *slog.Logger) (*collector.Collector, error) {
	projects := cfg.ProjectsDir()
	resolve := func(ctx context.Context) ([]resolver.TranscriptDir, error) {
		return resolver.FindTranscriptDirs(ctx, projects, cfg.ProjectDir)
	}
	c, err := collector.New(projects, resolve, log)
	if err != nil {
		return nil, fmt.Errorf("starting collector: %w", err)
	}
	return c, nil
}

// pipelineOptions turns on attribution: a git poller per worktree.
func pipelineOptions(cfg config.Config, log *slog.Logger) pipeline.Options {
	return pipeline.Options{
		NewScanner: func(worktree string) pipeline.Scanner {
			return gitscan.New(worktree, cfg.IdleAfter, log)
		},
	}
}

// runTUI runs the dashboard until the user quits or ctx is cancelled. The
// pipeline runs in the background: the collector tails transcripts, the
// reducer folds its updates into snapshots, and the UI shows each one.
func runTUI(ctx context.Context, cfg config.Config, log *slog.Logger, stdin io.Reader, stdout io.Writer) error {
	c, err := newCollector(cfg, log)
	if err != nil {
		return err
	}
	pub := store.NewPublisher()
	pipeCtx, stop := context.WithCancel(ctx)
	reduced := make(chan struct{})
	go func() {
		defer close(reduced)
		pipeline.Reduce(pipeCtx, c.Run(pipeCtx), pub, pipelineOptions(cfg, log))
	}()
	// On the way out, stop the collector (which closes its channel and so
	// ends Reduce) and wait, so nothing outlives the dashboard.
	defer func() {
		stop()
		<-reduced
	}()

	model := ui.New(pub, ui.Options{
		ProjectDir: cfg.ProjectDir,
		IdleAfter:  cfg.IdleAfter,
	})
	p := tea.NewProgram(model,
		tea.WithContext(ctx),
		tea.WithInput(stdin),
		tea.WithOutput(stdout))
	_, err = p.Run()
	if ctx.Err() != nil && errors.Is(err, tea.ErrProgramKilled) {
		return nil // cancelled from outside (e.g. Ctrl-C signal): a clean exit
	}
	return err
}

// parse parses args into fs. It reports done=true when the caller should
// return the given exit code right away: on -h/--help (success) or on a
// flag error (usage error; the flag package already printed the message).
func (c *cli) parse(fs *flag.FlagSet, args []string) (code int, done bool) {
	err := fs.Parse(args)
	switch {
	case err == nil:
		return 0, false
	case errors.Is(err, flag.ErrHelp):
		return exitOK, true
	default:
		return exitUsage, true
	}
}

// fail prints err to stderr and returns the runtime-error exit code.
func (c *cli) fail(err error) int {
	fmt.Fprintln(c.stderr, "agent-dash:", err)
	return exitError
}
