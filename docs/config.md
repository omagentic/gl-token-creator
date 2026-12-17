# Configuration reference

A config file describes one GitLab fine-grained personal access token. `gl-token-creator init`
writes a commented template. `plan` checks a config, and `create` turns it into a token.

Unknown keys are errors, so a typo can't silently drop a permission.

## Example

```yaml
version: 1
host: gitlab.example.com

token:
  name: backend-team
  description: Access for the backend team's automation
  expires_in: 90d

projects:
  - path: acme/api
  - path: acme/docs
    permissions: [read_project, download_code]

groups:
  - path: acme/libraries

permissions:
  - read_project
  - download_code
  - push_code
  - read_merge_request
  - create_merge_request
  - update_merge_request

user_permissions:
  - read_user
```

## Keys

### `version` (required)

Always `1`.

### `host` (required)

The GitLab instance as a host name, optionally with a port, for example `gitlab.com` or
`gitlab.example.com:8443`. It has no scheme and no path.

The token belongs to the account you are logged in with there: `glab auth login --hostname <host>`,
or the token in `GITLAB_TOKEN`.

### `token` (required)

| Key | Meaning |
|---|---|
| `name` | The token's name in GitLab. `create --replace` revokes your other active tokens with this name. |
| `description` | Optional, at most 255 characters. |
| `expires_in` | Lifetime from today: days (`30d`), weeks (`4w`) or hours in steps of 24 (`720h`). Default `90d`, at most 365 days. |
| `expires_at` | A fixed expiry date instead (`2027-03-31`, UTC). Use either `expires_in` or `expires_at`, not both. |

### `projects`

A list of projects, each given by its full path (`group/subgroup/project`):

```yaml
projects:
  - path: acme/api
  - path: acme/web
    permissions: [read_project, download_code]   # optional, replaces the default list
```

### `groups`

A list of groups, by full path. A group includes the projects in it, also those added later:

```yaml
groups:
  - path: acme/libraries
```

### `permissions`

The default permission list for every project and group that has no `permissions` of its own.
It may only contain permissions that apply to projects or groups.

Permission names are GitLab's identifiers, such as `download_code` or `create_merge_request`.
`gl-token-creator permissions` lists them all, with where each applies.

### `user_permissions`

Permissions on the token owner's own account rather than on a project, for example `read_user`.
They may only contain permissions that apply to the user.

## How the token is built

1. Projects and groups are looked up on GitLab. A path that doesn't exist, or that your account
   can't see, is an error.
2. Every permission is checked against GitLab's catalog and against where it is used. An unknown
   name gets a suggestion, such as "did you mean push_code?".
3. Projects and groups with the same permission list share one *granular scope*
   (`SELECTED_MEMBERSHIPS`). `user_permissions` become a `USER` scope.
4. `plan` stops here and prints the result. `create` sends it to GitLab
   (`personalAccessTokenCreate`) and prints the token.

## omarig support

### `omarig_rigs`

The path of an [omarig](https://github.com/omagentic/omarig) team's `rigs.yaml`. A relative path
is resolved from the directory of the config file, and `~/` is your home directory.

```yaml
omarig_rigs: ../alpha-team/rigs.yaml
```

Every entry in the file's `repos` list whose `url` points to `host` becomes a project of the
token, with the default `permissions`. These URL forms are recognized: `git@host:group/project.git`,
`ssh://git@host[:port]/group/project.git` and `https://host/group/project.git`. Repos on other
hosts and repos without a `url` (local repos) are skipped, with a note on stderr.

`omarig_rigs` can be combined with `projects` and `groups`. A `projects` entry for a repo that is
already in the `rigs.yaml` replaces it, for example to give that project a different permission
list.

`gl-token-creator init --omarig` writes a config with `omarig_rigs` set. It asks for the path of
the `rigs.yaml`, or takes it from `--omarig-rigs PATH`. The token name defaults to
`omarig-<team directory>`. The default permissions and the reasons for them are in
[omarig.md](omarig.md).
