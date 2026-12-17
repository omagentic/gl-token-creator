package cli

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"
	"text/tabwriter"

	"github.com/spf13/cobra"

	"github.com/omagentic/gl-token-creator/internal/config"
	"github.com/omagentic/gl-token-creator/internal/gitlab"
	"github.com/omagentic/gl-token-creator/internal/plan"
)

func (a *App) permissionsCmd() *cobra.Command {
	var host, cfgPath, search, category, boundary string
	var asJSON bool
	cmd := &cobra.Command{
		Use:   "permissions",
		Short: "List the fine-grained permissions GitLab offers",
		Long: `Lists GitLab's catalog of fine-grained token permissions with where each
applies (project, group, user, instance). Use the names in the config's
permissions and user_permissions lists.`,
		Example: `  gl-token-creator permissions --search merge_request
  gl-token-creator permissions --category repository --boundary project`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			if host == "" && cfgPath != "" {
				c, err := config.Load(cfgPath)
				if err != nil {
					return err
				}
				host = c.Host
			}
			if host == "" {
				host = "gitlab.com"
			}
			client, err := a.client(host)
			if err != nil {
				return err
			}
			perms, err := client.Permissions(cmd.Context())
			if err != nil {
				return err
			}
			var out []gitlab.Permission
			for _, p := range perms {
				if search != "" && !strings.Contains(strings.ToLower(p.Name+" "+p.Description+" "+p.ResourceName), strings.ToLower(search)) {
					continue
				}
				if category != "" && !strings.EqualFold(p.Category, category) {
					continue
				}
				if boundary != "" && !p.Allows(gitlab.Boundary(strings.ToUpper(boundary))) {
					continue
				}
				out = append(out, p)
			}
			if asJSON {
				enc := json.NewEncoder(a.Stdout)
				enc.SetIndent("", "  ")
				return enc.Encode(out)
			}
			tw := tabwriter.NewWriter(a.Stdout, 0, 0, 2, ' ', 0)
			fmt.Fprintln(tw, "NAME\tCATEGORY\tAPPLIES TO\tDESCRIPTION")
			for _, p := range out {
				b := make([]string, len(p.Boundaries))
				for i, x := range p.Boundaries {
					b[i] = strings.ToLower(string(x))
				}
				fmt.Fprintf(tw, "%s\t%s\t%s\t%s\n", p.Name, p.Category, strings.Join(b, ","), firstSentence(p.Description))
			}
			if err := tw.Flush(); err != nil {
				return err
			}
			a.info("%d of %d permissions on %s", len(out), len(perms), host)
			return nil
		},
	}
	f := cmd.Flags()
	f.StringVar(&host, "host", "", "GitLab host (default: the config's host, else gitlab.com)")
	f.StringVarP(&cfgPath, "config", "c", "", "take the host from this config")
	f.StringVar(&search, "search", "", "only permissions whose name or description contains this")
	f.StringVar(&category, "category", "", "only this category (e.g. repository, ci_cd)")
	f.StringVar(&boundary, "boundary", "", "only permissions that apply to: project, group, user or instance")
	f.BoolVar(&asJSON, "json", false, "print JSON")
	return cmd
}

func firstSentence(s string) string {
	s = strings.TrimSpace(strings.ReplaceAll(s, "\n", " "))
	if i := strings.Index(s, ". "); i >= 0 {
		s = s[:i+1]
	}
	return s
}

// prepared is a checked plan plus what create needs to carry it out.
type prepared struct {
	cfg    *config.Config
	plan   *plan.Plan
	client *gitlab.Client
	user   string
}

func (a *App) prepare(ctx context.Context, cfgPath string) (*prepared, error) {
	cfg, err := config.Load(cfgPath)
	if err != nil {
		return nil, err
	}
	expiresAt, err := cfg.ExpiresAt(a.Now())
	if err != nil {
		return nil, err
	}
	targets, err := cfg.Targets(func(w string) { a.info("note: %s", w) })
	if err != nil {
		return nil, err
	}
	client, err := a.client(cfg.Host)
	if err != nil {
		return nil, err
	}
	user, err := client.CurrentUser(ctx)
	if err != nil {
		return nil, err
	}
	catalog, err := client.Permissions(ctx)
	if err != nil {
		return nil, err
	}
	var projects, groups []string
	for _, t := range targets {
		if t.Kind == config.KindProject {
			projects = append(projects, t.Path)
		} else {
			groups = append(groups, t.Path)
		}
	}
	pids, gids, err := client.Resolve(ctx, projects, groups)
	if err != nil {
		return nil, err
	}
	p, err := plan.Build(cfg, expiresAt, targets, pids, gids, catalog)
	if err != nil {
		return nil, err
	}
	return &prepared{cfg, p, client, user}, nil
}

func (a *App) printPlan(p *prepared) {
	w := a.Stderr
	fmt.Fprintf(w, "Token %q for @%s on %s, expires %s\n", p.plan.Name, p.user, p.cfg.Host, p.plan.ExpiresAt)
	if p.plan.Description != "" {
		fmt.Fprintf(w, "Description: %s\n", p.plan.Description)
	}
	fmt.Fprintln(w, "\nReaches:")
	tw := tabwriter.NewWriter(w, 0, 0, 2, ' ', 0)
	for _, t := range p.plan.Targets {
		fmt.Fprintf(tw, "  %s\t%s\t(from %s)\n", t.Kind, t.Path, t.Source)
	}
	_ = tw.Flush()
	ids := map[string]string{}
	for _, t := range p.plan.Targets {
		ids[t.ID] = t.Path
	}
	fmt.Fprintln(w, "\nPermissions:")
	for _, s := range p.plan.Scopes {
		if s.Access == gitlab.AccessUser {
			fmt.Fprintln(w, "  on your account:")
		} else {
			paths := make([]string, len(s.ResourceIDs))
			for i, id := range s.ResourceIDs {
				paths[i] = ids[id]
			}
			fmt.Fprintf(w, "  on %s:\n", strings.Join(paths, ", "))
		}
		for _, perm := range s.Permissions {
			fmt.Fprintf(w, "    %s\n", perm)
		}
	}
}

func (a *App) planCmd() *cobra.Command {
	cfgPath := config.DefaultFile
	cmd := &cobra.Command{
		Use:   "plan",
		Short: "Check a config and show the token it would create",
		Long: `Checks the config against GitLab without changing anything: every project
and group must exist and be visible to you, every permission must exist and
apply where it is used. Then shows what create would do.`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			p, err := a.prepare(cmd.Context(), cfgPath)
			if err != nil {
				return err
			}
			a.printPlan(p)
			others, err := p.client.ActiveTokens(cmd.Context(), p.plan.Name)
			if err != nil {
				return err
			}
			if len(others) > 0 {
				a.info("\nYou already have %d active token(s) named %q; create --replace revokes them after creating the new one.", len(others), p.plan.Name)
			}
			a.info("\nThe config is fine. Create the token with\n  gl-token-creator create -c %s", cfgPath)
			return nil
		},
	}
	cmd.Flags().StringVarP(&cfgPath, "config", "c", cfgPath, "config file")
	return cmd
}

func (a *App) createCmd() *cobra.Command {
	cfgPath := config.DefaultFile
	var replace, force bool
	var outFile string
	cmd := &cobra.Command{
		Use:   "create",
		Short: "Create the token and print it",
		Long: `Creates the fine-grained personal access token the config describes, as the
account you are logged in with. The token goes to stdout (or --output-file)
and nowhere else; everything else goes to stderr, so it can be piped:

  gl-token-creator create -c team.yaml | some-command-reading-stdin

GitLab cannot change a token's permissions. After editing the config, create
a new token with --replace: it revokes your other active tokens with the same
name once the new one exists.`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			ctx := cmd.Context()
			if outFile != "" && !force {
				if _, err := os.Stat(outFile); err == nil {
					return fmt.Errorf("%s exists; use --force to overwrite it", outFile)
				}
			}
			p, err := a.prepare(ctx, cfgPath)
			if err != nil {
				return err
			}
			a.printPlan(p)
			old, err := p.client.ActiveTokens(ctx, p.plan.Name)
			if err != nil {
				return err
			}
			token, err := p.client.Create(ctx, gitlab.NewToken{
				Name:        p.plan.Name,
				Description: p.plan.Description,
				ExpiresAt:   p.plan.ExpiresAt,
				Scopes:      p.plan.Scopes,
			})
			if err != nil {
				return err
			}
			if err := a.writeToken(token, outFile, force); err != nil {
				return fmt.Errorf("the token was created but could not be written: %w; revoke it in GitLab (it is named %q)", err, p.plan.Name)
			}
			a.info("\nCreated token %q (expires %s).", p.plan.Name, p.plan.ExpiresAt)
			if outFile != "" {
				a.info("Wrote it to %s.", outFile)
			}
			switch {
			case len(old) > 0 && replace:
				var errs []error
				for _, t := range old {
					if err := p.client.Revoke(ctx, t.ID); err != nil {
						errs = append(errs, err)
						continue
					}
					a.info("Revoked the previous token %s (created %s).", t.ID, t.CreatedAt)
				}
				if err := errors.Join(errs...); err != nil {
					return fmt.Errorf("the new token was created, but revoking an old one failed: %w", err)
				}
			case len(old) > 0:
				a.info("Note: %d older active token(s) named %q still exist; use --replace next time to revoke them.", len(old), p.plan.Name)
			}
			return nil
		},
	}
	f := cmd.Flags()
	f.StringVarP(&cfgPath, "config", "c", cfgPath, "config file")
	f.BoolVar(&replace, "replace", false, "revoke your other active tokens with the same name after creating the new one")
	f.StringVar(&outFile, "output-file", "", "write the token to this file (mode 0600) instead of stdout")
	f.BoolVar(&force, "force", false, "overwrite --output-file if it exists")
	return cmd
}

func (a *App) writeToken(token, outFile string, force bool) error {
	if outFile == "" {
		_, err := fmt.Fprintln(a.Stdout, token)
		return err
	}
	flags := os.O_WRONLY | os.O_CREATE | os.O_EXCL
	if force {
		flags = os.O_WRONLY | os.O_CREATE | os.O_TRUNC
	}
	f, err := os.OpenFile(outFile, flags, 0o600)
	if err != nil {
		return err
	}
	if _, err := fmt.Fprintln(f, token); err != nil {
		_ = f.Close()
		return err
	}
	return f.Close()
}
