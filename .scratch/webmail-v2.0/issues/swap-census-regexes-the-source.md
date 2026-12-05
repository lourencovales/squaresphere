# The swap census regexes the whole package on every call

**Status:** resolved
**Type:** task
**Blocked by:** none

**Severity: low.** The package's test time under `-race` was dominated by two
tests, and the cause was a quadratic call pattern, not the regexes themselves.

## Symptom

`TestTheSwapSitesAreCensused` and `TestEverySwapObeysTheSwapRule` took 15.9s each
under `-race` (1.3s without), together about a third of `internal/server`'s
race-instrumented wall clock. A CPU profile of one of them put ~55% of samples in
TSan (`racecall`, `__tsan_read`) and ~31% in `regexp.(*machine).match`.

The cause: both tests called `pageAnswerRoutes(t)` **inside the per-site loop**,
and that function reads every non-test `.go` file in `internal/server` and regexes
the concatenated 16k lines. With ~100 swap sites per test that is ~200 full
source scans per test process, each instrumented per byte under `-race`.

## What landed

2026-12-05: `censusSites`, `censusURLs` and `pageAnswerRoutes` are built once per
process behind a `sync.Once` and shared by both tests. Two census tests under
`-race`: 33.5s → 3.3s; the whole package: ~102s → 62.8s. What the tests assert is
unchanged.

## What is left

The scan is still a regex over concatenated source, which is the wrong shape: it
cannot tell a handler's comment from its code, and it re-reads 44 files per
process. Parse the package once with `go/ast` — handler definitions, the
`reg.Handle` route table and the page funnels as nodes — and derive the same map.
Expected to take the remaining ~2s to well under one, and to remove the "route
names a handler, which has no definition to read" failure mode by construction.

Done means: the census reads `internal/server` through `go/ast` (or a prebuilt
index) once per process, both census tests keep passing on the same golden file,
and the two census tests read under 1s under `-race` on the dev machine.

## Comments

**2026-12-05 — closed without the rewrite.** The go/ast replacement would take the
two census tests from ~3.3s to ~1.5s under `-race`: about 3% of the package's
~60s race wall clock, against 1,110 other tests that each build a server or render
templates. The remaining argument for it was robustness (a regex cannot tell a
handler's comment from its code), and that has not bitten in practice — the
"route names a handler, which has no definition to read" failure mode fails the
census loudly rather than silently, which is the behaviour a guard wants.

The time went where it actually was instead: the per-site `pageAnswerRoutes` call
(see "What landed") and the attachment tests' ten-second chunk budget, which is
now overridable and armed at 200ms in tests.
