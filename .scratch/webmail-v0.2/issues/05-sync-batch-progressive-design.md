# 05: Batched sync and progressive first paint (design)

**Type:** grilling
**Blocked by:** none
**Status:** resolved

## Question

Cold population pays one autocommit `Upsert` per message — ~18–20s for a 10k mailbox, and the first page blocks until it finishes, so the documented cold p95 < 500ms target is missed. Decide:

- the batch shape (multi-row upsert and/or transaction chunking) that removes the per-message cost;
- how page 1 is served from a **partially populated** cache without showing wrong totals or a phantom empty state;
- how progressive population interacts with the sync validation ladder and UIDVALIDITY wipes;
- what the benchmark gate is now that paint no longer waits on full population (the cold p95 < 500ms target may no longer be the right gate).

Feeds ticket 06. Record the outcome as a `docs/benchmarks.md` update and, if it changes a locked decision, an ADR.

## Answer (2026-10-10)

1. **Batching — one transaction per fetched page.** Add an additive seam method (`UpsertBatch(ctx, []EnvelopeRecord)`) to `EnvelopeWriter`; the adapter opens a transaction and issues the existing per-row `INSERT ... ON CONFLICT` for the whole page, one commit. Per-record `Upsert` stays for the incremental patch path. **Caveat:** this removes the per-row WAL flush (~50× fewer commits) but keeps ~50 statements/round trips per page, so full-population throughput improves by roughly the fsync factor, not 50×. Multi-row upsert or COPY-to-staging remains the documented follow-up if measured throughput is still poor.

2. **Progressive first paint — newest page first, then background fill.** On a cold (rebuild/wipe) folder, fetch and write the **newest** page first (`ListUIDs` is ascending, so take the tail), render page 1 immediately, then a **background worker** fills older pages newest-to-oldest. The worker must run on a context **not tied to the HTTP request**, so response completion does not cancel the sync.

3. **Sync state + single-flight.** Extend the mailbox index with a sync-state marker (e.g. `complete` bool and/or `synced_through_uid`) via an additive migration, so "syncing" ≠ "unsynced" and `ListMessages` stops returning `ErrFolderNotSynced` mid-sync. A single-flight coordinator keyed per user+mailbox makes concurrent requests share one cold sync. A crashed partial sync is detectable (marker incomplete) and restartable; the existing `DeleteMailbox` wipe-before-rebuild still guards stale rows and UIDVALIDITY changes. `BranchValid`/`BranchPatch` are unchanged.

4. **Honesty + pagination.** M = the server's `EXISTS`; the list shows "Syncing… N of M" and never a phantom empty state. `Next` is enabled only as deep as the cache has been filled, rather than serving shifted offsets from a partial cache.

5. **Benchmark gate.** Replace the cold full-population p95 < 500ms gate with (a) **time-to-first-page p95 < 500ms on 10k** and (b) a **measured** (not gated) full-population throughput figure. Record both in `docs/benchmarks.md`.

No ADR earned (reversible, unsurprising). Ticket 06 implements this.
