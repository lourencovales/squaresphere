# 03: Snippet column — a preview line on every row

**Status:** open
**Type:** task
**Blocked by:** 02

Parcel's biggest per-row win: `"Subject  snippet"` as one inline flow — subject
in `text`, snippet in `text-muted`, ~0.75rem of air between, snippet
ellipsizing last (parcel-analysis §1.2.7, §7.1; source `Desk.zig`
`bindLine`). The envelope cache (`envelope_cache`, sqlite + postgres) has no
body text, so this is a schema + sync + render ticket.

## Design

- **Schema:** add a nullable `snippet TEXT` column to `envelope_cache` in both
  `migrations/sqlite/` and `migrations/postgres/` (next number); nullable so
  existing rows are simply "no snippet yet".
- **Populate opportunistically:** when the sync/cache layer already fetches a
  message's body (message opens are cached in `message_render` — reuse that
  path), write a plain-text snippet back to `envelope_cache`. Do not add new
  IMAP fetches for pages the user never opened; rows without a snippet render
  subject only. Trim to ≤200 runes, collapse whitespace.
- **Quote stripping:** parcel's `unquoted` logic drops the "On … wrote:"
  preamble from the tail of a snippet (parcel `Desk.zig` `unquoted`). Port the
  same behaviour, tested.
- **Render:** the row's subject cell becomes `subject + "  " + snippet`
  (two spaces) — subject span in `text`, snippet span in `text-muted`, both
  ellipsized as one line (ticket 02's grid cell).

## Acceptance

- Migrations for both backends add the column; `internal/store/migrate.go`
  wiring matches the existing migration pattern.
- A snippet written when a message body is already fetched; observable via the
  list-render seam (row template receives and renders `Snippet`).
- `MailMessage.Snippet` + template rendering: subject+snippet inline, muted
  snippet, subject-only when empty.
- `unquoted` port tested at a pure-function seam (table test with parcel's
  own cases: plain snippet, "On … wrote:" tail, all-quote snippet).
- Existing envelope-cache, sync and message-list tests pass; new migration
  round-trip tests for both backends (sqlite in-memory; postgres per the
  repo's existing pattern — follow `docs/dev-environment.md` if it can't run
  here and record that).
- Build/vet/test green.

## Files likely touched

`migrations/{sqlite,postgres}/00XX_*.sql`, `internal/store/migrate.go`,
`internal/server/cache_messages*.go`, `internal/server/messages.go`,
`templates/partials/message-list.html`, tests alongside each.
