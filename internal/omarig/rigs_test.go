package omarig

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestParseRemote(t *testing.T) {
	tests := []struct {
		in, host, path string
		wantErr        bool
	}{
		{"git@gitlab.example.com:group/project.git", "gitlab.example.com", "group/project", false},
		{"git@gitlab.example.com:group/sub/project", "gitlab.example.com", "group/sub/project", false},
		{"ssh://git@gitlab.example.com:2222/group/project.git", "gitlab.example.com:2222", "group/project", false},
		{"https://gitlab.example.com/group/sub/project.git", "gitlab.example.com", "group/sub/project", false},
		{"https://user@gitlab.example.com/group/project/", "gitlab.example.com", "group/project", false},
		{"gitlab.example.com:group/project", "gitlab.example.com", "group/project", false},
		{"", "", "", true},
		{"ftp://gitlab.example.com/group/project", "", "", true},
		{"https://gitlab.example.com/project", "", "", true},
		{"/local/path/repo", "", "", true},
	}
	for _, tt := range tests {
		t.Run(tt.in, func(t *testing.T) {
			host, path, err := ParseRemote(tt.in)
			if (err != nil) != tt.wantErr {
				t.Fatalf("err = %v, wantErr %v", err, tt.wantErr)
			}
			if host != tt.host || path != tt.path {
				t.Errorf("got (%q, %q), want (%q, %q)", host, path, tt.host, tt.path)
			}
		})
	}
}

const sample = `version: 1
repos:
  - name: api
    url: git@gitlab.example.com:acme/api.git
    ref: main
  - name: api-review
    url: https://gitlab.example.com/acme/api.git
  - name: web
    url: ssh://git@gitlab.example.com:2222/acme/frontend/web.git
  - name: scratch
  - name: lib
    url: git@github.com:acme/lib.git
rigs:
  - name: team
    spec: rigs/team/rig.yaml
`

func TestProjects(t *testing.T) {
	r, err := Parse([]byte(sample))
	if err != nil {
		t.Fatal(err)
	}
	paths, warnings := r.Projects("gitlab.example.com")
	want := []string{"acme/api", "acme/frontend/web"}
	if !reflect.DeepEqual(paths, want) {
		t.Errorf("paths = %v, want %v", paths, want)
	}
	if len(warnings) != 2 {
		t.Fatalf("warnings = %v, want 2", warnings)
	}
	if !strings.Contains(warnings[0], `"scratch"`) || !strings.Contains(warnings[1], "github.com") {
		t.Errorf("unexpected warnings: %v", warnings)
	}
	if got := r.FirstHost(); got != "gitlab.example.com" {
		t.Errorf("FirstHost = %q", got)
	}
}

func TestParseRejects(t *testing.T) {
	if _, err := Parse([]byte("version: 2\n")); err == nil {
		t.Error("version 2 accepted")
	}
	if _, err := Parse([]byte("version: [\n")); err == nil {
		t.Error("broken yaml accepted")
	}
	if _, err := Load(filepath.Join(t.TempDir(), "missing.yaml")); err == nil {
		t.Error("missing file accepted")
	}
}

func TestLoad(t *testing.T) {
	p := filepath.Join(t.TempDir(), "rigs.yaml")
	if err := os.WriteFile(p, []byte(sample), 0o600); err != nil {
		t.Fatal(err)
	}
	r, err := Load(p)
	if err != nil {
		t.Fatal(err)
	}
	if len(r.Repos) != 5 {
		t.Errorf("repos = %d", len(r.Repos))
	}
}
