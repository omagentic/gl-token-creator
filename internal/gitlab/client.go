package gitlab

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
)

// Client offers the operations gl-token-creator needs.
type Client struct {
	T Transport
}

// Boundary is where a permission can apply.
type Boundary string

// The boundaries GitLab knows.
const (
	BoundaryProject  Boundary = "PROJECT"
	BoundaryGroup    Boundary = "GROUP"
	BoundaryUser     Boundary = "USER"
	BoundaryInstance Boundary = "INSTANCE"
)

// Permission is one entry of GitLab's fine-grained permission catalog.
type Permission struct {
	Name         string     `json:"name"`
	Action       string     `json:"action"`
	Resource     string     `json:"resource"`
	ResourceName string     `json:"resourceName"`
	Category     string     `json:"category"`
	Boundaries   []Boundary `json:"boundaries"`
	Description  string     `json:"description"`
}

// Allows reports whether the permission can apply at boundary b.
func (p Permission) Allows(b Boundary) bool {
	for _, x := range p.Boundaries {
		if x == b {
			return true
		}
	}
	return false
}

// Access is the access kind of a granular scope.
type Access string

// The access kinds used here.
const (
	AccessSelected Access = "SELECTED_MEMBERSHIPS"
	AccessUser     Access = "USER"
)

// GranularScope is one entry of a fine-grained token's scopes.
type GranularScope struct {
	Access      Access   `json:"access"`
	Permissions []string `json:"permissions"`
	ResourceIDs []string `json:"resourceIds,omitempty"`
}

// Token is an existing personal access token (never its secret).
type Token struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	Active    bool   `json:"active"`
	Granular  bool   `json:"granular"`
	ExpiresAt string `json:"expiresAt"`
	CreatedAt string `json:"createdAt"`
}

// NewToken is the token to create.
type NewToken struct {
	Name        string
	Description string
	ExpiresAt   string
	Scopes      []GranularScope
}

// CurrentUser returns the username of the account the transport acts as.
func (c *Client) CurrentUser(ctx context.Context) (string, error) {
	data, err := c.T.GraphQL(ctx, `query { currentUser { username } }`, nil)
	if err != nil {
		return "", err
	}
	var r struct {
		CurrentUser *struct{ Username string } `json:"currentUser"`
	}
	if err := json.Unmarshal(data, &r); err != nil {
		return "", err
	}
	if r.CurrentUser == nil {
		return "", errors.New("GitLab does not know who you are: log in with glab or set GITLAB_TOKEN")
	}
	return r.CurrentUser.Username, nil
}

// Permissions returns GitLab's catalog of fine-grained permissions, sorted by
// name.
func (c *Client) Permissions(ctx context.Context) ([]Permission, error) {
	data, err := c.T.GraphQL(ctx, `query { accessTokenPermissions { name action resource resourceName category boundaries description } }`, nil)
	if err != nil {
		var ge *GraphQLError
		if errors.As(err, &ge) && strings.Contains(ge.Error(), "accessTokenPermissions") {
			return nil, fmt.Errorf("%w (this GitLab has no fine-grained tokens; they need GitLab 19.2 or later)", err)
		}
		return nil, err
	}
	var r struct {
		Permissions []Permission `json:"accessTokenPermissions"`
	}
	if err := json.Unmarshal(data, &r); err != nil {
		return nil, err
	}
	sort.Slice(r.Permissions, func(i, j int) bool { return r.Permissions[i].Name < r.Permissions[j].Name })
	return r.Permissions, nil
}

// Resolve looks up the global IDs of projects and groups in one request.
// Paths GitLab does not show to the user are missing from the result.
func (c *Client) Resolve(ctx context.Context, projects, groups []string) (projectIDs, groupIDs map[string]string, err error) {
	projectIDs, groupIDs = map[string]string{}, map[string]string{}
	if len(projects)+len(groups) == 0 {
		return projectIDs, groupIDs, nil
	}
	var fields, params []string
	vars := map[string]any{}
	for i, p := range projects {
		fields = append(fields, fmt.Sprintf("p%d: project(fullPath: $p%d) { id fullPath }", i, i))
		params = append(params, fmt.Sprintf("$p%d: ID!", i))
		vars[fmt.Sprintf("p%d", i)] = p
	}
	for i, g := range groups {
		fields = append(fields, fmt.Sprintf("g%d: group(fullPath: $g%d) { id fullPath }", i, i))
		params = append(params, fmt.Sprintf("$g%d: ID!", i))
		vars[fmt.Sprintf("g%d", i)] = g
	}
	query := fmt.Sprintf("query(%s) { %s }", strings.Join(params, ", "), strings.Join(fields, " "))
	data, err := c.T.GraphQL(ctx, query, vars)
	if err != nil {
		return nil, nil, err
	}
	var r map[string]*struct {
		ID       string `json:"id"`
		FullPath string `json:"fullPath"`
	}
	if err := json.Unmarshal(data, &r); err != nil {
		return nil, nil, err
	}
	for i, p := range projects {
		if v := r[fmt.Sprintf("p%d", i)]; v != nil && v.ID != "" {
			projectIDs[p] = v.ID
		}
	}
	for i, g := range groups {
		if v := r[fmt.Sprintf("g%d", i)]; v != nil && v.ID != "" {
			groupIDs[g] = v.ID
		}
	}
	return projectIDs, groupIDs, nil
}

// Create creates a fine-grained personal access token for the current user
// and returns its secret.
func (c *Client) Create(ctx context.Context, t NewToken) (string, error) {
	input := map[string]any{
		"name":           t.Name,
		"expiresAt":      t.ExpiresAt,
		"granularScopes": t.Scopes,
	}
	if t.Description != "" {
		input["description"] = t.Description
	}
	data, err := c.T.GraphQL(ctx, `mutation($input: PersonalAccessTokenCreateInput!) {
  personalAccessTokenCreate(input: $input) { token errors }
}`, map[string]any{"input": input})
	if err != nil {
		return "", fmt.Errorf("create token: %w", err)
	}
	var r struct {
		Payload *struct {
			Token  string   `json:"token"`
			Errors []string `json:"errors"`
		} `json:"personalAccessTokenCreate"`
	}
	if err := json.Unmarshal(data, &r); err != nil {
		return "", errors.New("create token: unexpected answer from GitLab")
	}
	if r.Payload == nil {
		return "", errors.New("create token: GitLab sent no result")
	}
	if len(r.Payload.Errors) > 0 {
		return "", fmt.Errorf("create token: %s", strings.Join(r.Payload.Errors, "; "))
	}
	if r.Payload.Token == "" {
		return "", errors.New("create token: GitLab sent no token")
	}
	return r.Payload.Token, nil
}

// ActiveTokens returns the current user's active personal access tokens
// named exactly name.
func (c *Client) ActiveTokens(ctx context.Context, name string) ([]Token, error) {
	var out []Token
	after := ""
	for {
		vars := map[string]any{"search": name}
		if after != "" {
			vars["after"] = after
		}
		data, err := c.T.GraphQL(ctx, `query($search: String, $after: String) {
  currentUser { personalAccessTokens(search: $search, state: ACTIVE, first: 100, after: $after) {
    nodes { id name active granular expiresAt createdAt }
    pageInfo { hasNextPage endCursor }
  } }
}`, vars)
		if err != nil {
			return nil, fmt.Errorf("list tokens: %w", err)
		}
		var r struct {
			CurrentUser *struct {
				Tokens struct {
					Nodes    []Token
					PageInfo struct {
						HasNextPage bool
						EndCursor   string
					}
				} `json:"personalAccessTokens"`
			} `json:"currentUser"`
		}
		if err := json.Unmarshal(data, &r); err != nil {
			return nil, err
		}
		if r.CurrentUser == nil {
			return nil, errors.New("list tokens: GitLab does not know who you are")
		}
		for _, t := range r.CurrentUser.Tokens.Nodes {
			if t.Name == name && t.Active {
				out = append(out, t)
			}
		}
		if !r.CurrentUser.Tokens.PageInfo.HasNextPage || r.CurrentUser.Tokens.PageInfo.EndCursor == "" {
			return out, nil
		}
		after = r.CurrentUser.Tokens.PageInfo.EndCursor
	}
}

// Revoke revokes a personal access token by its global ID.
func (c *Client) Revoke(ctx context.Context, id string) error {
	data, err := c.T.GraphQL(ctx, `mutation($id: PersonalAccessTokenID!) {
  personalAccessTokenRevoke(input: {id: $id}) { errors }
}`, map[string]any{"id": id})
	if err != nil {
		return fmt.Errorf("revoke token %s: %w", id, err)
	}
	var r struct {
		Payload *struct {
			Errors []string `json:"errors"`
		} `json:"personalAccessTokenRevoke"`
	}
	if err := json.Unmarshal(data, &r); err != nil {
		return err
	}
	if r.Payload != nil && len(r.Payload.Errors) > 0 {
		return fmt.Errorf("revoke token %s: %s", id, strings.Join(r.Payload.Errors, "; "))
	}
	return nil
}
