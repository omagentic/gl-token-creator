// Package plan turns a config into the granular scopes of a token: it checks
// every permission against GitLab's catalog and groups the resources that
// share a permission list into one scope.
package plan

import (
	"errors"
	"fmt"
	"sort"
	"strings"

	"github.com/omagentic/gl-token-creator/internal/config"
	"github.com/omagentic/gl-token-creator/internal/gitlab"
)

// Resolved is a target with its GitLab global ID.
type Resolved struct {
	config.Target
	ID string
}

// Plan is everything needed to create the token.
type Plan struct {
	Name            string
	Description     string
	ExpiresAt       string
	Targets         []Resolved
	UserPermissions []string
	Scopes          []gitlab.GranularScope
}

// Build checks targets and user permissions against catalog and builds the
// scopes. projectIDs and groupIDs map paths to global IDs; a path without an
// ID is reported as not found.
func Build(cfg *config.Config, expiresAt string, targets []config.Target,
	projectIDs, groupIDs map[string]string, catalog []gitlab.Permission,
) (*Plan, error) {
	byName := make(map[string]gitlab.Permission, len(catalog))
	for _, p := range catalog {
		byName[p.Name] = p
	}
	var errs []error
	checkPerm := func(where, name string, ok func(gitlab.Permission) bool, want string) {
		p, found := byName[name]
		switch {
		case !found:
			msg := fmt.Sprintf("%s: unknown permission %q", where, name)
			if s := Suggest(name, catalog, 3); len(s) > 0 {
				msg += " (did you mean " + strings.Join(s, ", ") + "?)"
			}
			errs = append(errs, errors.New(msg))
		case !ok(p):
			errs = append(errs, fmt.Errorf("%s: %s does not apply to %s (it applies to: %s)",
				where, name, want, boundaries(p)))
		}
	}

	pl := &Plan{
		Name:            cfg.Token.Name,
		Description:     cfg.Token.Description,
		ExpiresAt:       expiresAt,
		UserPermissions: cfg.UserPermissions,
	}
	// Resources with the same permission set share one scope, in first-seen
	// order so the output is stable.
	type group struct {
		perms []string
		ids   []string
	}
	var order []string
	groups := map[string]*group{}
	for _, t := range targets {
		var id string
		if t.Kind == config.KindProject {
			id = projectIDs[t.Path]
		} else {
			id = groupIDs[t.Path]
		}
		if id == "" {
			errs = append(errs, fmt.Errorf("%s %s: not found, or you cannot see it on %s", t.Kind, t.Path, cfg.Host))
		}
		where := fmt.Sprintf("%s %s", t.Kind, t.Path)
		for _, name := range t.Permissions {
			checkPerm(where, name, func(p gitlab.Permission) bool {
				return p.Allows(gitlab.BoundaryProject) || p.Allows(gitlab.BoundaryGroup)
			}, "projects or groups")
		}
		pl.Targets = append(pl.Targets, Resolved{t, id})
		if len(t.Permissions) == 0 {
			errs = append(errs, fmt.Errorf("%s: no permissions", where))
			continue
		}
		perms := append([]string{}, t.Permissions...)
		sort.Strings(perms)
		key := strings.Join(perms, ",")
		g, ok := groups[key]
		if !ok {
			g = &group{perms: perms}
			groups[key] = g
			order = append(order, key)
		}
		g.ids = append(g.ids, id)
	}
	for _, name := range cfg.UserPermissions {
		checkPerm("user_permissions", name, func(p gitlab.Permission) bool {
			return p.Allows(gitlab.BoundaryUser)
		}, "the user")
	}
	if len(targets) == 0 {
		errs = append(errs, errors.New("the token would reach no project or group"))
	}
	if err := errors.Join(errs...); err != nil {
		return nil, err
	}
	for _, key := range order {
		g := groups[key]
		pl.Scopes = append(pl.Scopes, gitlab.GranularScope{
			Access: gitlab.AccessSelected, Permissions: g.perms, ResourceIDs: g.ids,
		})
	}
	if len(cfg.UserPermissions) > 0 {
		perms := append([]string{}, cfg.UserPermissions...)
		sort.Strings(perms)
		pl.Scopes = append(pl.Scopes, gitlab.GranularScope{Access: gitlab.AccessUser, Permissions: perms})
	}
	return pl, nil
}

func boundaries(p gitlab.Permission) string {
	s := make([]string, len(p.Boundaries))
	for i, b := range p.Boundaries {
		s[i] = strings.ToLower(string(b))
	}
	return strings.Join(s, ", ")
}

// Suggest returns up to n catalog names close to name.
func Suggest(name string, catalog []gitlab.Permission, n int) []string {
	type cand struct {
		name string
		d    int
	}
	var cs []cand
	for _, p := range catalog {
		d := distance(name, p.Name)
		if d <= max(2, len(name)/3) {
			cs = append(cs, cand{p.Name, d})
		}
	}
	sort.SliceStable(cs, func(i, j int) bool {
		if cs[i].d != cs[j].d {
			return cs[i].d < cs[j].d
		}
		return cs[i].name < cs[j].name
	})
	var out []string
	for i := 0; i < len(cs) && i < n; i++ {
		out = append(out, cs[i].name)
	}
	return out
}

// distance is the Levenshtein distance of a and b.
func distance(a, b string) int {
	prev := make([]int, len(b)+1)
	cur := make([]int, len(b)+1)
	for j := range prev {
		prev[j] = j
	}
	for i := 1; i <= len(a); i++ {
		cur[0] = i
		for j := 1; j <= len(b); j++ {
			cost := 1
			if a[i-1] == b[j-1] {
				cost = 0
			}
			cur[j] = min(prev[j]+1, cur[j-1]+1, prev[j-1]+cost)
		}
		prev, cur = cur, prev
	}
	return prev[len(b)]
}
