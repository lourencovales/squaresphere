# 03: Snippet column — a preview line on every row

**Status:** resolved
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

## Comments

- Implemented in-session by the `worker` subagent, tdd. Not committed — the working
  tree is left dirty for review.
- **Schema.** `migrations/postgres/0009_snippet.sql` and
  `migrations/sqlite/0010_snippet.sql` add one nullable `TEXT` column,
  `envelope_cache.snippet` (the SQLite set is offset by one because of its 0008 FTS
  index; `migrations/schema_test.go`'s rename map and golden set are extended on
  purpose). `internal/store/migrate.go` needs no change: it already applies whatever
  is embedded. `Upsert`/`UpsertBatch` deliberately do **not** name the column, so a
  resync preserves a backfilled preview instead of blanking it; that contract is
  pinned by a conformance case.
- **Read path.** `cache.Envelope.Snippet` + `cache.EnvelopeStore.SetSnippet`, wired
  through both backends (`internal/cache/envelopes.go`, `internal/cache/search.go`,
  `internal/storage/sqlite/cache.go`). Every list/search projection selects it and
  scans it through a nullable (`*string` / `sql.NullString`), so a row with no body
  seen reads back as the empty string. `mailMessages` copies it onto the new
  `MailMessage.Snippet`, so list rows and search rows (same `message-rows` partial)
  share it.
- **Write path.** New `internal/server/snippet.go`: `snippetFromMessage` (plain part
  preferred, else the text of the HTML part), `snippetText` (whitespace runs
  collapsed, quote tail dropped, capped at 200 runes — rune-counted, so multi-byte
  bodies are not cut mid-character) and `unquoted`. `messageViewPolicy` calls
  `storeSnippet` after `applyMessage`, so only an open the user actually made writes
  a preview: no new IMAP fetch exists. A write error is logged and never fails the
  view; with no store wired (`WithSnippetStore` unset) nothing is written.
  `cmd/webmail/main.go` wires `backend.Envelopes`.
- **`unquoted`.** A byte-for-byte port of parcel's `Desk.zig` rule (first `" wrote:"`,
  200-byte lookback, nearest `"On "` that starts a word and has a digit between it
  and the `" wrote:"`, everything before it kept; an all-quote snippet stays whole).
  Table test uses parcel's own four cases plus a lookback-bound pair.
- **Render.** `.message-subject` cell gains `{{if .Snippet}}<span
  class="message-snippet">` *after* the link, so the preview is not a second
  affordance. CSS: `margin-left: var(--space-3)` (0.75rem), `color:
  var(--text-muted)`, `font-weight: 400` — a margin rather than a literal space, and
  the cell's existing `overflow: hidden` / `white-space: nowrap` / `text-overflow:
  ellipsis` makes subject+snippet ellipsize as one line.
- **Tests.** `internal/server/snippet_internal_test.go` (unquoted table, lookback
  bound, flatten/cap, write-back for plain/HTML/quoted bodies, no body → no write,
  write failure still renders); `messages_row_internal_test.go` (subject then snippet
  markup, subject-only row, snippet outside the link); `messages_row_css_test.go`
  (muted ink, 400 weight, 0.75rem margin, clamp kept); `cache_messages_internal_test.go`
  (`Snippet` reaches the model); `migrations/schema_test.go` golden set +
  nullable-column expectation; `internal/store/migrate_test.go` +
  `sqlite_migrate_test.go` (column exists, is nullable, a synced row reads NULL, both
  backends); conformance case `envelope_set_snippet_survives_upsert` (fresh row has
  none → write lands → `Search` carries it → a resync keeps it → writing for a missing
  row is not an error), run against Postgres and SQLite.
- **Decisions / deviations (flagged, not silent).**
  1. *HTML-only bodies are previewed with a small `x/net/html` text walker, not
     `html2text`.* `html2text.FromString` renders emphasis as markdown ("Plain *as*
     headings") and its `TextOnly` mode emits a stray period ("Plain as. headings"),
     both of which would show in the row. The walker (`htmlText`) writes each text
     node followed by a space, skips head/style/script/title, and leaves the
     collapsing to `snippetText`; ~20 lines, no new dependency.
  2. *`internal/storage/migratestore` gains a `snippet` column spec* (new
     `kindNullableText`) so a SQLite → Postgres store migration does not silently drop
     previews. Not named in the ticket, but it is the same column and the converter's
     job is to copy every column of every durable table.
  3. *Unquote happens before the 200-rune cap*, so a quote header just past the cut is
     still recognized; parcel applies `unquoted` at render time to an
     already-short snippet, and this ordering is the faithful equivalent.
  4. `docs/deployment.md` gains a "v1.9 adds a migration too" subsection beside the
     v1.5 one, because `TestMigrationSetIsTheV1GoldenSet`'s failure message requires
     the upgrade/downgrade story to be updated when the pinned set grows.

## Comments

- Implemented by a worker subagent (tdd, use-modern-go, worktree; applied
  onto main and committed by the supervisor as "v1.9 ticket 03: snippet column
  - schema, opportunistic backfill, unquoted, inline preview", 27 files,
  +828/−26). `snippet TEXT` nullable on `envelope_cache` both backends
  (postgres 0009, sqlite 0010 — the sqlite offset encoded in schema_test.go's
  rename map); `EnvelopeStore.SetSnippet` on both; backfill sits on the
  open/render-cache path only (message.go, after applyMessage — no new IMAP
  fetch); `unquoted` ported with parcel's own cases plus lookback-bound tests;
  upserts omit the column so a resync keeps previews (pinned by a conformance
  case). Render: muted snippet after the subject link, pair ellipsized.
- Worker decisions, all accepted: a ~20-line x/net/html text walker instead
  of html2text (whose markdown artifacts polluted previews); migratestore
  `kindNullableText` so SQLite→Postgres store migrations copy previews;
  unquote before the 200-rune cap; deployment doc migration note (required
  by the golden-set test).
- Independent review (reviewer subagent, fresh context): **APPROVED** — all
  seven criteria PASS with evidence; the four decisions endorsed. Gate run by
  the supervisor after review: build/vet/test green with the postgres DSN
  (0 failing packages). Two report-only notes: the idempotent per-open snippet
  UPDATE, and the full-body scan for " wrote:". Resolved.
