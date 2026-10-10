# 05: Batched sync and progressive first paint (design)

**Type:** grilling
**Blocked by:** none
**Status:** open

## Question

Cold population pays one autocommit `Upsert` per message — ~18–20s for a 10k mailbox, and the first page blocks until it finishes, so the documented cold p95 < 500ms target is missed. Decide:

- the batch shape (multi-row upsert and/or transaction chunking) that removes the per-message cost;
- how page 1 is served from a **partially populated** cache without showing wrong totals or a phantom empty state;
- how progressive population interacts with the sync validation ladder and UIDVALIDITY wipes;
- what the benchmark gate is now that paint no longer waits on full population (the cold p95 < 500ms target may no longer be the right gate).

Feeds ticket 06. Record the outcome as a `docs/benchmarks.md` update and, if it changes a locked decision, an ADR.
