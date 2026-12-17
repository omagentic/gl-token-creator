# Changelog

All notable changes to gl-token-creator are listed here. The format follows
[Keep a Changelog 1.1.0](https://keepachangelog.com/en/1.1.0/), and versions follow
[Semantic Versioning](https://semver.org/).

## Unreleased

### Added

- `init` writes a commented config template with a default permission set for day-to-day
  development; `--omarig` / `--omarig-rigs PATH` references an omarig team's `rigs.yaml`
  instead of listing projects.
- `permissions` lists the fine-grained permissions a GitLab instance offers, filtered by name,
  category or where they apply.
- `plan` checks a config against GitLab (projects, groups, permission names and where they
  apply) and shows the token it would create.
- `create` creates the fine-grained personal access token and prints it to stdout or a file
  (mode 0600); `--replace` revokes older active tokens with the same name afterwards.
- GitLab is reached through glab's stored login or, with `GITLAB_TOKEN`, directly over HTTPS.
