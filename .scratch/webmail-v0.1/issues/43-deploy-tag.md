# 43: Deployment docs, final review, v0.1 tag

**What to build:** The app can be deployed from the docs and v0.1 is tagged.

**Blocked by:** 39 Integration test suite completion

**Status:** ready-for-agent

- [ ] docs/deployment.md: systemd unit, config reference, Postgres setup, Dovecot notes (special-use, connection limits, NOTIFY mailbox_list_index=yes), Postfix submission verification, backup (pg_dump), upgrade path
- [ ] README quickstart with screenshots and a Roundcube feature matrix
- [ ] full CI green on a clean checkout; security-critical files reviewed; v0.1 tagged
