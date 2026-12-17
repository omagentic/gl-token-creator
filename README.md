# gl-token-creator

Create GitLab **fine-grained personal access tokens** from a YAML file instead of clicking
through the web UI.

You describe once which projects and groups a token may reach and what it may do there. Then
`gl-token-creator create` builds the token for the account you are logged in with. When a token
needs one more project or permission, you edit the file and create a fresh one. GitLab can't
change an existing token's permissions, so the old token is revoked instead.

- One YAML file per token: projects, groups, permissions, lifetime.
- Checked against your GitLab before anything is created: every project must exist, every
  permission must exist and apply where you use it, typos come with a suggestion.
- It uses your existing `glab` login (OAuth or token), or a token in `GITLAB_TOKEN`.
- The token goes to stdout only, so you can pipe it straight into the tool that needs it.
- It runs on Linux, macOS and Windows as a single binary.
- It also has [support for omarig](#omarig-support): it can read the repos from an omarig team's
  `rigs.yaml`.

Fine-grained tokens need **GitLab 19.2 or later**. That covers GitLab.com, Self-Managed and
Dedicated on every tier.

## Install

Download the archive for your platform from the
[releases](https://github.com/omagentic/gl-token-creator/releases), unpack it, and put
`gl-token-creator` (`gl-token-creator.exe` on Windows) on your `PATH`.

You can also build it with Go 1.25 or later:

```sh
go install github.com/omagentic/gl-token-creator/cmd/gl-token-creator@latest
```

Log in to your GitLab with [glab](https://gitlab.com/gitlab-org/cli) once:

```sh
glab auth login --hostname gitlab.com
```

## Quick start

```sh
gl-token-creator init                 # writes gl-token-creator.yaml
$EDITOR gl-token-creator.yaml         # your projects, groups and permissions
gl-token-creator plan                 # checks it against GitLab, changes nothing
gl-token-creator create > token.txt   # creates the token
```

A minimal config:

```yaml
version: 1
host: gitlab.example.com
token:
  name: ci-bot
  expires_in: 90d
projects:
  - path: my-group/my-project
groups:
  - path: my-group/libraries
permissions:
  - read_project
  - download_code
  - push_code
  - read_merge_request
  - create_merge_request
user_permissions:
  - read_user
```

`init` writes a commented template whose default permissions cover day-to-day development on a
project: clone and push, merge requests, issues, reading CI results. Anything beyond that you add
yourself. [docs/config.md](docs/config.md) describes every key.

To find permission names:

```sh
gl-token-creator permissions --search merge_request
gl-token-creator permissions --category repository --boundary project
```

## Commands

| Command | What it does |
|---|---|
| `init` | Writes a commented config template (`-o FILE`, `--host`, `--name`, `--expires-in`, `--force`) |
| `permissions` | Lists the fine-grained permissions your GitLab offers (`--search`, `--category`, `--boundary`, `--json`) |
| `plan` | Checks a config against GitLab and shows the token it would create; changes nothing |
| `create` | Creates the token and prints it to stdout (`--output-file F` writes it with mode 0600 instead) |
| `create --replace` | The same, then revokes your other active tokens with the same name |
| `version` | Prints the version |

`plan` and `create` read `gl-token-creator.yaml` unless you give `-c FILE`.

### Changing a token's permissions

GitLab can't change a token's permissions once it exists. Instead, edit the config and run:

```sh
gl-token-creator create --replace -c team.yaml
```

The new token is created first. Only then are your other active tokens with the same name
revoked, so whatever uses the token never sits without one.

### How it reaches GitLab

By default (`--transport auto`), gl-token-creator runs `glab api graphql` with glab's stored login
for the config's host. If `GITLAB_TOKEN` is set, it posts to `https://<host>/api/graphql` with
that token instead, which suits CI or machines without glab. Use `--transport glab` or
`--transport http` to force one of the two.

The token is created for the account that is logged in. To create one for a machine account, log
in as that account.

## omarig support

[omarig](https://github.com/omagentic/omarig) runs teams of coding agents in a VM. Inside the
VM, the agents reach GitLab with a token you hand over with `omarig forge-login gitlab`.
gl-token-creator can build that token from the team's `rigs.yaml`, so you don't list the repos a
second time:

```sh
gl-token-creator init --omarig-rigs ~/teams/alpha/rigs.yaml -o alpha-token.yaml
gl-token-creator plan -c alpha-token.yaml
gl-token-creator create -c alpha-token.yaml | omarig forge-login gitlab gitlab.example.com
```

`init --omarig` asks for the path of the `rigs.yaml` if you leave out `--omarig-rigs`. The
config then holds `omarig_rigs: <path>` instead of a `projects` list. Every repo in the
`rigs.yaml` that lives on the config's host becomes a project of the token. Repos on other hosts
and repos without a `url` are skipped, with a note.

When the team gets a new repo, add it to the `rigs.yaml` and run
`create --replace` again.

The default permissions are the ones omarig recommends for agents. They don't include approving
or merging merge requests, running pipelines, or any setting. See
[docs/omarig.md](docs/omarig.md) for the reasoning behind each permission.

## Development

See [CONTRIBUTING.md](CONTRIBUTING.md). In short: `mise install`, `task setup`, `task`.

## License

[MIT](LICENSE)
