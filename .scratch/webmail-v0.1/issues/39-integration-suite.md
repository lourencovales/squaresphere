# 39: Integration test suite completion

**What to build:** The full integration pyramid runs green against the dev stack.

**Blocked by:** 38 Security hardening pass

**Status:** ready-for-agent

- [ ] integration tests cover auth round-trip, pool reuse, IDLE event, cold/warm list, search, send round-trip, attachment download, sanitizer probes
- [ ] tests run against the provided mail server and local Postgres and pass consistently (no flakes)
- [ ] CI target runs vet, race tests, and integration
