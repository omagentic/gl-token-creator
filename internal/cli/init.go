package cli

import (
	"bufio"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/spf13/cobra"

	"github.com/omagentic/gl-token-creator/internal/config"
	"github.com/omagentic/gl-token-creator/internal/omarig"
)

type initOpts struct {
	omarig      bool
	omarigRigs  string
	host        string
	name        string
	description string
	expiresIn   string
	output      string
	force       bool
}

func (a *App) initCmd() *cobra.Command {
	var o initOpts
	cmd := &cobra.Command{
		Use:   "init",
		Short: "Write a config template to fill in",
		Long: `Writes a commented config file with a placeholder project and a default
permission set for day-to-day development work. Fill in your projects and
groups, adjust the permissions, then run plan and create.

omarig support: with --omarig the config references an omarig team's
rigs.yaml (omarig_rigs) instead of listing projects; every repo in it on the
GitLab host becomes a project of the token. Give the file with
--omarig-rigs PATH, or you are asked for it.`,
		Example: `  gl-token-creator init
  gl-token-creator init --host gitlab.example.com -o team.yaml
  gl-token-creator init --omarig-rigs ~/teams/alpha/rigs.yaml`,
		Args: cobra.NoArgs,
		RunE: func(*cobra.Command, []string) error { return a.runInit(o) },
	}
	f := cmd.Flags()
	f.BoolVar(&o.omarig, "omarig", false, "reference an omarig team's rigs.yaml instead of listing projects")
	f.StringVar(&o.omarigRigs, "omarig-rigs", "", "path of the omarig team's rigs.yaml (implies --omarig)")
	f.StringVar(&o.host, "host", "", "GitLab host (default: the host of the rigs.yaml repos, else gitlab.com)")
	f.StringVar(&o.name, "name", "", "token name (default: my-token, with omarig: omarig-<team directory>)")
	f.StringVar(&o.description, "description", "", "token description")
	f.StringVar(&o.expiresIn, "expires-in", config.DefaultExpiresIn, "token lifetime: 30d, 4w, 720h (at most 365d)")
	f.StringVarP(&o.output, "output", "o", config.DefaultFile, "file to write, - for stdout")
	f.BoolVar(&o.force, "force", false, "overwrite an existing file")
	return cmd
}

var nameRe = regexp.MustCompile(`[^A-Za-z0-9._-]+`)

func (a *App) runInit(o initOpts) error {
	if _, err := config.ParseDays(o.expiresIn); err != nil {
		return fmt.Errorf("--expires-in: %w", err)
	}
	if o.omarigRigs != "" {
		o.omarig = true
	}
	if o.omarig && o.omarigRigs == "" {
		if !a.StdinIsTerminal() {
			return errors.New("--omarig needs --omarig-rigs PATH (there is no terminal to ask for it)")
		}
		fmt.Fprint(a.Stderr, "Path of the omarig team's rigs.yaml: ")
		line, err := bufio.NewReader(a.Stdin).ReadString('\n')
		if err != nil && line == "" {
			return errors.New("no path entered")
		}
		o.omarigRigs = strings.TrimSpace(line)
		if o.omarigRigs == "" {
			return errors.New("no path entered")
		}
	}

	opts := config.TemplateOptions{
		Host:        o.host,
		Name:        o.name,
		Description: o.description,
		ExpiresIn:   o.expiresIn,
	}
	if o.output != "-" {
		opts.File = filepath.Base(o.output)
	}
	if o.omarig {
		rigsPath := expandHome(o.omarigRigs)
		rigs, err := omarig.Load(rigsPath)
		if err != nil {
			return err
		}
		if opts.Host == "" {
			opts.Host = rigs.FirstHost()
		}
		if opts.Host == "" {
			opts.Host = "gitlab.com"
		}
		paths, warnings := rigs.Projects(opts.Host)
		for _, w := range warnings {
			a.info("note: %s", w)
		}
		if len(paths) == 0 {
			a.info("warning: %s has no repo on %s yet; the token would reach no project", rigsPath, opts.Host)
		}
		absRigs, err := filepath.Abs(rigsPath)
		if err != nil {
			return err
		}
		team := filepath.Base(filepath.Dir(absRigs))
		team = strings.Trim(nameRe.ReplaceAllString(team, "-"), "-")
		if team == "" {
			team = "team"
		}
		if opts.Name == "" {
			opts.Name = "omarig-" + team
		}
		if opts.Description == "" {
			opts.Description = "omarig team " + team + ": the agents' token"
		}
		opts.OmarigRigs = relativeTo(o.output, absRigs)
	}
	if opts.Host == "" {
		opts.Host = "gitlab.com"
	}
	if opts.Name == "" {
		opts.Name = "my-token"
	}

	out, err := config.Render(opts)
	if err != nil {
		return err
	}
	if _, err := config.Parse(out); err != nil {
		return fmt.Errorf("the options give an invalid config: %w", err)
	}
	if o.output == "-" {
		_, err := a.Stdout.Write(out)
		return err
	}
	flags := os.O_WRONLY | os.O_CREATE | os.O_EXCL
	if o.force {
		flags = os.O_WRONLY | os.O_CREATE | os.O_TRUNC
	}
	f, err := os.OpenFile(o.output, flags, 0o644) //nolint:gosec // a config holds no secret
	if errors.Is(err, os.ErrExist) {
		return fmt.Errorf("%s exists; use --force to overwrite it or -o to pick another file", o.output)
	}
	if err != nil {
		return err
	}
	if _, err := f.Write(out); err != nil {
		_ = f.Close()
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	a.info("Wrote %s.", o.output)
	if o.omarig {
		a.info("Next: check the permissions in it, then run\n  gl-token-creator plan -c %s", o.output)
	} else {
		a.info("Next: fill in your projects and groups, then run\n  gl-token-creator plan -c %s", o.output)
	}
	return nil
}

// relativeTo returns target relative to the directory of the config file
// configPath, with forward slashes, or target itself if there is no relative
// path (another drive on Windows).
func relativeTo(configPath, target string) string {
	dir := "."
	if configPath != "-" {
		dir = filepath.Dir(configPath)
	}
	absDir, err := filepath.Abs(dir)
	if err != nil {
		return filepath.ToSlash(target)
	}
	rel, err := filepath.Rel(absDir, target)
	if err != nil {
		return filepath.ToSlash(target)
	}
	return filepath.ToSlash(rel)
}

func expandHome(p string) string {
	if p == "~" || strings.HasPrefix(p, "~/") || strings.HasPrefix(p, `~\`) {
		if home, err := os.UserHomeDir(); err == nil {
			return filepath.Join(home, p[1:])
		}
	}
	return p
}
