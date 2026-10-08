# 40: Unit coverage and full CI

**What to build:** Unit coverage is complete enough to trust refactors, and CI is green end to end.

**Blocked by:** 39 Integration test suite completion

**Status:** ready-for-agent

- [ ] unit tests cover cache ladder, sanitizer, MIME corpus, header-injection fuzz, writer round-trip, pool concurrency
- [ ] full suite passes with -race; go vet clean; CI green on a clean checkout
