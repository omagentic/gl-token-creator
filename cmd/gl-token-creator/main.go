// Command gl-token-creator creates GitLab fine-grained personal access tokens
// from a YAML file.
package main

import (
	"context"
	"os"
	"os/signal"
	"runtime/debug"

	"github.com/omagentic/gl-token-creator/internal/cli"
)

// version is set by the release build (-ldflags "-X main.version=...").
var version = ""

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	code := cli.New(resolveVersion()).Run(ctx, os.Args[1:])
	stop()
	os.Exit(code)
}

func resolveVersion() string {
	if version != "" {
		return version
	}
	if info, ok := debug.ReadBuildInfo(); ok && info.Main.Version != "" {
		return info.Main.Version
	}
	return "dev"
}
