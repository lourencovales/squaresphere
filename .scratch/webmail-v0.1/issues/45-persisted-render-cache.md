# 45: Persisted render cache and benchmarks (blueprint 5.5 follow-up)

**What to build:** Close the blueprint 5.5 drift flagged by the ticket-27 review. Ticket 27 delivered only an in-memory, bounded, version-keyed `RenderCache` (`internal/sanitize/cache.go`), and it is not wired into the render path. Blueprint 5.5 specifies `internal/cache/rendercache.go` — a Postgres `message_render` table keyed `(user, mailbox, uidvalidity, uid, sanitize_version, images_allowed)` — plus a `docs/benchmarks.md` benchmark.

**Blocked by:** 27 Sanitizer probes and cache

**Status:** ready-for-agent

- [ ] wire the in-memory `RenderCache` into the server render path (`applyBody`), with a key that includes remote-image policy and CSP origin
- [ ] add the persisted `message_render` cache in `internal/cache/rendercache.go` with version invalidation and a migration
- [ ] add the sanitize-throughput benchmark to `docs/benchmarks.md` (or note the deferral in an ADR)
