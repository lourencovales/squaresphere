# Webmail v0.8 release notes

Eighth tagged release: **FTS5-backed SQLite search, a SQLite → Postgres
store-migration tool, OFD locking enabled in code, a re-derivable
removed-attendee `CANCEL`, and the calendar hour grid with drag/resize and
keyboard moves**. It closes the v0.7 debt list and the last substantial v0.5
calendar item. Postgres remains the **default**; for a Postgres deployment there
is **no schema change and no configuration change**.

Deployment is documented in [`docs/deployment.md`](deployment.md); the plan of
record is [`docs/BLUEPRINT.md`](BLUEPRINT.md). The v0.7 baseline is
[`docs/release-notes-v0.7.md`](release-notes-v0.7.md). The dual-backend decision
is [ADR-0015](adr/0015-sqlite-storage-backend.md); the invitation model is
[ADR-0013](adr/0013-imip-invitations.md).

## What shipped

### SQLite OFD locking is on by default

- `sqlite.Open` now calls OFD locking **before the first connection opens**, so a
  SQLite deployment takes OFD locks with no environment variable. This matters
  because a POSIX record lock belongs to the `(process, inode)` pair: an
  unrelated `os.File.Close()` anywhere in the process can silently strip
  SQLite's transaction locks, while an OFD lock belongs to the open file
  description and survives the close.
- `ErrOFDLockingUnavailable` (non-Linux, or a kernel/filesystem that rejects OFD
  locks) and `ErrOFDLockingTooLate` are logged and are **never fatal**; where OFD
  locks fall back to POSIX, the mode actually in effect is logged just after the
  connection opens.
- `MODERNC_SQLITE_OFD_LOCK` stays a real escape hatch: setting it takes
  precedence over the app's default, so `=0` switches OFD locks back off.

### A SQLite → Postgres store-migration tool

- **`cmd/webmail-migrate-store`** (over `internal/storage/migratestore`) copies a
  SQLite deployment's data into Postgres, the one supported direction. It copies
  every durable table (`users`, `sessions`, `identities`, `user_settings`,
  `calendar_prefs`, `mailbox_index`, `envelope_cache`) in FK order, one
  transaction per table, through the same `storage.Open` seam.
- It **preserves `users.id` and `identities.id`** (`OVERRIDING SYSTEM VALUE`) and
  advances both Postgres identity sequences, so the next created row cannot
  collide or reuse an id. It converts representations on the way across (unix
  seconds → `timestamptz`, `TEXT` JSON → `jsonb`, `BLOB` → `bytea`, `TEXT` inet →
  `inet`, 0/1 → `boolean`).
- It is **idempotent and resumable**: every table upserts on its primary key, so
  an interrupted run resumes instead of duplicating. It prints a per-table
  source/destination row count and **exits non-zero on a mismatch** rather than
  claiming success. The migrated state passes the cross-driver conformance suite.
- `message_render` (a cache) and `rate_limit` (transient counters) are skipped by
  default and opt-in with `-include-render-cache` / `-include-rate-limit`. The
  session vault rows move as-is — the ciphertext is backend-independent and keyed
  by `key_id`, so nothing is re-encrypted.

### FTS5-backed SQLite search

- A **SQLite-only** FTS5 index (`migrations/sqlite/0008_envelope_fts.sql`) over
  the same fields the scan read (subject, and each from/to display name and
  mailbox@host), maintained by `AFTER INSERT`/`AFTER DELETE`/`AFTER UPDATE OF
  envelope` triggers — so `SetFlag` never churns it, and no Go path has to
  remember to update it. The migration backfills every already-cached envelope.
- The **trigram** tokenizer keeps `MATCH` a case-insensitive **substring** match
  and now folds Unicode case for terms of three or more runes; a term shorter
  than three runes has no trigram and falls back to the original JSON scan. A
  multi-word term matches within one address, not across two: address lists join
  with `char(31)`.
- **Postgres search is untouched** (it still scans), and the two backends are
  held to one answer by the conformance suite, now **22 cases** (up from 20).

### A re-derivable removed-attendee CANCEL

- The outstanding removed-attendee `CANCEL`s are stored on the resource as
  `X-WEBMAIL-CANCEL-PENDING`, one address per property, written in the **same
  PUT** as the edit (durable before any mail leaves) and cleared **per attendee**
  as each `CANCEL` is delivered. Ordering is send-then-clear, which bounds a
  crash to a duplicate `CANCEL` — benign under RFC 5546 newer-wins — never a
  loss.
- Every write re-applies `mergePendingCancels`, so an unrelated edit, a later
  removal, an occurrence write, or a whole-series delete can no longer destroy
  the ledger; the property is stripped on every rebuild. A save that leaves a
  non-empty ledger surfaces an invitation retry, and the whole-series **delete
  flushes the outstanding ledger** before removing the resource.

### The calendar hour grid

- Day and week views render a real **hour grid**: the time axis steps one real
  hour (spring-forward skips 02:00, fall-back repeats 01:00), and an event is
  placed by the elapsed fraction of its column's local-midnight window, so a
  23- or 25-hour DST day is exact.
- Events **drag to move** and **drag a bottom handle to resize**, snapping to 15
  minutes; the same moves are available from the **keyboard**, with focus
  restored to the moved block across the htmx swap. The change persists through
  the existing save path, so `SEQUENCE` and the invitation rules still apply.
- The grid is an **enhancement, not a replacement**: the create/edit form and the
  cell-click path still work, and it degrades without JavaScript (no inline
  script under `script-src 'self'`). Month and agenda views are unchanged.

## Health and verification

- `gofmt -l .` clean; `CGO_ENABLED=0 go build ./...` and `go vet ./...` pass;
  `go test ./internal/... ./cmd/...` green; `./scripts/ci.sh` prints `CI OK`.
- Conformance: **22/22 cases on Postgres and 22/22 on SQLite**.
- Browser smoke: the new `CALENDAR-GRID` check exercises the drag (+3600 s), the
  resize (+3600 s), and two keyboard moves (+900 s each) with focus retained; the
  live run is **18 PASS / 2 SKIP, exit 0**.
- Benchmarks: on a 10k-envelope, ~50-match corpus the SQLite FTS5 index is
  **2.54 ms** against **24.07 ms** for the scan and **6.98 ms** for the Postgres
  scan — see [`docs/benchmarks.md`](benchmarks.md).
- Each ticket was independently reviewed (ticket 04 through three fix passes);
  the blocking findings raised were fixed and re-verified.

## Known limitations

Accepted limitations, inherent (no planned work) and open, plus the residual
gaps v0.8 introduces:

> **v0.9 update — some of these are closed.** [`docs/release-notes-v0.9.md`](release-notes-v0.9.md)
> closes five of the open items below: the whole-event reply ledger now
> survives a rebuild; the invitation retry is a read-only action with no
> editable form to discard; an occurrence-level delete surfaces its own retry;
> a retried clear-all `CANCEL` carries the same `ORGANIZER`/`CN`/`From` as the
> first attempt; and the hour-grid cosmetics are fixed (a grid retry
> re-renders the grid, DST hour labels are per column, and a midnight-less day
> such as `America/Havana` keys correctly). This file remains the historical
> v0.8 record. **Still genuinely open here:** *queued actions and client-side
> calendar sync* — deferred, and blocked on superseding
> [ADR-0014](adr/0014-offline-service-worker.md); *`RebuildSearchIndex` is
> operator-run*; *SQLite search short terms*; and everything marked **inherent**
> or carried forward from v0.7.

- **Inherent: unsigned invitations (no S/MIME).** RFC 6047 requires S/MIME
  authentication for iMIP; certificate handling, trust, and UI are a project of
  their own, so invitations stay unsigned per [ADR-0013](adr/0013-imip-invitations.md),
  mitigated by identity correlation and a confirmation step.
- **Inherent: no calendar sharing or per-calendar ACLs.** The reference CalDAV
  server (Radicale) advertises no DAV `access-control`, no schedule
  inbox/outbox, and no `calendarserver-sharing`, so sharing is not buildable
  against it ([study](research/v0.5/radicale-calendar-capabilities.md)).
- **Inherent: no horizontal scale-out.** SQLite is one writer per file by design
  and its WAL mode belongs on local disk. Postgres is the scale answer — scaling
  an install is choosing Postgres, and v0.8's migration tool moves it there.
- **Inherent: background reminders are best-effort.** Browsers do not guarantee
  background or alarm delivery (the service worker can be suspended; there is no
  push channel or Notification Triggers). v0.6 ships best-effort periodic-sync
  alarms.
- **Open: a whole-event edit still resets the reply ledger.** An edit rebuilds
  the `ATTENDEE` lines wholesale in `internal/calendar/event.go`, so the
  per-attendee `X-WEBMAIL-RESP-*` reply ledger is dropped and a later
  out-of-order `REPLY` is applied rather than rejected. v0.8 fixed the analogous
  `CANCEL` ledger, not this one. (Parameters on rebuilt `ORGANIZER`/`ATTENDEE`
  lines are likewise dropped per ADR-0013.)
- **Open: queued actions and client-side calendar sync.** Offline stays
  read-only and page-shaped (no Background Sync, no IndexedDB, no
  sync-collection-driven client calendar).
- **The invitation retry form is editable but ignores its fields.** The surfaced
  retry re-renders the calendar form and shows *Save changes*, yet a resubmit
  goes through `resendStoredInvitation`, which ignores every field, so editing
  there and saving silently discards the edits. This trap predates v0.8; the
  success-path surface widens its exposure. The fix is a template change (a
  distinct retry control, or disabled fields).
- **Occurrence-level delete surfaces no retry affordance.** It writes a
  `STATUS:CANCELLED` override and preserves the ledger, but only the next
  whole-series delete flushes it.
- **A retried clear-all `CANCEL` can carry a different ORGANIZER/From** than the
  first attempt when a non-account send-as identity was used, and the retry
  omits the display-name (`CN`) — the ledger stores only the address. Closing
  that needs a ledger-encoding change.
- **Hour-grid cosmetics.** The invitation-retry success path re-renders the
  agenda even when the retry came from a day/week grid save (dropping out of the
  grid); a week containing a DST transition shares one axis built from the
  week's first day while each column draws its own real-duration lines, so its
  labels can sit ~4% out of step with that column (blocks are placed correctly);
  and in a zone whose DST transition removes local midnight (e.g.
  `America/Havana`) the hour marks could start at 01:00 — not covered by tests
  and not in the pinned zones.
- **`RebuildSearchIndex` is operator-run.** The FTS5 index is trigger-maintained
  and nothing calls `RebuildSearchIndex` in production; the periodic maintenance
  sweep deliberately does not, because a full rebuild is O(rows) writes. The
  operator repair is a documented one-liner in
  [`docs/deployment.md`](deployment.md#11-sqlite-backend-optional).
- **SQLite search short terms.** A term shorter than three runes falls back to
  the JSON scan and keeps the ASCII-only `lower()` folding that ADR-0015
  documents; terms of three or more runes use the Unicode-folding trigram index.
- Unchanged from v0.7: SQLite allows one writer at a time (a cold sync's batched
  write can make a concurrent `Touch` wait up to the 5 s busy timeout), it must
  live on local disk, and unix-second timestamps can flip an `expires_at`
  comparison inside the final second of a TTL.

## Upgrade notes

### Migrations

None for Postgres. A **SQLite** deployment gains the SQLite-only
`migrations/sqlite/0008_envelope_fts.sql` (the FTS index and its backfill); it
applies on the next `webmail-migrate` (the systemd unit's `ExecStartPre`) or
first start. `migrations/schema_test.go` lists it as the one documented
SQLite-only migration, paired version-by-version with the Postgres set.

### Configuration

None. An existing `config.toml` starts unchanged on either backend. The SQLite
backend's OFD locking needs no variable; `MODERNC_SQLITE_OFD_LOCK` remains an
optional escape hatch.

### Rollback

Reverting the release commits restores v0.7 behaviour. A Postgres deployment
rolls back with no data change. A SQLite deployment that rolls back keeps its
data; the `envelope_fts` table and its triggers would remain but are harmless to
an older binary. Moving a **SQLite** deployment forward to Postgres, once done
with `webmail-migrate-store`, is the supported direction and is not reversible
by the tooling.
