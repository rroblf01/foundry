# Browser accessibility smoke tests

This directory contains the Playwright + axe smoke suite for the admin and the
public server-rendered CRUD. It is a separate Node tool, not a Go module
dependency.

## What it covers

- Dashboard landmarks and the first-focusable skip link.
- Add, change, changelist, object history and delete-confirmation pages.
- Search, typed filters, row selection and bulk-action confirmation.
- axe rules tagged `wcag2a`, `wcag2aa`, `wcag21a` and `wcag21aa`.
- Public CRUD list, search, add/validation, detail, edit and delete confirmation
  under `/posts/` (templates, CSRF token and generated forms widgets).
- Critical and serious axe findings fail the run; moderate and minor findings
  are reported by axe but do not fail.

## Run locally

Start a project with the admin history table installed:

```sh
cd examples/blog
go run . migrate
go run . installadmin
go run . createsuperuser --username admin --email admin@example.com --password admin
go run . runserver 127.0.0.1:8000
```

In another terminal:

```sh
cd tools/a11y
npm ci
npx playwright install --with-deps chromium
A11Y_BASE_URL=http://127.0.0.1:8000 npm test
```

The HTML report is written to `tools/a11y/playwright-report/`.

## CI

The `a11y` job in `.github/workflows/ci.yml` starts the blog example on SQLite,
installs Chromium and runs this suite. On failure it uploads the Playwright
report and traces.
