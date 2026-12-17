# Security policy

gl-token-creator handles GitLab access tokens: it creates them with your login and prints them.
A way for a token to end up anywhere else than where you asked (logs, error messages, files with
loose permissions), or for a token to get more rights than the config says, is a vulnerability.
Please report it privately and not in a public issue.

## Report a vulnerability

Use GitHub's private reporting: open the repository's **Security** tab and choose **Report a
vulnerability**. Only the maintainers see the report. Please do not open a public issue or pull
request for a vulnerability before it is fixed.

A useful report has:

- what happens and what should happen instead
- the exact steps, the config (with your project names replaced) and `gl-token-creator version`
- your OS, your GitLab version, and whether you use glab or `GITLAB_TOKEN`

gl-token-creator is maintained by a very small team. We read every report and answer as fast as we
can, but we promise no fixed response time.

## What counts

- the token's secret in stderr, an error message, a log or a file other than `--output-file`
- `--output-file` readable by other users (on Linux and macOS)
- a token with permissions, projects or groups the config does not list
- `--replace` revoking a token that does not have the config's name

Not a vulnerability of gl-token-creator: what GitLab lets a permission do, or how glab stores its
login.
