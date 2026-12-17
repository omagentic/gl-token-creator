// Package cli wires gl-token-creator's commands.
package cli

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"time"

	"github.com/spf13/cobra"

	"github.com/omagentic/gl-token-creator/internal/gitlab"
)

// App holds everything the commands touch outside the process, so tests can
// replace it.
type App struct {
	Stdin          io.Reader
	Stdout, Stderr io.Writer
	Now            func() time.Time
	// StdinIsTerminal reports whether the user can be asked questions.
	StdinIsTerminal func() bool
	Getenv          func(string) string
	// NewTransport returns the transport for host. kind is auto, glab or
	// http.
	NewTransport func(host, kind string) (gitlab.Transport, error)
	Version      string

	transport string
}

// New returns an App wired to the real world.
func New(version string) *App {
	a := &App{
		Stdin:   os.Stdin,
		Stdout:  os.Stdout,
		Stderr:  os.Stderr,
		Now:     time.Now,
		Getenv:  os.Getenv,
		Version: version,
		StdinIsTerminal: func() bool {
			fi, err := os.Stdin.Stat()
			return err == nil && fi.Mode()&os.ModeCharDevice != 0
		},
	}
	a.NewTransport = a.defaultTransport
	return a
}

func (a *App) defaultTransport(host, kind string) (gitlab.Transport, error) {
	token := a.Getenv("GITLAB_TOKEN")
	switch kind {
	case "auto":
		if token != "" {
			return &gitlab.HTTPTransport{BaseURL: "https://" + host, Token: token}, nil
		}
		return &gitlab.GlabTransport{Host: host}, nil
	case "glab":
		return &gitlab.GlabTransport{Host: host}, nil
	case "http":
		if token == "" {
			return nil, errors.New("--transport http needs the token in GITLAB_TOKEN")
		}
		return &gitlab.HTTPTransport{BaseURL: "https://" + host, Token: token}, nil
	}
	return nil, fmt.Errorf("--transport: %q is not auto, glab or http", kind)
}

func (a *App) client(host string) (*gitlab.Client, error) {
	t, err := a.NewTransport(host, a.transport)
	if err != nil {
		return nil, err
	}
	return &gitlab.Client{T: t}, nil
}

func (a *App) info(format string, args ...any) {
	fmt.Fprintf(a.Stderr, format+"\n", args...)
}

// Command returns the root command.
func (a *App) Command() *cobra.Command {
	root := &cobra.Command{
		Use:   "gl-token-creator",
		Short: "Create GitLab fine-grained access tokens from a YAML file",
		Long: `gl-token-creator creates GitLab fine-grained personal access tokens from a
YAML file that lists the projects and groups a token may reach and what it may
do there. It acts as the account you are logged in with in glab (or the token
in GITLAB_TOKEN), so you never pick permissions by hand in the web UI again.

  gl-token-creator init                  write a config template
  gl-token-creator plan                  show what the token would get
  gl-token-creator create                create the token, print it to stdout

It can also read the repos from an omarig team's rigs.yaml (init --omarig).`,
		SilenceUsage:  true,
		SilenceErrors: true,
		Version:       a.Version,
	}
	root.SetIn(a.Stdin)
	root.SetOut(a.Stdout)
	root.SetErr(a.Stderr)
	root.PersistentFlags().StringVar(&a.transport, "transport", "auto",
		"how to reach GitLab: glab (its stored login), http (GITLAB_TOKEN), auto (http if GITLAB_TOKEN is set)")
	root.AddCommand(a.initCmd(), a.permissionsCmd(), a.planCmd(), a.createCmd(), a.versionCmd())
	return root
}

// Run executes the CLI with args and returns the exit code.
func (a *App) Run(ctx context.Context, args []string) int {
	cmd := a.Command()
	cmd.SetArgs(args)
	if err := cmd.ExecuteContext(ctx); err != nil {
		fmt.Fprintln(a.Stderr, "error:", err)
		return 1
	}
	return 0
}

func (a *App) versionCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "version",
		Short: "Print the version",
		Args:  cobra.NoArgs,
		Run: func(*cobra.Command, []string) {
			fmt.Fprintln(a.Stdout, "gl-token-creator", a.Version)
		},
	}
}
