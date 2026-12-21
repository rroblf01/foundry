# Browser accessibility smoke test

Structural accessibility is covered by `contrib/admin/accessibility_test.go`.
The automated browser smoke suite lives in `tools/a11y` and runs in CI with
Playwright + axe; it is a separate Node tool and does not add Go dependencies.
The automated suite covers the admin and the public server-rendered CRUD in
the blog example (`/posts/`), including validation errors, search, edit/delete
flows and CSRF token rendering. This document is the manual release gate for
the checks that automation cannot cover, such as real screen readers, 200%
zoom and multiple browsers.

## Setup

1. Start the project with `serve` or `runserver`.
2. Create an admin user with `createsuperuser`.
3. Create at least one record with a long list, an inline, a history entry and
   a bulk action.

## Pages to check

- `/posts/` public CRUD list, add form (including validation errors), detail,
  edit, delete confirmation and search
- `/admin/` dashboard
- changelist with filters, search, pagination and actions
- add form
- change form with inlines and readonly fields
- delete confirmation
- object history
- bulk-action confirmation

## Keyboard

- Press `Tab` immediately after load: the **Skip to content** link must be the
  first focusable element.
- Activate the skip link with `Enter`; focus must move to the main landmark.
- Tab through search, filters, row checkboxes, action select and buttons.
- Every interactive element must show a visible focus ring.
- Forms must submit with `Enter` from text inputs and the action select.
- No focus traps outside intentional dialogs.

## Screen reader / semantics

- Page exposes one `main` landmark and a labelled header.
- Tables announce column headers (`scope="col"`).
- Search, action select and row checkboxes have accessible names.
- Form inputs have associated labels; errors are announced near the field.
- Success messages are exposed as a status region.

## Visual

- Test at 200% zoom and at a 400 px viewport.
- Check light and dark colour schemes (`prefers-color-scheme`).
- Ensure text and controls meet contrast requirements.
- Confirm no horizontal scrolling at 400 px except wide data tables.

## Optional automated scan

Run the browser's accessibility panel or the axe DevTools extension on every
page above. There must be no critical or serious findings. Record the browser
and version used in the release checklist.

## Relationship to automated tests

`TestAdminAccessibilityStructure` asserts the structural guarantees that can be
checked without a browser: skip link, `main` landmark, column scopes, ARIA
labels and form label associations. Any regression found manually should be
added to that test where possible.
