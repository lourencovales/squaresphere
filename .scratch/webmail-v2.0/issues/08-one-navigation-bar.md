# 08: One navigation bar, and the surface it replaces

**Status:** resolved
**Type:** task
**Lane:** 2.0 thesis — "One composition: every surface is a page."
**Blocked by:** 04, 05
**Supersedes in part:** the mailbox toolbar's job, which 08c and 08d then took
over (`08c-merge-mailbox-toolbar.md`, `08d-band-removed-control-row.md`).
**Scope doc:** `.scratch/recon/one-composition-scope.md` §7 row 08,
`.scratch/recon/bars-audit.md`. Recon artefacts are not committed.

## Problem, in the reader's terms

Navigation was the mailbox's own toolbar. Every surface that was not the mailbox
either drew no bar at all or reached one by swapping `#main` while the bar — drawn
outside `#main` — kept describing the page the reader had left. And the session
(identity and Sign out) lived on the mailbox toolbar's trailing edge, so every
other surface had no identity and no way to sign out.

## What landed — four commits

- **`b875a0d`** (`layout: authenticated surfaces keep their chrome when loaded by
  URL`). The chrome is the layout's: the app bar above `#main` and the status
  footer under it are drawn for the surfaces that render bare, and for no others.
  Each surface keeps its own layout — calendar full-bleed, search its bounded
  results column, account pages `.page` — instead of being re-nested inside the
  mailbox shell. Which surface gets which chrome is decided in one place,
  `internal/web/render.go`. Search's results pane loses its duplicate
  `id="mail-pane"`. The smoke mode-navigation check used to assert that reloading
  `/calendar` yielded **no** shell — the bug written down as an expectation — and
  now requires the chrome.
- **`1cc524d`** (`layout: one navigation bar; the mailbox keeps session
  controls`). Navigation is the layout's bar on every authenticated page, and a
  mode is always a page load: the mailbox toolbar's `#mail-pane` swaps are gone,
  because the bar outside `#main` cannot describe a pane that changed under it.
  Settings, Filters, Contacts, Calendar and Keyboard shortcuts leave
  `.mail-toolbar-actions` and the `.mail-menu` phone duplicate; "Back to mail" on
  five surfaces becomes a plain href. `mail.chrome-above` moves 201.1 → 240.6px
  at three desktop widths and 223.6 → 293.6px at 390: the bar's own height.
- **`c4d2d40`** (`header: one bar, session controls included`). The bar carries
  the five destinations **and** the session. `web.Shell` gains a `Session` filled
  by one `SessionSource` the server wires from the `AuthUser` `requireAuth`
  attaches. Sign out is a plain form post, not an `hx-post`: signing out replaces
  the document, and a swap would put the sign-in card in `#main` under a bar that
  is no longer that page's. Compose stays mailbox-local and stays in
  `templates/partials/mail.html`. Measured: at 390×844 the bar was **not** one
  row — modes 323.6 + gap 8 + session 90 = 421.6px against a 374px track, so the
  session wrapped to a 91.5px header. That was left visible rather than bought by
  shrinking the inset, and became ticket 08b.
- **`cedfafc`** (`layout: drop the Help destination and delete the /help
  surface`). `/help` rendered nothing a reader could not already reach — the
  `#keyboard-help` dialog is rendered unconditionally and opened by `?` and by the
  footer's `?` button — so the bar lists places, not documentation: Mail,
  Calendar, Contacts, Settings, Filters. `internal/server/help.go`,
  `templates/partials/help.html`, the mode, the HELP keymap group and the
  `/help`-only CSS are deleted; `help_internal_test.go` becomes
  `shortcuts_internal_test.go`; `TestTheHelpSurfaceIsGone` proves no template
  renders the mode, the keymap group or a `/help` link and the router mounts no
  such route. Smoke gains `HELP-DIALOG`, red against a build with the `?` binding
  removed ("pressing ? on /calendar did not open #keyboard-help").

## Acceptance, as checkable statements

- Every authenticated surface carries exactly one `header.app-bar`, on all three
  entry paths, wherever it was entered from.
- The bar carries the five destinations and the session, and marks exactly one
  `aria-current`.
- Compose is not a destination; it stays mailbox-local.
- `/help` is gone from the router, the bar and the footer's keymap, and the `?`
  dialog is the only rendering of `keyboardShortcuts`.
- There is no `hx-get` of a mode into a pane anywhere in `templates/`.
- The bar is one row at 390×844 and at 1440×900 — the phone half is 08b.

## Corrections to the record

- **The scope doc's row 08 is not what shipped, and should not be read as the
  spec.** It put the session controls into the bar and shrank the mailbox toolbar
  to "folder title + Search" in one ticket, and its acceptance required
  `checkSessionChrome` to be rewritten in that ticket. It took four commits across
  two days, and the mailbox's own row was then reworked twice more (08c merged it
  into a full-width band, which the operator rejected; 08d deleted the band and
  moved the controls into the list column). The bar as it stands is the layout's;
  the mailbox's control row is not a bar.
- **`cedfafc`'s `docs/compatibility.md` note is about the freeze, not the tree**:
  it records `GET /help` as a 2.0-line removal that landed in the v1.11 working
  tree ahead of that tag at operator direction. It did not: the commit is dated
  2026-12-02 and `v1.11` was tagged 2026-12-01 (`11371ea`), so the removal is
  after the tag. Read the row as a 2.0 removal and the v1.x freeze as intact.
- Geometry was deliberately not re-baselined at `b875a0d` ("whether the hour floor
  should be retuned is the operator's call") or `c4d2d40` ("the phone rule is
  still open"). `671ef36` re-baselined; see `geometry-rebaselines.md`.

## Deferred

- The phone's one-row bar: ticket 08b.
- The mailbox's own row: 08c then 08d.
- The hour-row floor retune after the bar cost `#main` 39px — not retuned, never
  filed.

## Files touched

`internal/web/render.go`, `templates/base.html`, `templates/partials/mail.html`,
`templates/partials/calendar.html`, `templates/partials/contacts.html`,
`templates/partials/settings.html`, `templates/partials/filters.html`,
`templates/partials/compose.html`, `templates/partials/help.html` (deleted),
`templates/partials/mode-bar.html`, `internal/server/help.go` (deleted),
`internal/server/shortcuts.go` (moved), `internal/server/routes.go`,
`static/app.css`, `DESIGN.md`, `docs/compatibility.md`, `CHANGELOG.md`,
`tools/browser-smoke/cmd/smoke/main.go`.
