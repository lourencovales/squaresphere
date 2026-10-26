# Brief: webmail v1.2 tickets 01 and 02 (phase A)

Phase A of the [v1.2 plan](plan.md). Two tickets, deliberately chosen because they cannot
collide: ticket `01` owns the templates, the stylesheet and one new script; ticket `02` owns
two tests in `internal/server/assets_test.go` and reads `static/app.css` + `DESIGN.md`.

## Decisions already taken (grill, 2026-10-26)

1. **Shell**: Compose stays visible; a mobile-only `<details>` menu holds Settings, Filters,
   Contacts, Calendar, Help, identity and Sign out. The desktop `<nav>` is untouched — two
   navs, the mobile one hidden at ≥ `48rem`, with distinct `aria-label`s ("Mail actions" for
   the desktop landmark, "Mail menu" for the disclosure).
2. **Folders**: on narrow screens the pane becomes a horizontally scrollable chip strip above
   the list; the selected chip carries `aria-current` and `--selected`. A new
   `static/nav.js` scrolls the selected chip into view on load.
3. **Search**: one `subject` field, the other five fields plus Unread/Flagged inside a
   `<details>` "Filters" disclosure. No server change — the existing `subject=` parameter.
   The disclosure is rendered `<details open>` (so desktop is unchanged) and `nav.js` closes
   it below `48rem`; with JS disabled a phone gets the open form, which is the intended
   degradation.
4. **List**: one `<table>`, restyled by CSS into two-line blocks below `48rem`. The `Size` and
   `Flags` columns are dropped everywhere. Unread = weight 600 on the subject plus a small
   `--accent` dot; message links are no longer bold. Dates use tabular figures. The row is
   extracted into a single `{{define "message-row"}}` partial used by `message-list-body`,
   `search.html` and `realtime.html`.
5. **Buttons**: `.btn-primary` (accent fill, `--accent-contrast` ink) and `.btn-danger`
   (danger ink, transparent fill) are introduced here; Compose takes `.btn-primary`.
6. **Opening a message** uses htmx's declarative scroll modifier so the opened message comes
   into view instead of appearing below the list.
7. **One breakpoint**: `48rem` remains the only width query.

## Constraints that tests depend on

- `search_internal_test.go:78` asserts `class="message-row unread"` — keep both classes.
- `assets_test.go:122` asserts `[data-message-row]` appears in the stylesheet — keep a rule
  using that selector.
- `messages_internal_test.go:120` / `search_internal_test.go:72` assert the presence of
  `<table class="message-table">` and `class="message-table search-table"` — keep both.
- `assets_test.go` also asserts `@media (max-width: 48rem)`, `:root`,
  `@media (prefers-color-scheme: dark)`, `--bg:`, `:focus-visible` and
  `grid-template-columns` exist.
- Ticket `01` must **not** edit `internal/server/assets_test.go` (ticket `02` owns it). If an
  existing assertion breaks, stop and report instead of editing it.

## Parallel-work rules

- One worktree per ticket, one writer each: `/home/claude/webmail-t1`, `/home/claude/webmail-t8`.
- Append new `static/app.css` rules under a banner comment at the end of the file
  (`/* == mobile shell == */`); ticket `01` is the only CSS editor in this phase, so folding
  them into the existing sections afterwards is fine too — say which you did.
- Gates for both: `gofmt -l .`, `CGO_ENABLED=0 go build ./...`, `go vet ./...`,
  `go test ./...` (needs Postgres on `127.0.0.1:55432` and `/home/claude/webmail-dev/dev.env`;
  start the cluster with the command in `docs/dev-environment.md` if it is not running).
- Independent review follows each ticket; findings go back to the same worker.
