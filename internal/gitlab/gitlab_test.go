package gitlab

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"reflect"
	"strings"
	"testing"
)

// fakeTransport answers with canned data and records the requests.
type fakeTransport struct {
	answers []string
	errs    []error
	queries []string
	vars    []map[string]any
}

func (f *fakeTransport) GraphQL(_ context.Context, q string, v map[string]any) (json.RawMessage, error) {
	i := len(f.queries)
	f.queries = append(f.queries, q)
	f.vars = append(f.vars, v)
	if i < len(f.errs) && f.errs[i] != nil {
		return nil, f.errs[i]
	}
	return json.RawMessage(f.answers[i]), nil
}

func TestCurrentUser(t *testing.T) {
	c := &Client{&fakeTransport{answers: []string{`{"currentUser":{"username":"alice"}}`, `{"currentUser":null}`}}}
	if u, err := c.CurrentUser(context.Background()); err != nil || u != "alice" {
		t.Fatalf("CurrentUser = %q, %v", u, err)
	}
	if _, err := c.CurrentUser(context.Background()); err == nil {
		t.Fatal("anonymous accepted")
	}
}

func TestPermissions(t *testing.T) {
	f := &fakeTransport{answers: []string{`{"accessTokenPermissions":[
		{"name":"push_code","boundaries":["PROJECT"]},
		{"name":"download_code","boundaries":["PROJECT"],"category":"repository"}]}`}}
	ps, err := (&Client{f}).Permissions(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(ps) != 2 || ps[0].Name != "download_code" || !ps[0].Allows(BoundaryProject) || ps[0].Allows(BoundaryUser) {
		t.Errorf("permissions = %+v", ps)
	}
	f = &fakeTransport{errs: []error{&GraphQLError{[]string{"Field 'accessTokenPermissions' doesn't exist on type 'Query'"}}}}
	if _, err := (&Client{f}).Permissions(context.Background()); err == nil || !strings.Contains(err.Error(), "19.2") {
		t.Errorf("err = %v", err)
	}
}

func TestResolve(t *testing.T) {
	f := &fakeTransport{answers: []string{`{"p0":{"id":"gid://gitlab/Project/1","fullPath":"a/b"},"p1":null,"g0":{"id":"gid://gitlab/Group/2","fullPath":"a"}}`}}
	pids, gids, err := (&Client{f}).Resolve(context.Background(), []string{"a/b", "a/missing"}, []string{"a"})
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(pids, map[string]string{"a/b": "gid://gitlab/Project/1"}) || gids["a"] != "gid://gitlab/Group/2" {
		t.Errorf("pids=%v gids=%v", pids, gids)
	}
	if !strings.Contains(f.queries[0], "query($p0: ID!, $p1: ID!, $g0: ID!)") || f.vars[0]["p1"] != "a/missing" {
		t.Errorf("query = %s vars = %v", f.queries[0], f.vars[0])
	}
}

func TestCreate(t *testing.T) {
	f := &fakeTransport{answers: []string{
		`{"personalAccessTokenCreate":{"token":"glpat-secret","errors":[]}}`,
		`{"personalAccessTokenCreate":{"token":null,"errors":["Name has already been taken"]}}`,
	}}
	c := &Client{f}
	nt := NewToken{Name: "n", Description: "d", ExpiresAt: "2027-01-01", Scopes: []GranularScope{{Access: AccessUser, Permissions: []string{"read_user"}}}}
	tok, err := c.Create(context.Background(), nt)
	if err != nil || tok != "glpat-secret" {
		t.Fatalf("Create = %q, %v", tok, err)
	}
	input := f.vars[0]["input"].(map[string]any)
	if input["name"] != "n" || input["expiresAt"] != "2027-01-01" || input["description"] != "d" {
		t.Errorf("input = %v", input)
	}
	b, _ := json.Marshal(input["granularScopes"])
	if string(b) != `[{"access":"USER","permissions":["read_user"]}]` {
		t.Errorf("granularScopes = %s", b)
	}
	if _, err := c.Create(context.Background(), nt); err == nil || !strings.Contains(err.Error(), "already been taken") {
		t.Errorf("err = %v", err)
	}
}

func TestActiveTokensAndRevoke(t *testing.T) {
	f := &fakeTransport{answers: []string{
		`{"currentUser":{"personalAccessTokens":{"nodes":[{"id":"gid://gitlab/PersonalAccessToken/1","name":"team","active":true},{"id":"x","name":"team-old","active":true}],"pageInfo":{"hasNextPage":true,"endCursor":"c1"}}}}`,
		`{"currentUser":{"personalAccessTokens":{"nodes":[{"id":"gid://gitlab/PersonalAccessToken/3","name":"team","active":true}],"pageInfo":{"hasNextPage":false,"endCursor":"c2"}}}}`,
		`{"personalAccessTokenRevoke":{"errors":[]}}`,
		`{"personalAccessTokenRevoke":{"errors":["not allowed"]}}`,
	}}
	c := &Client{f}
	toks, err := c.ActiveTokens(context.Background(), "team")
	if err != nil {
		t.Fatal(err)
	}
	if len(toks) != 2 || toks[0].ID != "gid://gitlab/PersonalAccessToken/1" || toks[1].ID != "gid://gitlab/PersonalAccessToken/3" {
		t.Errorf("tokens = %+v", toks)
	}
	if f.vars[1]["after"] != "c1" {
		t.Errorf("second page vars = %v", f.vars[1])
	}
	if err := c.Revoke(context.Background(), "gid://gitlab/PersonalAccessToken/1"); err != nil {
		t.Fatal(err)
	}
	if err := c.Revoke(context.Background(), "gid://gitlab/PersonalAccessToken/3"); err == nil {
		t.Fatal("revoke error ignored")
	}
}

func TestHTTPTransport(t *testing.T) {
	var gotAuth, gotQuery string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotAuth = r.Header.Get("Authorization")
		var req request
		body, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(body, &req)
		gotQuery = req.Query
		switch {
		case r.URL.Path != "/api/graphql":
			w.WriteHeader(http.StatusNotFound)
		case strings.Contains(req.Query, "boom"):
			fmt.Fprint(w, `{"errors":[{"message":"boom happened"}]}`)
		case strings.Contains(req.Query, "deny"):
			w.WriteHeader(http.StatusUnauthorized)
		case strings.Contains(req.Query, "html"):
			w.WriteHeader(http.StatusBadGateway)
			fmt.Fprint(w, "<html>glpat-should-not-leak</html>")
		default:
			fmt.Fprint(w, `{"data":{"ok":true}}`)
		}
	}))
	defer srv.Close()
	tr := &HTTPTransport{BaseURL: srv.URL + "/", Token: "tok"}
	data, err := tr.GraphQL(context.Background(), "query { ok }", nil)
	if err != nil || string(data) != `{"ok":true}` {
		t.Fatalf("GraphQL = %s, %v", data, err)
	}
	if gotAuth != "Bearer tok" || gotQuery != "query { ok }" {
		t.Errorf("auth=%q query=%q", gotAuth, gotQuery)
	}
	var ge *GraphQLError
	if _, err := tr.GraphQL(context.Background(), "boom", nil); !errors.As(err, &ge) {
		t.Errorf("err = %v", err)
	}
	if _, err := tr.GraphQL(context.Background(), "deny", nil); err == nil || !strings.Contains(err.Error(), "401") {
		t.Errorf("err = %v", err)
	}
	if _, err := tr.GraphQL(context.Background(), "html", nil); err == nil || strings.Contains(err.Error(), "glpat") {
		t.Errorf("err = %v", err)
	}
}

// TestHelperProcess is not a test: it is the fake glab that the glab
// transport tests run (the test binary re-executes itself).
func TestHelperProcess(*testing.T) {
	if os.Getenv("GLTC_FAKE_GLAB") == "" {
		return
	}
	args := os.Args
	for i, a := range args {
		if a == "--" {
			args = args[i+1:]
			break
		}
	}
	body, _ := io.ReadAll(os.Stdin)
	want := []string{"api", "graphql", "--hostname", "gitlab.example.com", "-H", "Content-Type: application/json", "--input", "-"}
	if !reflect.DeepEqual(args, want) {
		fmt.Fprintf(os.Stderr, "glab: unexpected args %q\n", args)
		os.Exit(2)
	}
	switch os.Getenv("GLTC_FAKE_GLAB") {
	case "ok":
		var req request
		_ = json.Unmarshal(body, &req)
		fmt.Printf(`{"data":{"echo":%q,"var":%q}}`, req.Query, req.Variables["x"])
	case "gqlerror":
		fmt.Print(`{"errors":[{"message":"nope"}]}`)
		fmt.Fprintln(os.Stderr, "glab: nope")
		os.Exit(1)
	case "auth":
		fmt.Fprintln(os.Stderr, "glab: 401 Unauthorized\nmore")
		os.Exit(1)
	}
	os.Exit(0)
}

func fakeGlab(t *testing.T, mode string) *GlabTransport {
	t.Helper()
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	return &GlabTransport{
		Host: "gitlab.example.com",
		Bin:  exe,
		Args: []string{"-test.run=^TestHelperProcess$", "--"},
		Env:  []string{"GLTC_FAKE_GLAB=" + mode},
	}
}

func TestGlabTransport(t *testing.T) {
	data, err := fakeGlab(t, "ok").GraphQL(context.Background(), "query { x }", map[string]any{"x": "y"})
	if err != nil {
		t.Fatal(err)
	}
	if string(data) != `{"echo":"query { x }","var":"y"}` {
		t.Errorf("data = %s", data)
	}
	var ge *GraphQLError
	if _, err := fakeGlab(t, "gqlerror").GraphQL(context.Background(), "q", nil); !errors.As(err, &ge) || ge.Messages[0] != "nope" {
		t.Errorf("err = %v", err)
	}
	_, err = fakeGlab(t, "auth").GraphQL(context.Background(), "q", nil)
	if err == nil || !strings.Contains(err.Error(), "401 Unauthorized") || strings.Contains(err.Error(), "more") {
		t.Errorf("err = %v", err)
	}
	missing := &GlabTransport{Host: "h", Bin: "gl-token-creator-no-such-glab"}
	if _, err := missing.GraphQL(context.Background(), "q", nil); err == nil || !strings.Contains(err.Error(), "GITLAB_TOKEN") {
		t.Errorf("err = %v", err)
	}
}
