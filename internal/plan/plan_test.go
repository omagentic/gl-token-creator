package plan

import (
	"reflect"
	"strings"
	"testing"

	"github.com/omagentic/gl-token-creator/internal/config"
	"github.com/omagentic/gl-token-creator/internal/gitlab"
)

var catalog = []gitlab.Permission{
	{Name: "read_project", Boundaries: []gitlab.Boundary{"GROUP", "PROJECT", "USER"}},
	{Name: "download_code", Boundaries: []gitlab.Boundary{"PROJECT"}},
	{Name: "push_code", Boundaries: []gitlab.Boundary{"PROJECT"}},
	{Name: "read_user", Boundaries: []gitlab.Boundary{"INSTANCE", "USER"}},
}

func cfg(t *testing.T, y string) (*config.Config, []config.Target) {
	t.Helper()
	c, err := config.Parse([]byte(y))
	if err != nil {
		t.Fatal(err)
	}
	targets, err := c.Targets(nil)
	if err != nil {
		t.Fatal(err)
	}
	return c, targets
}

const base = `version: 1
host: gitlab.example.com
token: {name: team, description: d}
projects:
  - path: acme/api
  - path: acme/web
    permissions: [read_project]
groups:
  - path: acme/libs
permissions: [push_code, read_project, download_code]
user_permissions: [read_user]
`

func TestBuild(t *testing.T) {
	c, targets := cfg(t, base)
	pids := map[string]string{"acme/api": "gid://gitlab/Project/1", "acme/web": "gid://gitlab/Project/2"}
	gids := map[string]string{"acme/libs": "gid://gitlab/Group/9"}
	p, err := Build(c, "2027-01-01", targets, pids, gids, catalog)
	if err != nil {
		t.Fatal(err)
	}
	want := []gitlab.GranularScope{
		{Access: "SELECTED_MEMBERSHIPS", Permissions: []string{"download_code", "push_code", "read_project"}, ResourceIDs: []string{"gid://gitlab/Project/1", "gid://gitlab/Group/9"}},
		{Access: "SELECTED_MEMBERSHIPS", Permissions: []string{"read_project"}, ResourceIDs: []string{"gid://gitlab/Project/2"}},
		{Access: "USER", Permissions: []string{"read_user"}},
	}
	if !reflect.DeepEqual(p.Scopes, want) {
		t.Errorf("scopes = %+v\nwant %+v", p.Scopes, want)
	}
	if p.Name != "team" || p.Description != "d" || p.ExpiresAt != "2027-01-01" || len(p.Targets) != 3 {
		t.Errorf("plan = %+v", p)
	}
}

func TestBuildErrors(t *testing.T) {
	y := strings.Replace(base, "permissions: [push_code,", "permissions: [push_cod,", 1)
	y = strings.Replace(y, "user_permissions: [read_user]", "user_permissions: [read_user, download_code]", 1)
	y = strings.Replace(y, "    permissions: [read_project]", "    permissions: [read_user]", 1)
	c, targets := cfg(t, y)
	_, err := Build(c, "2027-01-01", targets, map[string]string{"acme/api": "gid://gitlab/Project/1"}, nil, catalog)
	if err == nil {
		t.Fatal("no error")
	}
	for _, want := range []string{
		`unknown permission "push_cod" (did you mean push_code?)`,
		"project acme/web: not found",
		"group acme/libs: not found",
		"project acme/web: read_user does not apply to projects or groups (it applies to: instance, user)",
		"user_permissions: download_code does not apply to the user",
	} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("error lacks %q:\n%v", want, err)
		}
	}
}

func TestSuggest(t *testing.T) {
	if got := Suggest("read_projet", catalog, 3); !reflect.DeepEqual(got, []string{"read_project"}) {
		t.Errorf("Suggest = %v", got)
	}
	if got := Suggest("zzzzzzzz", catalog, 3); got != nil {
		t.Errorf("Suggest = %v", got)
	}
}
