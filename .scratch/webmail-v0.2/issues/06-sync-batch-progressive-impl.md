# 06: Implement batched sync and progressive first paint

**Type:** task
**Blocked by:** 05
**Status:** open

**What to build:** the design from ticket 05 — batched envelope-cache population plus page-1-paints-before-full-population. Drive with the `tdd` skill.

- [ ] batched upsert replaces the per-message autocommit path; benchmark shows the cold-sync cost materially reduced
- [ ] first page renders from a partial cache with an honest "still syncing" signal, never a false empty state
- [ ] benchmark numbers recorded in `docs/benchmarks.md`; CI-visible benchmark if ticket 02's runner allows
- [ ] race suite and integration suite pass
