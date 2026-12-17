# Contributing

Thanks for helping. This file is the short version; `AGENTS.md` has the full conventions and the
Definition of Done, and applies to human contributors too.

## Set up

```sh
mise install     # Go, task, golangci-lint, gitleaks, goreleaser (pinned in mise.toml)
task setup       # also turns on the commit hook (.githooks/pre-commit)
task             # format check, vet, lint, tests: what CI runs
```

Without mise: Go (see `go.mod`), [task](https://taskfile.dev), golangci-lint and gitleaks in the
versions from `mise.toml`.

## Definition of Done (short)

- `task` is green. New behaviour has tests; nothing talks to a real GitLab in tests.
- A change to the config template: `task update-golden`, and review the diff of
  `internal/config/testdata/`.
- A change that touches GitLab calls has run once against a real GitLab (read-only commands:
  `permissions`, `plan`). Say in the commit what ran.
- User-visible changes: README, `docs/`, `--help` texts and a bullet under `## Unreleased` in
  `CHANGELOG.md`.

## Commits

[Conventional Commits](https://www.conventionalcommits.org/en/v1.0.0/):
`<type>(<scope>): <description>`, imperative, lowercase, no period.

- Types: `feat`, `fix`, `docs`, `test`, `refactor`, `perf`, `build`, `ci`, `chore`.
- Scopes (optional): `cli`, `config`, `omarig`, `gitlab`, `docs`, `tests`, `build`, `ci`.
- Breaking changes: `!` and a `BREAKING CHANGE:` footer saying what users have to do.
- The body says why and ends with a `Tested:` section: what ran, where, the result.
- No AI attribution trailers. Commits use a GitHub noreply e-mail address (the hook checks it).

## Releases

Move `## Unreleased` in `CHANGELOG.md` to the new version, then tag `vX.Y.Z` and push the tag.
The release workflow builds the archives into a draft release; check it and publish it.
