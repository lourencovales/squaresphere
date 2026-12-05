# webmail-v1.7.1

Closed 2026-11-04: the mailbox now writes page URLs and history entries, and a message document renders the
whole mail shell, so Back and Forward land on the surface the user left.
Full ticket body and the navigation audit are in git history under `.scratch/webmail-v1.7.1/`.

## Decisions

Dates are the phase's recorded dates; where a decision carries none of its own, the date is
the phase close recorded in `CHANGELOG.md`.

- 2026-11-04 — A URL the app writes must be one the server answers as a page, never a fragment route.
- 2026-11-04 — Navigation that takes the user somewhere new pushes a history entry, a refinement of the
  current surface replaces it, and a mutation touches neither.
- 2026-11-04 — A history restore is answered with a whole page, so a non-htmx message render builds the shell
  while the htmx fragment path stays byte-for-byte unchanged.
- 2026-11-04 — Deferred and recorded by the audit: pane surfaces (compose, settings, filters, contacts,
  calendar, help) keep no history entry and their whole-page renders stay shell-less; the service-worker
  offline banner is lost after a body swap; `nav.js` does not re-run after a restore.

## Superseded

`hx-push-url="true"` pointing at a fragment route, the pager's fragment `href`, and the bare `<article>`
message document.

## Tickets

One line per ticket, taken from its own title, `Status:` and `Type:`. Full ticket bodies, the phase's spec/map/plan and its review notes are in git history under `.scratch/webmail-v1.7.1/`.

### 01-history-urls

**Status:** resolved · **Type:** task — Folder selection, the pager and the quick filter now write full page URLs, pushing an entry for navigation and replacing it for a refinement, so a reload or a Back lands on the surface the user left.

### 02-message-full-page

**Status:** resolved · **Type:** task — A non-htmx message render answers with the mail shell and the message inside `#mail-pane`, while the htmx path still returns the bare fragment.
