package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/omagentic/gl-token-creator/internal/gitlab"
	"github.com/omagentic/gl-token-creator/internal/preset"
)

// fakeGitLab answers the queries the commands send, from a small in-memory
// GitLab.
type fakeGitLab struct {
	projects map[string]int
	tokens   []gitlab.Token
	created  []map[string]any
	revoked  []string
	host     string
}

func (f *fakeGitLab) GraphQL(_ context.Context, q string, vars map[string]any) (json.RawMessage, error) {
	var out any
	switch {
	case strings.Contains(q, "accessTokenPermissions"):
		var ps []map[string]any
		for _, p := range preset.Resource {
			ps = append(ps, map[string]any{"name": p.Name, "category": "repository", "boundaries": []string{"PROJECT"}, "description": "Grants " + p.Name + ". More text."})
		}
		ps = append(ps, map[string]any{"name": "read_user", "category": "system_access", "boundaries": []string{"USER", "INSTANCE"}})
		out = map[string]any{"accessTokenPermissions": ps}
	case strings.Contains(q, "personalAccessTokenCreate"):
		f.created = append(f.created, vars["input"].(map[string]any))
		out = map[string]any{"personalAccessTokenCreate": map[string]any{"token": "glpat-fake-secret", "errors": []string{}}}
	case strings.Contains(q, "personalAccessTokenRevoke"):
		f.revoked = append(f.revoked, vars["id"].(string))
		out = map[string]any{"personalAccessTokenRevoke": map[string]any{"errors": []string{}}}
	case strings.Contains(q, "personalAccessTokens"):
		out = map[string]any{"currentUser": map[string]any{"personalAccessTokens": map[string]any{
			"nodes": f.tokens, "pageInfo": map[string]any{"hasNextPage": false},
		}}}
	case strings.Contains(q, "currentUser"):
		out = map[string]any{"currentUser": map[string]any{"username": "alice"}}
	case strings.Contains(q, "project(fullPath"):
		m := map[string]any{}
		for k, v := range vars {
			if id, ok := f.projects[v.(string)]; ok {
				m[k] = map[string]any{"id": fmt.Sprintf("gid://gitlab/Project/%d", id), "fullPath": v}
			} else {
				m[k] = nil
			}
		}
		out = m
	default:
		return nil, fmt.Errorf("unexpected query %s", q)
	}
	b, err := json.Marshal(out)
	return b, err
}

type harness struct {
	app            *App
	gl             *fakeGitLab
	stdout, stderr *bytes.Buffer
	dir            string
}

func newHarness(t *testing.T) *harness {
	t.Helper()
	h := &harness{
		gl:     &fakeGitLab{projects: map[string]int{"acme/api": 11, "acme/web": 12}},
		stdout: &bytes.Buffer{},
		stderr: &bytes.Buffer{},
		dir:    t.TempDir(),
	}
	h.app = &App{
		Stdin:           strings.NewReader(""),
		Stdout:          h.stdout,
		Stderr:          h.stderr,
		Now:             func() time.Time { return time.Date(2026, 12, 17, 10, 0, 0, 0, time.UTC) },
		StdinIsTerminal: func() bool { return false },
		Getenv:          func(string) string { return "" },
		Version:         "test",
	}
	h.app.NewTransport = func(host, _ string) (gitlab.Transport, error) {
		h.gl.host = host
		return h.gl, nil
	}
	return h
}

func (h *harness) run(t *testing.T, args ...string) int {
	t.Helper()
	h.stdout.Reset()
	h.stderr.Reset()
	return h.app.Run(context.Background(), args)
}

func (h *harness) path(p string) string { return filepath.Join(h.dir, p) }

func writeRigs(t *testing.T, path string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	content := `version: 1
repos:
  - name: api
    url: git@gitlab.example.com:acme/api.git
  - name: web
    url: https://gitlab.example.com/acme/web.git
  - name: notes
`
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestOmarigFlow(t *testing.T) {
	h := newHarness(t)
	rigs := h.path(filepath.Join("teams", "alpha", "rigs.yaml"))
	writeRigs(t, rigs)
	cfg := h.path(filepath.Join("tokens", "alpha.yaml"))
	if err := os.MkdirAll(filepath.Dir(cfg), 0o755); err != nil {
		t.Fatal(err)
	}

	if code := h.run(t, "init", "--omarig-rigs", rigs, "-o", cfg); code != 0 {
		t.Fatalf("init failed: %s", h.stderr)
	}
	data, err := os.ReadFile(cfg)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"host: gitlab.example.com", "name: omarig-alpha", "omarig_rigs: ../teams/alpha/rigs.yaml"} {
		if !strings.Contains(string(data), want) {
			t.Errorf("config lacks %q:\n%s", want, data)
		}
	}
	if !strings.Contains(h.stderr.String(), `"notes" has no url`) {
		t.Errorf("no note about the local repo: %s", h.stderr)
	}
	if code := h.run(t, "init", "--omarig-rigs", rigs, "-o", cfg); code == 0 || !strings.Contains(h.stderr.String(), "--force") {
		t.Errorf("init overwrote the config: %s", h.stderr)
	}

	if code := h.run(t, "plan", "-c", cfg); code != 0 {
		t.Fatalf("plan failed: %s", h.stderr)
	}
	for _, want := range []string{`Token "omarig-alpha" for @alice on gitlab.example.com, expires 2027-03-17`, "acme/api", "(from omarig_rigs)", "on acme/api, acme/web:", "push_code", "on your account:"} {
		if !strings.Contains(h.stderr.String(), want) {
			t.Errorf("plan output lacks %q:\n%s", want, h.stderr)
		}
	}
	if h.stdout.Len() != 0 || len(h.gl.created) != 0 {
		t.Errorf("plan wrote to stdout or created a token")
	}

	h.gl.tokens = []gitlab.Token{{ID: "gid://gitlab/PersonalAccessToken/5", Name: "omarig-alpha", Active: true}}
	if code := h.run(t, "create", "-c", cfg, "--replace"); code != 0 {
		t.Fatalf("create failed: %s", h.stderr)
	}
	if h.stdout.String() != "glpat-fake-secret\n" {
		t.Errorf("stdout = %q, want only the token", h.stdout)
	}
	if strings.Contains(h.stderr.String(), "glpat-fake-secret") {
		t.Error("token leaked to stderr")
	}
	if len(h.gl.revoked) != 1 || h.gl.revoked[0] != "gid://gitlab/PersonalAccessToken/5" {
		t.Errorf("revoked = %v", h.gl.revoked)
	}
	in := h.gl.created[0]
	scopes, _ := json.Marshal(in["granularScopes"])
	if in["name"] != "omarig-alpha" || in["expiresAt"] != "2027-03-17" ||
		!strings.Contains(string(scopes), `"resourceIds":["gid://gitlab/Project/11","gid://gitlab/Project/12"]`) ||
		!strings.Contains(string(scopes), `{"access":"USER","permissions":["read_user"]}`) {
		t.Errorf("create input = %v / %s", in, scopes)
	}
}

func TestCreateWithoutReplaceKeepsOldTokens(t *testing.T) {
	h := newHarness(t)
	cfg := h.path("c.yaml")
	if code := h.run(t, "init", "--host", "gitlab.example.com", "-o", cfg); code != 0 {
		t.Fatal(h.stderr)
	}
	data, _ := os.ReadFile(cfg)
	if err := os.WriteFile(cfg, bytes.Replace(data, []byte("my-group/my-project"), []byte("acme/api"), 1), 0o600); err != nil {
		t.Fatal(err)
	}
	h.gl.tokens = []gitlab.Token{{ID: "gid://gitlab/PersonalAccessToken/5", Name: "my-token", Active: true}}
	out := h.path("token.txt")
	if code := h.run(t, "create", "-c", cfg, "--output-file", out); code != 0 {
		t.Fatal(h.stderr)
	}
	if h.stdout.Len() != 0 {
		t.Errorf("stdout = %q", h.stdout)
	}
	tok, err := os.ReadFile(out)
	if err != nil || string(tok) != "glpat-fake-secret\n" {
		t.Fatalf("token file = %q, %v", tok, err)
	}
	if runtime.GOOS != "windows" {
		if fi, _ := os.Stat(out); fi.Mode().Perm() != 0o600 {
			t.Errorf("token file mode = %v", fi.Mode().Perm())
		}
	}
	if len(h.gl.revoked) != 0 || !strings.Contains(h.stderr.String(), "use --replace") {
		t.Errorf("revoked = %v, stderr = %s", h.gl.revoked, h.stderr)
	}
	if code := h.run(t, "create", "-c", cfg, "--output-file", out); code == 0 || len(h.gl.created) != 1 {
		t.Errorf("create overwrote the token file or created a second token")
	}
}

func TestPlanReportsProblems(t *testing.T) {
	h := newHarness(t)
	cfg := h.path("c.yaml")
	if code := h.run(t, "init", "-o", cfg); code != 0 {
		t.Fatal(h.stderr)
	}
	data, _ := os.ReadFile(cfg)
	data = bytes.Replace(data, []byte("  - push_code "), []byte("  - push_cod "), 1)
	if err := os.WriteFile(cfg, data, 0o600); err != nil {
		t.Fatal(err)
	}
	if code := h.run(t, "plan", "-c", cfg); code == 0 {
		t.Fatal("plan accepted a broken config")
	}
	for _, want := range []string{"project my-group/my-project: not found", `unknown permission "push_cod" (did you mean push_code?)`} {
		if !strings.Contains(h.stderr.String(), want) {
			t.Errorf("stderr lacks %q:\n%s", want, h.stderr)
		}
	}
	if h.gl.host != "gitlab.com" {
		t.Errorf("host = %q", h.gl.host)
	}
}

func TestInitOmarigNeedsPath(t *testing.T) {
	h := newHarness(t)
	if code := h.run(t, "init", "--omarig", "-o", h.path("c.yaml")); code == 0 || !strings.Contains(h.stderr.String(), "--omarig-rigs") {
		t.Errorf("init --omarig without a terminal: %s", h.stderr)
	}
	rigs := h.path("team/rigs.yaml")
	writeRigs(t, rigs)
	h.app.StdinIsTerminal = func() bool { return true }
	h.app.Stdin = strings.NewReader(rigs + "\n")
	if code := h.run(t, "init", "--omarig", "-o", "-"); code != 0 {
		t.Fatal(h.stderr)
	}
	if !strings.Contains(h.stdout.String(), "omarig_rigs:") || !strings.Contains(h.stderr.String(), "rigs.yaml: ") {
		t.Errorf("stdout = %s\nstderr = %s", h.stdout, h.stderr)
	}
}

func TestPermissionsCommand(t *testing.T) {
	h := newHarness(t)
	if code := h.run(t, "permissions", "--search", "code", "--boundary", "project"); code != 0 {
		t.Fatal(h.stderr)
	}
	out := h.stdout.String()
	if !strings.Contains(out, "push_code") || strings.Contains(out, "read_user") || strings.Contains(out, "More text") {
		t.Errorf("output:\n%s", out)
	}
	if code := h.run(t, "permissions", "--boundary", "user", "--json"); code != 0 {
		t.Fatal(h.stderr)
	}
	var ps []gitlab.Permission
	if err := json.Unmarshal(h.stdout.Bytes(), &ps); err != nil || len(ps) != 1 || ps[0].Name != "read_user" {
		t.Errorf("json = %s (%v)", h.stdout, err)
	}
}

func TestTransportSelection(t *testing.T) {
	a := New("x")
	a.Getenv = func(string) string { return "" }
	if tr, err := a.defaultTransport("gitlab.com", "auto"); err != nil || tr.(*gitlab.GlabTransport).Host != "gitlab.com" {
		t.Errorf("auto without token = %T %v", tr, err)
	}
	if _, err := a.defaultTransport("gitlab.com", "http"); err == nil {
		t.Error("http without token accepted")
	}
	if _, err := a.defaultTransport("gitlab.com", "carrier-pigeon"); err == nil {
		t.Error("unknown transport accepted")
	}
	a.Getenv = func(string) string { return "tok" }
	if tr, err := a.defaultTransport("gitlab.example.com", "auto"); err != nil || tr.(*gitlab.HTTPTransport).BaseURL != "https://gitlab.example.com" {
		t.Errorf("auto with token = %T %v", tr, err)
	}
}

func TestVersion(t *testing.T) {
	h := newHarness(t)
	if code := h.run(t, "version"); code != 0 || h.stdout.String() != "gl-token-creator test\n" {
		t.Errorf("version: %q", h.stdout)
	}
}
