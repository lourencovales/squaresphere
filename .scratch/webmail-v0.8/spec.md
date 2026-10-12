# webmail v0.8 — deferred-item sweep

**Status:** open
**Plan of record:** `docs/blueprint.json` (a `v0.8-*` phase is added when the
work lands)

## Why

Three released efforts left feasible work in their deferred phases, and the v0.7
release review left one hardening follow-up. This effort clears the items that
*can* be built, and reclassifies the ones that cannot as inherent limitations so
the deferred lists stop reading as a backlog.

The migration tool is **SQLite → Postgres**, not the other way: the natural
progression is to start on the embedded SQLite backend for a small instance and
graduate to Postgres when it grows (more users, write concurrency, or a move to
managed Postgres). Postgres is the scale answer, so going the other way is not a
supported path.

Feasible, and in scope:

| From | Item |
| --- | --- |
| v0.7 | Enable SQLite OFD locking in code (ticket `07`) |
| v0.7-2 | SQLite → Postgres data-migration tool |
| v0.7-2 | FTS5-backed search and benchmark tuning |
| v0.5-3 | Removed-attendee `CANCEL` is not re-derivable after a retry |
| v0.5-3 | Calendar hour grid, drag-to-move and drag-to-resize |

Not buildable here, and **reclassified as inherent limitations** (tickets record
the reasoning; nothing is built):

- **Multi-writer / horizontal scale-out.** SQLite allows one writer per database
  file by design. Postgres is the answer for scale; the app is single-process
  anyway (in-process realtime bus, per-process IDLE watchers).
- **Sharing and per-calendar ACLs.** The reference CalDAV server advertises no
  DAV `access-control` (`docs/research/v0.5/radicale-calendar-capabilities.md`).
- **Signed invitations (S/MIME).** RFC 6047 authentication needs certificate
  handling, trust and UI — a project comparable to the invitations feature
  itself, not a deferred task. Invitations remain unsigned and documented as such
  ([ADR-0013](../../docs/adr/0013-imip-invitations.md)).

Already delivered, and to be *struck* from the stale deferred lists rather than
reclassified: the `DTSTAMP` tie-break and stale-`REQUEST` gate (v0.5 ticket 09),
open-tab-only alarms (v0.6 background alarms), month/week/day views, invitations,
and the series-edit field preservation (all v0.5), live `QUOTA`/ManageSieve
verification (noted as graceful-unavailable).

## Tickets

| Ticket | Slice |
| --- | --- |
| `01` | Enable SQLite OFD locking in code |
| `02` | SQLite → Postgres data-migration tool |
| `03` | FTS5-backed search and benchmarks |
| `04` | Re-derivable removed-attendee `CANCEL` |
| `05` | Calendar hour grid with drag-to-move and drag-to-resize |
| `06` | Deferred-list reconciliation, full docs sweep, and release |
