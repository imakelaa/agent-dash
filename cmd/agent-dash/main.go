// Command agent-dash is a terminal dashboard for monitoring coding agents
// (such as Claude Code) while they work on a project.
package main

import (
	"context"
	"os"
	"os/signal"

	"github.com/imakelaa/agent-dash/internal/app"
)

// version is set at build time via -ldflags "-X main.version=...".
var version = "dev"

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	app.Version = app.ResolveVersion(version)
	code := app.Run(ctx, os.Args[1:], os.Stdin, os.Stdout, os.Stderr)
	stop()
	os.Exit(code)
}
