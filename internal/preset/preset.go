// Package preset holds the default permission set that gl-token-creator puts
// into a new config: what a developer (human or agent) needs to work on a
// project day to day, and nothing beyond that.
package preset

// Permission is one fine-grained permission with the reason it is (or is not)
// part of the preset. The reason ends up as a comment in generated configs.
type Permission struct {
	Name string
	Why  string
}

// Resource lists the project/group permissions of the development preset.
var Resource = []Permission{
	{"read_project", "look the project up (glab and git tooling do this first)"},
	{"read_namespace", "resolve the project's group/namespace"},
	{"read_code", "browse files and blobs through the API"},
	{"download_code", "git clone, fetch and pull over HTTPS"},
	{"push_code", "git push of new commits and branches"},
	{"read_repository", "read the repository tree, refs and compares"},
	{"read_commit", "read commits and their diffs"},
	{"read_branch", "list branches"},
	{"read_merge_request", "read merge requests, their diffs and discussions"},
	{"create_merge_request", "open merge requests"},
	{"update_merge_request", "edit merge requests (title, description, draft state)"},
	{"read_work_item", "read issues"},
	{"create_work_item", "open issues and write comments (notes) on issues and merge requests"},
	{"update_work_item", "edit issues"},
	{"read_label", "read labels of issues and merge requests"},
	{"read_pipeline", "see the CI status of a branch or merge request"},
	{"read_job", "read CI job logs to fix a failing pipeline"},
}

// User lists the user-level permissions of the development preset.
var User = []Permission{
	{"read_user", "read the token owner's own account (GET /user; glab checks it after login)"},
}

// Excluded lists permissions an agent might seem to need but that stay with a
// human on purpose. Generated configs show them as comments, so a user who
// wants one adds it knowingly.
var Excluded = []Permission{
	{"approve_merge_request", "reviews stay with a human"},
	{"merge_merge_request", "merging stays with a human"},
	{"create_pipeline", "running pipelines can reach deployment secrets"},
	{"run_job", "running jobs can reach deployment secrets"},
	{"create_wiki", "only if the team maintains the wiki"},
	{"create_release", "releasing stays with a human"},
}

// ResourceNames returns the names of Resource.
func ResourceNames() []string { return names(Resource) }

// UserNames returns the names of User.
func UserNames() []string { return names(User) }

func names(ps []Permission) []string {
	out := make([]string, len(ps))
	for i, p := range ps {
		out[i] = p.Name
	}
	return out
}
