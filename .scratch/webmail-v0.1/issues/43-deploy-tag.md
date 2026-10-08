# 43: Deployment docs, final review, v0.1 tag

**What to build:** The app can be deployed from the docs and v0.1 is tagged.

**Blocked by:** 39 Integration test suite completion

**Status:** in-review

- [x] docs/deployment.md: systemd unit, config reference, Postgres setup, Dovecot notes (special-use, connection limits, NOTIFY mailbox_list_index=yes), Postfix submission verification, backup (pg_dump), upgrade path
- [ ] README quickstart with screenshots and a Roundcube feature matrix
      Quickstart and Roundcube feature matrix are in README.md; **screenshots are not
      producible in-VM** (no browser/display, and the UI needs the live mail stack), so
      this box stays open. Recorded as an unmet criterion in the implementation report.
- [ ] full CI green on a clean checkout; security-critical files reviewed; v0.1 tagged
      `./scripts/ci.sh` passes end to end ("CI OK") with a clean env and with dev.env
      sourced. Independent security review and the v0.1 tag are the orchestrator/
      reviewer steps after this docs pass; the tag is intentionally not created here.
