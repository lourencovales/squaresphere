# 05: Postgres schema, migrations, and migration runner

**What to build:** The database schema for sessions, users, and the envelope cache exists and is applied by a repeatable migration runner.

**Blocked by:** 01 Module, project layout, and config

**Status:** ready-for-agent

- [ ] migrations create users, sessions (encrypted password + key id), mailbox index (UIDVALIDITY/UIDNEXT/HIGHESTMODSEQ/EXISTS), envelope cache, and rate-limit tables with the composite cache key
- [ ] migration runner applies pending migrations in order and is idempotent
- [ ] applied against dev Postgres; migration tests pass
