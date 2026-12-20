# Security policy

## Supported versions

Security fixes are provided for the latest release of the current major
version (`v3.x`). Older major versions may receive critical fixes at the
maintainers' discretion; upgrade guides are published for every major release.

## Reporting a vulnerability

Do **not** open a public issue, discussion or pull request for a suspected
vulnerability.

Report it privately through GitHub Security Advisories:

<https://github.com/rroblf01/foundry/security/advisories/new>

Please include:

- The affected package, version and commit if known.
- A minimal reproduction or proof of concept.
- The impact you expect (for example authentication bypass, CSRF, SQL
  injection, path traversal, XSS or denial of service).
- Any suggested mitigation.

You should receive an acknowledgement within 3 business days and a status
update within 10 business days. We aim to publish a coordinated advisory and a
fixed release within 90 days of confirmation, faster for actively exploited
issues. Credit is given in the advisory unless you prefer to remain anonymous.

## Scope

In scope: all packages in this module (`orm`, `migrations`, `web`, `forms`,
`templates`, `contrib/auth`, `contrib/admin`, `api`, `channels`, `cache`,
`sessions`, `csrf`, `files`, `i18n`, `search`, `jobs`, database backends and
middleware).

Out of scope: vulnerabilities in third-party services or infrastructure
configured by applications, missing hardening that is explicitly documented as
a deployment responsibility, and issues that require an already-compromised
process or database.

## Security practices

- The module has no external dependencies (`go.mod` has no `require` lines),
  which keeps the supply chain small.
- CI runs the race detector, SQLite/PostgreSQL/PostGIS/MySQL integration tests,
  fuzzers and security-focused regression tests.
- `docs/security_review.md` records the current self-review and residual
  risks; an independent external review is still recommended before
  high-assurance deployments.
- Never include secrets or personal data in public reports. Use synthetic test
  data in reproductions.
