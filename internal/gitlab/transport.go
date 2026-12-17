// Package gitlab talks to GitLab's GraphQL API: through the glab CLI (using
// the account glab is logged in with) or directly over HTTPS with a token.
package gitlab

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os/exec"
	"strings"
	"time"
)

// Transport sends one GraphQL request and returns the response's data field.
// A response with GraphQL errors is returned as an error.
type Transport interface {
	GraphQL(ctx context.Context, query string, vars map[string]any) (json.RawMessage, error)
}

type request struct {
	Query     string         `json:"query"`
	Variables map[string]any `json:"variables,omitempty"`
}

type response struct {
	Data   json.RawMessage `json:"data"`
	Errors []struct {
		Message string `json:"message"`
	} `json:"errors"`
}

// GraphQLError is the errors list of a GraphQL response.
type GraphQLError struct{ Messages []string }

func (e *GraphQLError) Error() string {
	return "GitLab: " + strings.Join(e.Messages, "; ")
}

// decode turns a response body into its data, or an error. The body itself
// never ends up in an error: it may hold a token.
func decode(body []byte) (json.RawMessage, error) {
	var r response
	if err := json.Unmarshal(body, &r); err != nil {
		return nil, errors.New("GitLab sent an answer that is not GraphQL JSON")
	}
	if len(r.Errors) > 0 {
		e := &GraphQLError{}
		for _, m := range r.Errors {
			e.Messages = append(e.Messages, m.Message)
		}
		return nil, e
	}
	if len(r.Data) == 0 || string(r.Data) == "null" {
		return nil, errors.New("GitLab sent an answer without data")
	}
	return r.Data, nil
}

// GlabTransport runs `glab api graphql` for each request, so glab's stored
// login (OAuth or token) is used and glab refreshes it as needed.
type GlabTransport struct {
	Host string
	// Bin is the glab executable; "glab" (looked up in PATH) if empty.
	Bin string
	// Args are put before glab's own arguments. Tests use it to run a fake
	// glab through the test binary.
	Args []string
	// Env is added to the environment of glab.
	Env []string
}

// GraphQL implements Transport.
func (t *GlabTransport) GraphQL(ctx context.Context, query string, vars map[string]any) (json.RawMessage, error) {
	body, err := json.Marshal(request{query, vars})
	if err != nil {
		return nil, err
	}
	bin := t.Bin
	if bin == "" {
		bin = "glab"
	}
	path, err := exec.LookPath(bin)
	if err != nil {
		return nil, fmt.Errorf("glab not found (%w): install glab and run `glab auth login --hostname %s`, or set GITLAB_TOKEN", err, t.Host)
	}
	args := append(append([]string{}, t.Args...),
		"api", "graphql", "--hostname", t.Host,
		"-H", "Content-Type: application/json", "--input", "-")
	cmd := exec.CommandContext(ctx, path, args...)
	cmd.Stdin = bytes.NewReader(body)
	cmd.Env = append(cmd.Environ(), t.Env...)
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	runErr := cmd.Run()
	// glab prints the response body on stdout even when it exits non-zero
	// for GraphQL errors, so the body is the better error source.
	if stdout.Len() > 0 {
		data, err := decode(stdout.Bytes())
		if err == nil || runErr != nil {
			return data, err
		}
	}
	if runErr != nil {
		msg := strings.TrimSpace(stderr.String())
		if msg == "" {
			msg = runErr.Error()
		}
		return nil, fmt.Errorf("glab api graphql on %s failed: %s (is `glab auth status --hostname %s` fine?)", t.Host, firstLine(msg), t.Host)
	}
	return nil, errors.New("glab returned no answer")
}

func firstLine(s string) string {
	line, _, _ := strings.Cut(s, "\n")
	return line
}

// HTTPTransport posts to https://<host>/api/graphql with a token, for
// machines without glab and for CI.
type HTTPTransport struct {
	// BaseURL is the instance's URL, e.g. https://gitlab.com.
	BaseURL string
	Token   string
	Client  *http.Client
}

// GraphQL implements Transport.
func (t *HTTPTransport) GraphQL(ctx context.Context, query string, vars map[string]any) (json.RawMessage, error) {
	body, err := json.Marshal(request{query, vars})
	if err != nil {
		return nil, err
	}
	url := strings.TrimSuffix(t.BaseURL, "/") + "/api/graphql"
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+t.Token)
	req.Header.Set("User-Agent", "gl-token-creator")
	client := t.Client
	if client == nil {
		client = &http.Client{Timeout: 60 * time.Second}
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("GitLab request failed: %w", err)
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, 32<<20))
	if err != nil {
		return nil, fmt.Errorf("read GitLab answer: %w", err)
	}
	if resp.StatusCode == http.StatusUnauthorized {
		return nil, fmt.Errorf("GitLab refused the token (401): check GITLAB_TOKEN for %s", t.BaseURL)
	}
	out, err := decode(data)
	if resp.StatusCode == http.StatusOK {
		return out, err
	}
	var ge *GraphQLError
	if errors.As(err, &ge) {
		return nil, err
	}
	return nil, fmt.Errorf("GitLab answered %s", resp.Status)
}
