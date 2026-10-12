# 06: Deferred-list reconciliation, docs sweep, and release

**Type:** task
**Blocked by:** 01, 02, 03, 04, 05
**Status:** resolved

Close v0.8: reconcile every deferred list with what has actually shipped, sweep
the docs, and take the release.

## Work

- **Reconcile the deferred phases** in `docs/blueprint.json` so they stop reading
  as a backlog:
  - Reclassify as **inherent limitations** (with the reason): multi-writer /
    horizontal scale-out (one writer per file; Postgres is the scale answer),
    sharing and per-calendar ACLs (the reference CalDAV server has no DAV
    `access-control`), and signed invitations / S/MIME (a project in its own
    right; invitations stay unsigned per ADR-0013).
  - **Strike what shipped**: `DTSTAMP` tie-break + stale-`REQUEST` gate (v0.5
    ticket 09), open-tab-only alarms (v0.6 background alarms), month/week/day
    views, invitations, and series-edit field preservation (v0.5), and the
    items this effort delivers. Leave `v0.2-5` (live `QUOTA`/ManageSieve
    verification) **deferred**: it is documented as graceful-unavailable and has
    never shipped, so striking it would claim a capability that does not exist.
  - Keep only genuinely open work in the deferred lists.
- **Full docs sweep** across the repo, for accuracy and consistency: the README
  (release pointer, feature matrix, layout/library tables), `docs/deployment.md`
  (including the new SQLite → Postgres migration section), `docs/configuration.md`
  and `config.example.toml`, `docs/frontend.md`, `AGENTS.md` if the workflow
  changed, the ADRs (0013, 0015 especially), `GLOSSARY.md`, and stale relative
  links. Check every claim against the code, not against an earlier doc.
- Release artefacts: `docs/release-notes-v0.8.md`, a `## [v0.8]` CHANGELOG
  section ending with the accepted limitations, a `v0.8-1` blueprint phase (and
  the updated deferred phase), the rendered `BLUEPRINT.md`, and the README
  matrix.
- Whole-release `reviewer` pass, then tag and publish.

## Items carried in from the lane reviews

Findings the per-ticket reviews routed here rather than fixing in-lane:

- **`RebuildSearchIndex` is unreachable in production** (lane 03, F-2). It is
  exposed and tested, but nothing calls it and the periodic maintenance sweep
  must *not* — a full rebuild is O(rows) writes, not a no-op. Document the
  operator repair one-liner (`RebuildSearchIndex`'s equivalent `UPDATE ... SET
  envelope = envelope` via `sqlite3` on a stopped server) in
  `docs/deployment.md` §11, matching the migration's backfill.
- **ADR-0015's ASCII-only parity claim is now too broad** (lane 03, F-3). The
  FTS5 **trigram** index folds Unicode case, so a ≥3-rune case-insensitive
  subject/from/to match now hits on SQLite too; ASCII-only `lower()` remains only
  for the <3-rune LIKE fallback. Narrow the sentence in
  `docs/adr/0015-sqlite-storage-backend.md` and the matching comment in
  `internal/storage/conformance/conformance.go` (around the case-folding case).
  Consider promoting a shared non-ASCII case into the conformance contract while
  there.
- **Search benchmark numbers are unrecorded** (lane 03, F-4). Add a search
  section to `docs/benchmarks.md` and cite the numbers in the ticket 03
  resolution (they are in the lane 03 handoff: SQLite index ~2.54 ms vs scan
  ~24.07 ms vs Postgres scan ~6.98 ms on a 10k corpus).
- **The `char(31)` join comment overstates** (lane 03, F-1a). The migration header
  and the `Search` comment say a *search term cannot contain* the separator; a
  crafted IMAP literal or `%1F` URL can, so the guarantee is "no realistic term",
  and the residual is adversarial-only and false-positive-only. Soften the
  wording in `migrations/sqlite/0008_envelope_fts.sql` and
  `internal/storage/sqlite/cache.go`.
- **A preserved, undelivered `CANCEL` is flushed only by the explicit invitation
  retry** (lane 04) — *fixed in-lane*: the whole-series delete path now delivers
  the outstanding ledger before removing the resource, and a save that leaves a
  non-empty ledger surfaces the retry affordance. Two follow-ups remain:
  - **The surfaced retry form is fully editable and shows Save changes, but a
    resubmit goes through `resendStoredInvitation`, which ignores every field —
    so editing a field there and saving silently discards the edits.** This trap
    predates v0.8 (the ticket-07 failure re-render had it) but the success-path
    surface widens its exposure. Fix in the template (a distinct retry control,
    or disabled fields) once lane 05's `calendar.html` is merged.
  - **P3:** an occurrence-level delete writes a `STATUS:CANCELLED` override and
    surfaces no retry affordance, though the ledger is preserved and the next
    whole-series delete now flushes it.
  - **P3:** a retried clear-all `CANCEL` can carry a different ORGANIZER/From
    than the first attempt when a non-account send-as identity was used, because
    the ledger stores only the address. Closing it needs a ledger-encoding
    change; record it as a known limitation, together with the CN omission on
    retry (same root cause).
- **Browser verification of the hour grid** (lane 05) is the release gate: the
  `CALENDAR-GRID` harness check must actually pass against the live stack, and
  the week-axis DST labelling nit (labels from the week's first day while each
  column is placed exactly) should be stated as a known cosmetic limitation.
- **Hour-grid items that only exist in the merged tree or are cosmetic** (lane 05):
  - The `InviteRetry` success path re-renders via `calendarView` (agenda) even
    when the retry came from a day/week grid save, dropping the user out of the
    grid. Cosmetic; it is lane 04's code, so it can only be fixed after the merge.
  - Week view builds one shared `GridMarks` axis from the week's first day while
    each column draws its own real-duration lines, so a DST week's labels drift
    from that column by up to ~4%. Blocks are placed correctly; record it as a
    known cosmetic limitation (a code comment now says so).
  - Zones whose DST transition removes local midnight (e.g. `America/Havana`)
    normalise `time.Date(..., 0:00, ...)` to a non-midnight instant, so the hour
    marks could start at 01:00. Not covered by tests and not in the pinned zones;
    flag for awareness.

## Acceptance criteria

- No deferred phase claims as open something that has shipped or is inherently
  impossible.
- Every doc above is accurate against the code, and the sweep records what it
  changed.
- `gofmt`/`CGO_ENABLED=0 go build`/`vet`/`go test ./...` (incl. integration) and
  `./scripts/ci.sh` pass; the whole-release review passes.

## Verification

- Independent `reviewer` pass.

## Resolution

Commit `be5944f` (reconciliation, docs sweep, release artefacts) and the ticket
corrections on `v0.8`.

The deferred phases no longer read as a backlog. A shipped `v0.8-1` phase records
the five tasks; the v0.3-4 phase is gone (all of it shipped in v0.5); and the
remaining deferred lists either became inherent limitations with a stated reason
(sharing/ACLs — the reference CalDAV server advertises no DAV `access-control`;
multi-writer/scale-out — SQLite is one writer per file, so scaling is choosing
Postgres; signed invitations — S/MIME is its own project) or stayed genuinely
open (`v0.6-2.1` queued actions/client sync; `v0.6-2.3` the reply ledger dropped
by a whole-event edit, stated as an *accepted limitation* and explicitly not
fixed — v0.8 fixed the analogous CANCEL ledger only). `v0.2-5` (live
`QUOTA`/ManageSieve verification) stayed deferred: it has never shipped, so
striking it would claim a capability that does not exist.

The sweep corrected real drift rather than restating old prose: ADR-0015's
ASCII-only case-folding claim is now narrowed to the sub-3-rune fallback (the
trigram index folds Unicode case), the `char(31)` separator comments no longer
claim a search term cannot contain the byte, the unreachable `RebuildSearchIndex`
is documented as an operator one-liner with an explicit warning not to wire a
rebuild into the periodic sweep, `docs/benchmarks.md` gained the measured search
numbers, and the GLOSSARY's long-stale calendar and dev-stack entries were fixed.

Whole-release review verdict **OK**. The pre-release gate is green:
`./scripts/ci.sh`, 22/22 conformance cases on **both** drivers (re-run on
Postgres rather than inferred), and the browser harness at 18 PASS / 2 SKIP.
