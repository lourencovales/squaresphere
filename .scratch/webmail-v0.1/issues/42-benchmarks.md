# 42: Benchmarks and tuning docs

**What to build:** Performance is measured against the targets and the tuning knobs are documented. (Non-blocking for the v0.1 tag.)

**Blocked by:** 39 Integration test suite completion

**Status:** in-review

- [x] go test -bench covers envelope pagination cold/warm on 10k messages, sanitize throughput, full open path, IDLE wake-to-UI latency
- [ ] warm page p95 < 50ms and cold page p95 < 500ms over loopback (10k messages); sanitize typical marketing email < 10ms
      Note: warm p95 ~2.4ms and sanitize ~0.19ms meet their targets; the **cold target is not met** in-VM. Measured cold cache-population (the database half of a cold sync, 10k per-row upserts) is ~18–20s; the IMAP fetch is excluded and would add to it. See docs/benchmarks.md.
- [x] docs/benchmarks.md with hardware note; >20% knobs surfaced in README (mail_max_userip_connections, imap_idle_notify_interval, pool size, cache TTLs, page size)
