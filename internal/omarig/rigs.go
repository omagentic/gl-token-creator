// Package omarig reads an omarig team's rigs.yaml and turns its repos into
// GitLab project paths. Only the fields gl-token-creator needs are read;
// omarig itself validates the rest.
package omarig

import (
	"errors"
	"fmt"
	"net/url"
	"os"
	"strings"

	"go.yaml.in/yaml/v3"
)

// Repo is one entry of rigs.yaml's repos list.
type Repo struct {
	Name string `yaml:"name"`
	URL  string `yaml:"url"`
}

// Rigs is the part of rigs.yaml that matters here.
type Rigs struct {
	Version int    `yaml:"version"`
	Repos   []Repo `yaml:"repos"`
}

// Load reads and parses a rigs.yaml.
func Load(path string) (*Rigs, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read omarig rigs file: %w", err)
	}
	return Parse(data)
}

// Parse parses the content of a rigs.yaml.
func Parse(data []byte) (*Rigs, error) {
	var r Rigs
	if err := yaml.Unmarshal(data, &r); err != nil {
		return nil, fmt.Errorf("parse omarig rigs file: %w", err)
	}
	if r.Version != 1 {
		return nil, fmt.Errorf("omarig rigs file: unsupported version %d (want 1)", r.Version)
	}
	return &r, nil
}

// Projects returns the GitLab project paths of the repos hosted on host, in
// file order and without duplicates. Repos without a url and repos on other
// hosts are skipped; each skip is reported in warnings.
func (r *Rigs) Projects(host string) (paths, warnings []string) {
	want := hostname(host)
	seen := map[string]bool{}
	for _, repo := range r.Repos {
		if repo.URL == "" {
			warnings = append(warnings, fmt.Sprintf("repo %q has no url (a local repo), skipped", repo.Name))
			continue
		}
		h, p, err := ParseRemote(repo.URL)
		if err != nil {
			warnings = append(warnings, fmt.Sprintf("repo %q: %v, skipped", repo.Name, err))
			continue
		}
		if !strings.EqualFold(hostname(h), want) {
			warnings = append(warnings, fmt.Sprintf("repo %q is on %s, not %s, skipped", repo.Name, h, host))
			continue
		}
		if seen[p] {
			continue
		}
		seen[p] = true
		paths = append(paths, p)
	}
	return paths, warnings
}

// FirstHost returns the host of the first repo that has a parsable url, or ""
// if there is none.
func (r *Rigs) FirstHost() string {
	for _, repo := range r.Repos {
		if h, _, err := ParseRemote(repo.URL); err == nil {
			return h
		}
	}
	return ""
}

// ParseRemote splits a git remote URL into host and project path. It accepts
// the forms omarig accepts: git@host:group/project(.git),
// ssh://[user@]host[:port]/group/project(.git) and
// https://[user@]host[:port]/group/project(.git). Subgroups are kept.
func ParseRemote(remote string) (host, path string, err error) {
	remote = strings.TrimSpace(remote)
	switch {
	case remote == "":
		return "", "", errors.New("empty url")
	case strings.Contains(remote, "://"):
		u, perr := url.Parse(remote)
		if perr != nil {
			return "", "", fmt.Errorf("unparsable url %q", remote)
		}
		switch u.Scheme {
		case "ssh", "https", "http":
		default:
			return "", "", fmt.Errorf("unsupported url scheme %q", u.Scheme)
		}
		host, path = u.Host, u.Path
	default:
		// scp-like: [user@]host:path
		at := strings.LastIndex(remote[:max(strings.Index(remote, ":"), 0)], "@")
		rest := remote[at+1:]
		h, p, ok := strings.Cut(rest, ":")
		if !ok {
			return "", "", fmt.Errorf("unparsable url %q", remote)
		}
		host, path = h, p
	}
	path = strings.TrimSuffix(strings.Trim(path, "/"), ".git")
	path = strings.Trim(path, "/")
	if host == "" || path == "" || !strings.Contains(path, "/") {
		return "", "", fmt.Errorf("url %q has no <group>/<project> path", remote)
	}
	return host, path, nil
}

// hostname strips a port from host.
func hostname(host string) string {
	if u, err := url.Parse("//" + host); err == nil && u.Hostname() != "" {
		return u.Hostname()
	}
	return host
}
