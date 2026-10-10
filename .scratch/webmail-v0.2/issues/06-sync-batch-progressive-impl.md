# 06: Implement batched sync and progressive first paint

**Type:** task
**Blocked by:** 05
**Status:** resolved

**What to build:** the design from ticket 05 — batched envelope-cache population plus page-1-paints-before-full-population. Drive with the `tdd` skill.

- [x] batched upsert replaces the per-message autocommit path; benchmark shows the cold-sync cost materially reduced
- [x] first page renders from a partial cache with an honest "still syncing" signal, never a false empty state
- [x] benchmark numbers recorded in `docs/benchmarks.md`; CI-visible benchmark if ticket 02's runner allows
- [x] race suite and integration suite pass

**2026-10-10:** implemented on branch `pi-subagents/t06-3b9cfdd-1471-s0-t0` (`fdac8638`), merged to `v0.2` (`cb293da`). CI run 578 (`test`, `-race` + coverage) and 579 (`build`) green; integration green serially (`ok 40.7s`). Reviewer verified all seven design points; its P0 was a stale mid-merge read of an already-resolved conflict. The two P2 test-coverage gaps are closed by `20103c2` (store-level detachment + single-flight tests, and a progressive-path integration test), merged and run green serially (`TestProgressiveColdSyncPaintsNewestPageThenFills` PASS).
