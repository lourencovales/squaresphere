# webmail-v1.11

Closed 2026-12-01: the ponytail audit's twenty findings were paid — eight correctness and availability defects
where the cache, the sync ladder and the request deadline meet, then twelve lean and duplication findings — for
a net negative line count and no new feature.
Full ticket bodies, the four lane reviews and the backlog are in git history under `.scratch/webmail-v1.11/`;
the audit report itself was never carried on `main`.

## Decisions

Dates are the phase's recorded dates; where a decision carries none of its own, the date is
the phase close recorded in `CHANGELOG.md`.

- 2026-12-01 — A named `text/plain` part is both an attachment and a body candidate, applied through one shared
  `mailparse.Classify` at both call sites (ticket 13 first, then 01).
- 2026-12-01 — A rebuild or wipe taken by the sync ladder runs in the background singleflight, never inside the
  request budget: the page serves the stale or partial cache and the next poll shows the result.
- 2026-12-01 — The session cap takes a `keepID`, so the session just created is never evicted while other
  sessions drop oldest-first; the sub-second `last_seen` alternative is rejected because it drags a schema
  change across lanes.
- 2026-12-01 — A contact models a list of addresses end to end, instead of preserving extra ADRs verbatim
  behind a UI that cannot show them.
- 2026-12-01 — One migration pair owns the schema — the ordered date index plus seven `DROP COLUMN`
  statements — and it ships whether or not the index is justified; a capture that fails to justify the index
  drops only the index, never the file.
- 2026-12-01 — The calendar preference write becomes a single-row upsert on the primary key already declared,
  adding no migration and no constraint.
- 2026-12-01 — CSRF coverage is a route-table test whose completeness is asserted by counting the router's
  registered `POST` patterns; hand-maintained "covered elsewhere" lists are rejected because a maintained list
  rots silently.
- 2026-12-01 — A finding that rests on a timing, query plan or wire protocol is reproduced before it is fixed;
  a non-reproducing finding closes as `wontfix` with the evidence recorded, and no speculative patch is
  written to justify a ticket.
- 2026-12-01 — External expunge handling stays out of scope, the fifteen findings the report itself dropped
  stay dropped, and the plan of record is not edited by the phase's tickets.
- 2026-12-01 — The registry keeps keying on the username and the schema gains no account dimension; the
  multi-account question this raised was assessed and rejected separately in ADR-0019.

## Superseded

The two divergent part classifiers, the read-modify-write calendar preference, the seven dead schema columns,
the dead exports including `store.Open`, and the watcher eviction path that made two mail tabs tear down each
other's IDLE connection.

## Tickets

One line per ticket, taken from its own title, `Status:` and `Type:`. Full ticket bodies, the phase's spec/map/plan and its review notes are in git history under `.scratch/webmail-v1.11/`.

### 01-text-attachment-with-filename

**Status:** resolved · **Type:** task — Fixed: a named `text/plain` part is an attachment *and* a body candidate again, through the shared classifier.

### 02-local-expunge-forces-full-refetch

**Status:** resolved · **Type:** task — Fixed: a delete or move the app performed records the expunge in the mailbox index, so the next sync patches instead of rebuilding.

### 03-async-rebuild-outside-request-budget

**Status:** resolved · **Type:** task — Fixed: the rebuild and wipe take the detached cold-sync path and the request serves the partial page.

### 04-wipe-before-syncing-mark

**Status:** resolved · **Type:** task — Fixed: the folder is marked `syncing` before the wipe and the mark is left set when the UID listing fails.

### 05-session-cap-keeps-new-session

**Status:** resolved · **Type:** task — Fixed: `CapSessionsPerUser` takes a `keepID`, so the session that just logged in is never the victim.

### 06-multi-address-contact-edit

**Status:** resolved · **Type:** task — Fixed: a contact models a list of addresses end to end — model, form, template and CardDAV write.

### 07-watcher-stop-unbounded

**Status:** resolved · **Type:** task — Fixed: the watcher stop wait is bounded and `Stop` is called outside the manager's mutex.

### 08-internal-error-text-on-page

**Status:** resolved · **Type:** task — Fixed: the known cause is wrapped behind a generic sentence from the default branch, and the source gate sees the shape.

### 09-postgres-date-index-order

**Status:** resolved · **Type:** task — Fixed: one migration pair ships the ordered date index (pinned on its raw `CREATE INDEX` text) plus ticket 18's seven column drops.

### 10-auth-round-trips

**Status:** resolved · **Type:** task — Fixed: the session is touched only when it matters and the dead expiry branch is gone; the trace showed one settings read per request, so no memoisation was added.

### 11-idle-watcher-eviction-churn

**Status:** resolved · **Type:** task — Fixed: the eviction path is deleted, so at the cap the requested folder is simply left unwatched and two tabs stop tearing down each other's connection.

### 12-message-open-uncached-work

**Status:** resolved · **Type:** task — Fixed: the dark-styling answer and the frame document are cached, measured at the part cap (98.02 ms → 21.08 ms, −78.5 %).

### 13-shared-part-classifier

**Status:** resolved · **Type:** task — Fixed: one exported `mailparse.Classify`, one test table and three call sites in place of the two classifiers that disagreed.

### 14-sieve-name-crlf

**Status:** resolved · **Type:** task — Fixed: an embedded CR/LF or NUL in a script name is refused before the command line is built.

### 15-calendar-pref-upsert

**Status:** resolved · **Type:** task — Fixed: the read-modify-write of the whole preference set became a single-row upsert, so one tab can no longer lose another's toggle.

### 16-csrf-route-table-test

**Status:** resolved · **Type:** task — Fixed: one route-table test drives the real router over the seven routes that had no refusal test, and a count assertion makes a new mutating route fail it.

### 17-calendar-page-built-twice

**Status:** resolved · **Type:** task — Fixed: the echo page is built lazily, so one save or delete renders the agenda once.

### 18-dead-schema-columns

**Status:** resolved · **Type:** task — Fixed: the code that read and wrote seven useless columns is removed; the `DROP COLUMN` statements ride ticket 09's migration.

### 19-dead-exports

**Status:** resolved · **Type:** task — Fixed: five exported symbols including `store.Open` are deleted, with a pre-change `deadcode` capture as the evidence.

### 20-postgres-query-builder

**Status:** resolved · **Type:** task — Fixed: the Postgres predicates are extracted into `listFilterConds` and `searchConds`, mirroring SQLite, with golden SQL captured before the change.
