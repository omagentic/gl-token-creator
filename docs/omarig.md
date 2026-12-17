# Tokens for omarig teams

[omarig](https://github.com/omagentic/omarig) runs a team of coding agents in a VM. The agents
use one GitLab token for git over HTTPS and for `glab`: they clone and push, open merge requests,
comment on them, and read issues and CI results. You hand the token to the VM with
`omarig forge-login gitlab <host>` (or `omarig git-setup gitlab`).

## The flow

```sh
# once per team
gl-token-creator init --omarig-rigs ~/teams/alpha/rigs.yaml -o ~/teams/alpha-token.yaml

# check, create, hand over
gl-token-creator plan -c ~/teams/alpha-token.yaml
gl-token-creator create -c ~/teams/alpha-token.yaml | omarig forge-login gitlab gitlab.example.com

# the team got a new repo in rigs.yaml, or needs one more permission
gl-token-creator create --replace -c ~/teams/alpha-token.yaml | omarig forge-login gitlab gitlab.example.com
```

`create` writes nothing but the token to stdout. `forge-login` reads it from stdin; its prompt
still shows up in the terminal. `--replace` revokes the previous token only after the new one
exists, so the team never sits without one.

## Whose token is it?

The token belongs to the account you are logged in with in glab, so the agents act as that
account. omarig's [agent identity guide](https://github.com/omagentic/omarig/blob/main/docs/agent-identity.md)
discusses the alternatives. One of them is a separate machine account: log in as that account
in glab (`glab auth login --hostname <host>`) before you run `create`, and the token belongs to it.

Whichever account it is, protect the default branch so that merges need a human.

## The default permissions

`init` fills in the following list. It covers what an agent team needs to develop on a project,
and nothing on speculation.

| Permission | Why |
|---|---|
| `read_project` | glab and git tooling look the project up first |
| `read_namespace` | resolve the project's group |
| `read_code` | browse files through the API |
| `download_code` | `git clone`, `fetch`, `pull` over HTTPS |
| `push_code` | `git push` of commits and branches |
| `read_repository` | trees, refs, compares |
| `read_commit` | commits and their diffs |
| `read_branch` | list branches |
| `read_merge_request` | read MRs, their diffs and discussions |
| `create_merge_request` | open MRs |
| `update_merge_request` | edit MRs (title, description, draft state) |
| `read_work_item` | read issues |
| `create_work_item` | open issues, comment on issues and MRs |
| `update_work_item` | edit issues |
| `read_label` | labels on issues and MRs |
| `read_pipeline` | the CI status of a branch or MR |
| `read_job` | CI job logs, to fix a failing pipeline |
| `read_user` (user) | `GET /user`: glab checks the login with it |

The following are left out on purpose. The template shows them as comments, so adding one is a
deliberate choice:

| Permission | Why not |
|---|---|
| `approve_merge_request`, `merge_merge_request` | reviewing and merging stay with a human |
| `create_pipeline`, `run_job` | pipelines can reach deployment secrets |
| `create_wiki`, `create_release` | not part of day-to-day development |
| every `delete_*`, settings, members, variables, protected branches, tokens | an agent team has no business there |

omarig's own setup guide asks for a smaller set by hand: Code Download/Push, Merge Request
Create/Read/Update, Project Read and User Read. The list above adds what helps agents work on
their own, namely issues, comments and CI results. Taking it back to the minimum is a matter of
deleting lines.
