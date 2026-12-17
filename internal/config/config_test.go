package config

import (
	"flag"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/omagentic/gl-token-creator/internal/preset"
)

var update = flag.Bool("update", false, "rewrite golden files")

const valid = `version: 1
host: gitlab.example.com
token:
  name: team-alpha
  expires_in: 30d
projects:
  - path: acme/api
  - path: acme/web
    permissions: [read_project]
groups:
  - path: acme/libs
permissions: [read_project, download_code]
user_permissions: [read_user]
`

func TestParseValid(t *testing.T) {
	c, err := Parse([]byte(valid))
	if err != nil {
		t.Fatal(err)
	}
	targets, err := c.Targets(nil)
	if err != nil {
		t.Fatal(err)
	}
	want := []Target{
		{KindProject, "acme/api", []string{"read_project", "download_code"}, "projects"},
		{KindProject, "acme/web", []string{"read_project"}, "projects"},
		{KindGroup, "acme/libs", []string{"read_project", "download_code"}, "groups"},
	}
	if !reflect.DeepEqual(targets, want) {
		t.Errorf("targets = %+v\nwant %+v", targets, want)
	}
}

func TestValidateErrors(t *testing.T) {
	tests := []struct {
		name, yaml, want string
	}{
		{"unknown key", valid + "permissionz: [x]\n", "field permissionz not found"},
		{"version", strings.Replace(valid, "version: 1", "version: 2", 1), "version: must be 1"},
		{"host", strings.Replace(valid, "gitlab.example.com", "https://gitlab.example.com", 1), "host:"},
		{"name", strings.Replace(valid, "name: team-alpha", "name: ''", 1), "token.name"},
		{"lifetime", strings.Replace(valid, "30d", "30x", 1), "expires_in"},
		{"too long", strings.Replace(valid, "30d", "400d", 1), "more than 365 days"},
		{"both expiries", strings.Replace(valid, "expires_in: 30d", "expires_in: 30d\n  expires_at: 2099-01-01", 1), "not both"},
		{"past", strings.Replace(valid, "expires_in: 30d", "expires_at: 2020-01-01", 1), "not in the future"},
		{"bad date", strings.Replace(valid, "expires_in: 30d", "expires_at: tomorrow", 1), "not a date"},
		{"bad permission", strings.Replace(valid, "download_code]", "Download Code]", 1), "not a permission name"},
		{"duplicate permission", strings.Replace(valid, "download_code]", "read_project]", 1), "listed twice"},
		{"bad path", strings.Replace(valid, "acme/api", "/acme/api/", 1), "not a GitLab path"},
		{"no resources", "version: 1\nhost: gitlab.com\ntoken: {name: x}\npermissions: [read_project]\n", "no resources"},
		{"no defaults", "version: 1\nhost: gitlab.com\ntoken: {name: x}\nprojects: [{path: a/b}]\n", "permissions: empty"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := Parse([]byte(tt.yaml))
			if err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Fatalf("err = %v, want it to contain %q", err, tt.want)
			}
		})
	}
}

func TestPerResourcePermissionsWithoutDefault(t *testing.T) {
	y := "version: 1\nhost: gitlab.com\ntoken: {name: x}\nprojects: [{path: a/b, permissions: [read_project]}]\n"
	if _, err := Parse([]byte(y)); err != nil {
		t.Fatal(err)
	}
}

func TestExpiresAt(t *testing.T) {
	now := time.Date(2026, 12, 17, 23, 30, 0, 0, time.UTC)
	tests := map[string]string{"": "2027-03-17", "1d": "2026-12-18", "2w": "2026-12-31", "48h": "2026-12-19", "365d": "2027-12-17"}
	for in, want := range tests {
		c := Config{Token: Token{ExpiresIn: in}}
		got, err := c.ExpiresAt(now)
		if err != nil || got != want {
			t.Errorf("ExpiresAt(%q) = %q, %v; want %q", in, got, err, want)
		}
	}
	for _, bad := range []string{"0d", "25h", "d", "1y"} {
		c := Config{Token: Token{ExpiresIn: bad}}
		if _, err := c.ExpiresAt(now); err == nil {
			t.Errorf("ExpiresAt(%q) accepted", bad)
		}
	}
}

func writeFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestOmarigRigs(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, "team", "rigs.yaml"), `version: 1
repos:
  - name: api
    url: git@gitlab.example.com:acme/api.git
  - name: web
    url: https://gitlab.example.com/acme/web.git
  - name: scratch
`)
	writeFile(t, filepath.Join(dir, "cfg", DefaultFile), `version: 1
host: gitlab.example.com
token: {name: team}
omarig_rigs: ../team/rigs.yaml
projects:
  - path: acme/web
    permissions: [read_project]
  - path: acme/docs
permissions: [read_project, push_code]
`)
	c, err := Load(filepath.Join(dir, "cfg", DefaultFile))
	if err != nil {
		t.Fatal(err)
	}
	if got, want := c.OmarigRigsPath(), filepath.Join(dir, "team", "rigs.yaml"); got != want {
		t.Errorf("OmarigRigsPath = %q, want %q", got, want)
	}
	var warnings []string
	targets, err := c.Targets(func(s string) { warnings = append(warnings, s) })
	if err != nil {
		t.Fatal(err)
	}
	want := []Target{
		{KindProject, "acme/api", []string{"read_project", "push_code"}, "omarig_rigs"},
		{KindProject, "acme/web", []string{"read_project"}, "projects"},
		{KindProject, "acme/docs", []string{"read_project", "push_code"}, "projects"},
	}
	if !reflect.DeepEqual(targets, want) {
		t.Errorf("targets = %+v\nwant %+v", targets, want)
	}
	if len(warnings) != 1 || !strings.Contains(warnings[0], "scratch") {
		t.Errorf("warnings = %v", warnings)
	}
}

func TestOmarigRigsNoMatchingRepo(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, "rigs.yaml"), "version: 1\nrepos:\n  - name: a\n    url: git@github.com:acme/a.git\n")
	writeFile(t, filepath.Join(dir, DefaultFile), "version: 1\nhost: gitlab.com\ntoken: {name: x}\nomarig_rigs: rigs.yaml\npermissions: [read_project]\n")
	c, err := Load(filepath.Join(dir, DefaultFile))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := c.Targets(nil); err == nil || !strings.Contains(err.Error(), "has no repo on gitlab.com") {
		t.Fatalf("err = %v", err)
	}
}

func TestDuplicateTarget(t *testing.T) {
	y := strings.Replace(valid, "  - path: acme/web\n", "  - path: ACME/api\n", 1)
	c, err := Parse([]byte(y))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := c.Targets(nil); err == nil || !strings.Contains(err.Error(), "listed twice") {
		t.Fatalf("err = %v", err)
	}
}

func TestRenderGolden(t *testing.T) {
	tests := map[string]TemplateOptions{
		"plain.yaml":  {Host: "gitlab.com", Name: "my-token"},
		"omarig.yaml": {Host: "gitlab.example.com", Name: "omarig-team-alpha", Description: "omarig team alpha: the agents' token", OmarigRigs: "../alpha/rigs.yaml"},
	}
	for name, opts := range tests {
		t.Run(name, func(t *testing.T) {
			out, err := Render(opts)
			if err != nil {
				t.Fatal(err)
			}
			c, err := Parse(out)
			if err != nil {
				t.Fatalf("rendered config does not parse: %v\n%s", err, out)
			}
			if !reflect.DeepEqual(c.Permissions, preset.ResourceNames()) || !reflect.DeepEqual(c.UserPermissions, preset.UserNames()) {
				t.Errorf("rendered permissions differ from the preset: %v / %v", c.Permissions, c.UserPermissions)
			}
			golden := filepath.Join("testdata", name)
			if *update {
				writeFile(t, golden, string(out))
			}
			want, err := os.ReadFile(golden)
			if err != nil {
				t.Fatalf("%v (run go test ./internal/config -update)", err)
			}
			if string(out) != string(want) {
				t.Errorf("rendered config differs from %s (run go test ./internal/config -update)\n%s", golden, out)
			}
		})
	}
}

func TestExamplesParse(t *testing.T) {
	files, err := filepath.Glob(filepath.Join("..", "..", "examples", "*.yaml"))
	if err != nil || len(files) == 0 {
		t.Fatalf("no examples: %v", err)
	}
	for _, f := range files {
		if _, err := Load(f); err != nil {
			t.Errorf("%s: %v", f, err)
		}
	}
}
