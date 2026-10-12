# Webmail v0.9 release notes

Ninth tagged release: **invitation-ledger correctness, retry UX, and hour-grid
DST cosmetics** — the reply ledger now survives every resource-rebuilding write,
a failed invitation or occurrence `CANCEL` retries through an unambiguous control
that cannot silently discard edits, and a clear-all `CANCEL` keeps the send-as
identity of its first attempt. It also repairs the plan of record: the original
37-task MVP plan now states that it shipped, and the deferred offline work is
recorded as blocked on a superseding ADR rather than as a code task. For a
Postgres **or** SQLite deployment there is **no schema change and no
configuration change**.

Deployment is documented in [`docs/deployment.md`](deployment.md); the plan of
record is [`docs/BLUEPRINT.md`](BLUEPRINT.md). The v0.8 baseline is
[`docs/release-notes-v0.8.md`](release-notes-v0.8.md). The invitation model is
[ADR-0013](adr/0013-imip-invitations.md); the offline decision and its v0.9
dependency note are [ADR-0014](adr/0014-offline-service-worker.md).

## What shipped

### The reply ledger survives every rebuild

- A whole-event edit rebuilds the `ATTENDEE` lines wholesale in
  `internal/calendar/event.go`, which used to drop the per-attendee
  `X-WEBMAIL-RESP-SEQ`/`-DTSTAMP` ledger — so a later out-of-order `REPLY` was
  applied instead of rejected. `calendar.ReapplyAttendeeResponseRevisions` now
  copies the stored ledger from the prior body onto the matching rebuilt
  `ATTENDEE` lines, per calendar address.
- It is applied on **every** model-rebuilding write: the whole-event edit, the
  occurrence save/cancel (through the shared `putEventsPendingCancels` seam), and
  the stored-copy rebuild in `storeAttendeeResponse` (reachable when one address
  is both organizer and attendee on the same `UID`). After an edit, a `REPLY`
  for a superseded revision is still rejected and a newer one applied.
- `Event.component()` still strips both properties on every rebuild, so neither
  ledger ever reaches the wire — pinned for outgoing `REQUEST`, `CANCEL`, and
  `REPLY`.

### Invitation retry is a read-only action

- When a send failed and an invitation retry is owed, the calendar form now
  delegates to a read-only panel (`calendar-invite-retry`) carrying only
  `csrf_token`, `path`, `uid`, and `invite_retry`: one **Retry sending** control
  and a Cancel control. There is no editable field and no *Save changes*, so
  there is no edit a resubmit could silently discard — the trap v0.8 surfaced.
- The delete-retry affordance still uses the editable branch, and a save that
  failed **before** writing still renders editable fields. The panel copy is
  trigger-neutral because the same flag also covers an owed removal `CANCEL`.

### Occurrence-delete retry and clear-all `CANCEL` identity

- An occurrence-level delete now flushes the removal-`CANCEL` ledger after
  writing its `STATUS:CANCELLED` override. When the send fails it re-renders a
  read-only `calendar-occurrence-retry` form scoped to the occurrence
  (`scope=occurrence` + `recurrence_id`), so retrying the cancellation can never
  turn into the whole-series delete the user did not ask for.
- The ledger still keeps one `X-WEBMAIL-CANCEL-PENDING` property per removed
  attendee, now carrying `X-WEBMAIL-CANCEL-ORGANIZER` and
  `-ORGANIZER-CN`. A retried clear-all `CANCEL` therefore carries the **same**
  `ORGANIZER` (including `CN`) and `From` as the first attempt, even for a
  non-account send-as identity.
- A v0.8 address-only ledger still reads: the missing parameters decode empty and
  the retry falls back to the stored master's organizer, so an older ledger is
  not corrupted.

### The hour grid: retry re-render and DST cosmetics

- A successful retry submitted from a **day/week grid** re-renders that grid with
  its notice, instead of dropping the user into the agenda; a retry from a
  **month** view returns to the month it came from (`AnchorDate`), not today.
- Each `.hourgrid-day` column now builds its **own** hour marks, so an hour label
  always sits on the line it names across a 23- or 25-hour DST column (the shared
  week axis was up to ~4% out of step with the transition column).
- New `dayStart`/`addDays` calendar-date arithmetic resolves a missing local
  midnight to the day's first real instant. This fixes `America/Havana` (the
  transition day now renders its 23 marks, `01:00`–`23:00`, and its own date) and
  every midnight-less day key. Inert for zones whose midnight exists.

### Plan of record and docs

- Every task in the original MVP phases 1–8 (37 tasks) now carries a `status`
  verified against the tree — **all shipped** — and the new `v0.9-1` phase
  records this effort.
- `v0.6-2.3` (reply ledger survives a whole-event edit) is **struck from the
  deferred list**; it shipped here. `v0.6-2.1` (queued actions and client-side
  calendar sync) **stays deferred** and is recorded as needing a **superseding
  ADR** to [ADR-0014](adr/0014-offline-service-worker.md). `v0.2-5` (live
  `QUOTA`/ManageSieve verification) stays deferred — blocked on the reference
  server, not on code — and the `inherent` limitations are unchanged.

  > **Update (v1.0):** this sentence was true when written and is left as the
  > record. `v0.2-5`'s two tasks are no longer **deferred** — v1.0 declared live
  > `QUOTA` and ManageSieve **unsupported**, which says what "deferred" only
  > implied: the code stays, the live paths were never verified against a server
  > that provides them, and nothing is planned to close that. See
  > [`docs/release-notes-v1.0.md`](release-notes-v1.0.md).
- [ADR-0014](adr/0014-offline-service-worker.md) gains an **Update (v0.9)**
  section making that dependency explicit, so the contradiction between the
  deferred task and the decision is recorded, not hidden.
  [`docs/release-notes-v0.8.md`](release-notes-v0.8.md) — the historical v0.8
  record — gains a pointer at its open-items section naming what v0.9 closed and
  what genuinely remains open.
- `AGENTS.md` now points at the version-scoped
  `.scratch/<version>/issues/` convention instead of a stale effort directory.

## Health and verification

- `gofmt -l .` clean; `CGO_ENABLED=0 go build ./...` and `go vet ./...` pass;
  `go test ./...` green; `./scripts/ci.sh` prints `CI OK`.
- Integration suite: **32 PASS / 1 SKIP / 0 FAIL** (the skip is the live
  ManageSieve test — port 4190 is connection-refused on the reference server).
- Conformance: **22/22 cases on Postgres and 22/22 on SQLite** (unchanged from
  v0.8; no storage code changed).
- Browser smoke: **19 PASS / 1 SKIP, exit 0** (the skip is `FRAME-REBIND`, the
  known opaque-origin sandbox case). `CALENDAR-GRID` exercised the drag, resize,
  and keyboard moves against the re-seeded live stack.
- Each ticket was independently reviewed (tickets 01 and 02 needed a second pass;
  ticket 04 closed two P2 findings), and the release as a whole was reviewed.

## Known limitations

Accepted limitations, inherent (no planned work) and open:

- **Inherent: unsigned invitations (no S/MIME).** Per [ADR-0013](adr/0013-imip-invitations.md),
  mitigated by identity correlation and a confirmation step.
- **Inherent: no calendar sharing or per-calendar ACLs.** The reference CalDAV
  server advertises no DAV `access-control`.
- **Inherent: no horizontal scale-out.** SQLite is one writer per file; scaling a
  deployment is choosing Postgres.
- **Inherent: background reminders are best-effort.** No push channel and no
  Notification Triggers; the worker can be suspended.
- **Open: queued actions and client-side calendar sync (`v0.6-2.1`).** Still not
  attempted — offline is read-only and page-shaped. This is **deferred, and
  blocked on superseding [ADR-0014](adr/0014-offline-service-worker.md)**, whose
  decision rules out IndexedDB, a client renderer, and queued actions. It is not
  a small code change against the current decision.
- **`RebuildSearchIndex` is operator-run.** Unchanged from v0.8: the FTS5 index
  is trigger-maintained and the periodic sweep deliberately does not rebuild it;
  the operator one-liner is in [`docs/deployment.md`](deployment.md#11-sqlite-backend-optional).
- **SQLite search short terms.** A term shorter than three runes falls back to
  the JSON scan with ASCII-only `lower()` folding; three or more runes use the
  Unicode-folding trigram index.
- Unchanged from v0.7/v0.8: SQLite allows one writer at a time, must live on
  local disk, and unix-second timestamps can flip an `expires_at` comparison
  inside the final second of a TTL.
- The v0.8 open items that this release **closed** (reply ledger; editable retry
  form; occurrence-delete retry; retried clear-all `CANCEL` identity; hour-grid
  cosmetics) are named in the pointer at the head of
  [`docs/release-notes-v0.8.md`](release-notes-v0.8.md#known-limitations).

## Upgrade notes

### Migrations

None. v0.9 changes no schema on either backend.

### Configuration

None. An existing `config.toml` starts unchanged on Postgres or SQLite.

### Rollback

Reverting the release commits restores v0.8 behaviour. No data migration is
involved in any direction. Because the ledger gained two optional `X-`
parameters, a v0.8 build reading a v0.9-written ledger ignores them harmlessly.
