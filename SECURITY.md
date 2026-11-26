# Security policy

topo-impact reads cluster structure, so we treat anything that could expose cluster data,
Secret contents, or let another site drive the local server as a security issue.

## Reporting a vulnerability

Please report privately through GitHub: **Security → Report a vulnerability** on this
repository. Do not open a public issue for a vulnerability.

Include what you ran, what you expected, what happened, and the version
(`kubectl topo-impact version`). We aim to acknowledge reports within a week.

## Supported versions

Only the latest release receives fixes.

## Scope and design

The threat model, RBAC, Secret handling and network exposure are described in
[docs/security.md](docs/security.md). Every change is checked with govulncheck in CI.
