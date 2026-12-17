// Package config loads and checks gl-token-creator's YAML configuration.
package config

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"go.yaml.in/yaml/v3"

	"github.com/omagentic/gl-token-creator/internal/omarig"
)

// DefaultFile is the config file name used when none is given.
const DefaultFile = "gl-token-creator.yaml"

// DefaultExpiresIn is the token lifetime used when the config sets none.
const DefaultExpiresIn = "90d"

// MaxLifetimeDays is the longest lifetime GitLab allows for a token.
const MaxLifetimeDays = 365

// Config is the content of a config file.
type Config struct {
	Version         int        `yaml:"version"`
	Host            string     `yaml:"host"`
	Token           Token      `yaml:"token"`
	OmarigRigs      string     `yaml:"omarig_rigs,omitempty"`
	Projects        []Resource `yaml:"projects,omitempty"`
	Groups          []Resource `yaml:"groups,omitempty"`
	Permissions     []string   `yaml:"permissions,omitempty"`
	UserPermissions []string   `yaml:"user_permissions,omitempty"`

	// dir is the directory of the config file; relative paths in the
	// config are resolved against it.
	dir string
}

// Token describes the token to create.
type Token struct {
	Name        string `yaml:"name"`
	Description string `yaml:"description,omitempty"`
	ExpiresIn   string `yaml:"expires_in,omitempty"`
	ExpiresAt   string `yaml:"expires_at,omitempty"`
}

// Resource is a project or group the token gets access to. Permissions, if
// set, replaces the config's default permission list for this resource.
type Resource struct {
	Path        string   `yaml:"path"`
	Permissions []string `yaml:"permissions,omitempty"`
}

// Kind tells projects and groups apart.
type Kind string

// The kinds of resources.
const (
	KindProject Kind = "project"
	KindGroup   Kind = "group"
)

// Target is a resolved resource: a project or group path with the permissions
// it gets and where it came from.
type Target struct {
	Kind        Kind
	Path        string
	Permissions []string
	Source      string
}

var (
	permRe = regexp.MustCompile(`^[a-z][a-z0-9_]*$`)
	hostRe = regexp.MustCompile(`^[A-Za-z0-9]([A-Za-z0-9.-]*[A-Za-z0-9])?(:[0-9]+)?$`)
	pathRe = regexp.MustCompile(`^[A-Za-z0-9_.][A-Za-z0-9_.-]*(/[A-Za-z0-9_.][A-Za-z0-9_.-]*)*$`)
	durRe  = regexp.MustCompile(`^([0-9]+)([dwh])$`)
)

// Load reads, parses and checks a config file. Unknown keys are errors, so a
// typo doesn't silently drop a permission.
func Load(path string) (*Config, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read config: %w", err)
	}
	c, err := Parse(data)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	abs, err := filepath.Abs(path)
	if err != nil {
		return nil, err
	}
	c.dir = filepath.Dir(abs)
	return c, nil
}

// Parse parses and checks the content of a config file. Relative paths are
// resolved against the current directory.
func Parse(data []byte) (*Config, error) {
	var c Config
	dec := yaml.NewDecoder(bytes.NewReader(data))
	dec.KnownFields(true)
	if err := dec.Decode(&c); err != nil {
		return nil, fmt.Errorf("parse config: %w", err)
	}
	if err := c.Validate(); err != nil {
		return nil, err
	}
	c.dir = "."
	return &c, nil
}

// Validate checks everything that can be checked without asking GitLab.
func (c *Config) Validate() error {
	var errs []error
	add := func(format string, a ...any) { errs = append(errs, fmt.Errorf(format, a...)) }

	if c.Version != 1 {
		add("version: must be 1, is %d", c.Version)
	}
	if !hostRe.MatchString(c.Host) {
		add("host: %q is not a host name (e.g. gitlab.com or gitlab.example.com)", c.Host)
	}
	if strings.TrimSpace(c.Token.Name) == "" {
		add("token.name: must not be empty")
	}
	if len(c.Token.Description) > 255 {
		add("token.description: longer than 255 characters")
	}
	if c.Token.ExpiresIn != "" && c.Token.ExpiresAt != "" {
		add("token: set expires_in or expires_at, not both")
	} else if _, err := c.ExpiresAt(time.Now()); err != nil {
		errs = append(errs, err)
	}
	if c.OmarigRigs == "" && len(c.Projects) == 0 && len(c.Groups) == 0 {
		add("no resources: add projects, groups or omarig_rigs")
	}
	checkList := func(where string, perms []string) {
		seen := map[string]bool{}
		for _, p := range perms {
			if !permRe.MatchString(p) {
				add("%s: %q is not a permission name (like read_project)", where, p)
			}
			if seen[p] {
				add("%s: %q is listed twice", where, p)
			}
			seen[p] = true
		}
	}
	checkList("permissions", c.Permissions)
	checkList("user_permissions", c.UserPermissions)
	for _, kl := range []struct {
		kind string
		list []Resource
	}{{"projects", c.Projects}, {"groups", c.Groups}} {
		kind := kl.kind
		for i, r := range kl.list {
			if !pathRe.MatchString(r.Path) {
				add("%s[%d].path: %q is not a GitLab path (group/project)", kind, i, r.Path)
			}
			if r.Permissions != nil {
				checkList(fmt.Sprintf("%s[%d].permissions", kind, i), r.Permissions)
			}
		}
	}
	needDefault := c.OmarigRigs != ""
	for _, r := range append(append([]Resource{}, c.Projects...), c.Groups...) {
		if r.Permissions == nil {
			needDefault = true
		}
	}
	if needDefault && len(c.Permissions) == 0 {
		add("permissions: empty, but at least one resource uses the default list")
	}
	return errors.Join(errs...)
}

// ExpiresAt returns the token's expiry date (UTC, YYYY-MM-DD) as of now.
func (c *Config) ExpiresAt(now time.Time) (string, error) {
	today := now.UTC().Truncate(24 * time.Hour)
	var at time.Time
	if c.Token.ExpiresAt != "" {
		t, err := time.Parse(time.DateOnly, c.Token.ExpiresAt)
		if err != nil {
			return "", fmt.Errorf("token.expires_at: %q is not a date (YYYY-MM-DD)", c.Token.ExpiresAt)
		}
		at = t
	} else {
		in := c.Token.ExpiresIn
		if in == "" {
			in = DefaultExpiresIn
		}
		days, err := ParseDays(in)
		if err != nil {
			return "", fmt.Errorf("token.expires_in: %w", err)
		}
		at = today.AddDate(0, 0, days)
	}
	if !at.After(today) {
		return "", fmt.Errorf("token: expiry %s is not in the future", at.Format(time.DateOnly))
	}
	if at.After(today.AddDate(0, 0, MaxLifetimeDays)) {
		return "", fmt.Errorf("token: expiry %s is more than %d days away (GitLab's limit)", at.Format(time.DateOnly), MaxLifetimeDays)
	}
	return at.Format(time.DateOnly), nil
}

// ParseDays parses a lifetime like 30d, 4w or 720h (whole days) into days.
func ParseDays(s string) (int, error) {
	m := durRe.FindStringSubmatch(s)
	if m == nil {
		return 0, fmt.Errorf("%q is not a lifetime (like 30d, 4w or 720h)", s)
	}
	n, _ := strconv.Atoi(m[1])
	switch m[2] {
	case "w":
		n *= 7
	case "h":
		if n%24 != 0 {
			return 0, fmt.Errorf("%q: hours must be a multiple of 24", s)
		}
		n /= 24
	}
	if n < 1 {
		return 0, fmt.Errorf("%q: at least one day", s)
	}
	return n, nil
}

// OmarigRigsPath returns the omarig rigs file's path, resolved against the
// config file's directory, or "" if the config has none.
func (c *Config) OmarigRigsPath() string {
	if c.OmarigRigs == "" {
		return ""
	}
	p := c.OmarigRigs
	if p == "~" || strings.HasPrefix(p, "~/") {
		if home, err := os.UserHomeDir(); err == nil {
			p = filepath.Join(home, p[1:])
		}
	}
	p = filepath.FromSlash(p)
	if !filepath.IsAbs(p) {
		p = filepath.Join(c.dir, p)
	}
	return filepath.Clean(p)
}

// Targets returns every project and group the token covers, with the
// permissions each gets. Projects from omarig_rigs come first. A path listed
// twice is an error. warn receives notes about skipped omarig repos.
func (c *Config) Targets(warn func(string)) ([]Target, error) {
	var out []Target
	seen := map[string]string{}
	addTarget := func(t Target) error {
		key := string(t.Kind) + ":" + strings.ToLower(t.Path)
		if prev, ok := seen[key]; ok {
			if prev == "omarig_rigs" && t.Source == "projects" {
				// An explicit entry overrides the one from rigs.yaml.
				for i := range out {
					if out[i].Kind == t.Kind && strings.EqualFold(out[i].Path, t.Path) {
						out[i] = t
					}
				}
				seen[key] = t.Source
				return nil
			}
			return fmt.Errorf("%s %s is listed twice (%s and %s)", t.Kind, t.Path, prev, t.Source)
		}
		seen[key] = t.Source
		out = append(out, t)
		return nil
	}
	if path := c.OmarigRigsPath(); path != "" {
		rigs, err := omarig.Load(path)
		if err != nil {
			return nil, err
		}
		paths, warnings := rigs.Projects(c.Host)
		for _, w := range warnings {
			if warn != nil {
				warn("omarig_rigs: " + w)
			}
		}
		if len(paths) == 0 {
			return nil, fmt.Errorf("omarig_rigs: %s has no repo on %s", path, c.Host)
		}
		for _, p := range paths {
			if err := addTarget(Target{KindProject, p, c.Permissions, "omarig_rigs"}); err != nil {
				return nil, err
			}
		}
	}
	for _, r := range c.Projects {
		if err := addTarget(Target{KindProject, r.Path, c.permsFor(r), "projects"}); err != nil {
			return nil, err
		}
	}
	for _, r := range c.Groups {
		if err := addTarget(Target{KindGroup, r.Path, c.permsFor(r), "groups"}); err != nil {
			return nil, err
		}
	}
	return out, nil
}

func (c *Config) permsFor(r Resource) []string {
	if r.Permissions != nil {
		return r.Permissions
	}
	return c.Permissions
}
