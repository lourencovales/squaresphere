# 42: Benchmarks and tuning docs

**What to build:** Performance is measured against the targets and the tuning knobs are documented. (Non-blocking for the v0.1 tag.)

**Blocked by:** 39 Integration test suite completion

**Status:** ready-for-agent

- [ ] go test -bench covers envelope pagination cold/warm on 10k messages, sanitize throughput, full open path, IDLE wake-to-UI latency
- [ ] warm page p95 < 50ms and cold page p95 < 500ms over loopback (10k messages); sanitize typical marketing email < 10ms
- [ ] docs/benchmarks.md with hardware note; >20% knobs surfaced in README (mail_max_userip_connections, imap_idle_notify_interval, pool size, cache TTLs, page size)
