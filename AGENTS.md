# AGENTS.md

gl-token-creator is a cross-platform Go CLI (Linux, macOS, Windows) that creates GitLab
fine-grained personal access tokens from a YAML config. It is a general GitLab tool. omarig
support (`omarig_rigs`, `init --omarig`) is an extra feature, and the docs present it as one: in
the README and in `docs/config.md`, the general format comes first and omarig gets its own
section. It is GitLab-only on purpose. Don't add abstractions for other forges.

## Map

| Path | What |
|---|---|
| `cmd/gl-token-creator/` | `main`: version, signal handling, calls `internal/cli` |
| `internal/cli/` | cobra commands (`init`, `permissions`, `plan`, `create`, `version`); `App` holds all outside-world dependencies so tests swap them |
| `internal/config/` | Config schema, strict loading (unknown keys are errors), static validation, expiry, `Targets()`; the `init` template (`template.yaml.tmpl`, golden files in `testdata/`) |
| `internal/omarig/` | Reads an omarig `rigs.yaml` and maps repo URLs to GitLab project paths |
| `internal/preset/` | The default permission set with a reason per permission, plus the deliberately excluded ones |
| `internal/gitlab/` | `Transport` (glab exec or HTTPS with `GITLAB_TOKEN`) and the GraphQL operations |
| `internal/plan/` | Checks targets and permissions against GitLab's catalog and builds the granular scopes |
| `docs/config.md`, `docs/omarig.md` | User docs: the config reference, and the omarig flow and preset rationale |

## Commands

```sh
task             # fmt check, vet, golangci-lint, tests (what CI runs)
task test        # go test -race ./...
task update-golden
task cross-build # all six release targets into dist/
task build && ./gl-token-creator plan -c <config>   # real run, read-only
```

## GitLab facts this code relies on

These were checked against gitlab.com (GitLab 19.8). Re-check them when GitLab changes:

- Tokens are created with the GraphQL mutation `personalAccessTokenCreate(input: {name,
  description, expiresAt, granularScopes: [{access, permissions, resourceIds}]})`. The REST
  self-create endpoint for fine-grained tokens is documented as Self-Managed/Dedicated only, so
  don't switch to it.
- The query `accessTokenPermissions` is the catalog: each permission's name, category and
  boundaries (PROJECT/GROUP/USER/INSTANCE). Permission names are validated against it at
  runtime and never hard-coded, except in the preset.
- `currentUser.personalAccessTokens(search, state: ACTIVE)` lists tokens, and
  `personalAccessTokenRevoke(input: {id})` revokes one.
- `glab api graphql -H 'Content-Type: application/json' --input -` sends a raw `{query,
  variables}` body.

## Hard rules

- **The token secret goes to stdout or `--output-file` (0600, no silent overwrite) and nowhere
  else.** Error messages never include response bodies, because those can hold the token.
- **The token gets nothing the config doesn't list.** No implicit permissions, no
  `ALL_MEMBERSHIPS`.
- **`--replace` revokes only after the new token exists**, and only active tokens with exactly the
  config's name.
- **No secrets and no personal data in the repo.** Use placeholders (`example.com`,
  `my-group/my-project`). Commits carry a GitHub noreply address. The commit hook and CI run
  gitleaks.
- **Tests never talk to a real GitLab.** Use the fake transports in the tests, and the
  helper-process fake glab (`TestHelperProcess`), which works on every OS.
- **Pin versions:** tools in `mise.toml`, actions by SHA.

## Conventions

- Everything in the repo is in English: docs, CLI output, comments and commit messages.
- Write status and progress to stderr. Data goes to stdout: the token, the `permissions` table, and
  `init -o -`.
- Keep dependencies to cobra and yaml.v3. Add another only with a reason in the commit.
- Use `filepath` for paths and treat Windows as a first-class OS. CI runs the tests on ubuntu,
  macos and windows.
- Commits follow Conventional Commits. The body ends with a `Tested:` section. Don't add AI
  attribution trailers. Details are in `CONTRIBUTING.md`.
- A user-visible change updates the README, `docs/`, the `--help` texts and `CHANGELOG.md`
  (`## Unreleased`) in the same commit.
- New features are proposed to the maintainer first. Bugs and doc fixes are fixed directly.
- Plans and drafts stay out of the repo.
