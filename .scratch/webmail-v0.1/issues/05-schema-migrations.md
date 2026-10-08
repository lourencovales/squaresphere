# 05: Postgres schema, migrations, and migration runner

**What to build:** The database schema for sessions, users, and the envelope cache exists and is applied by a repeatable migration runner.

**Blocked by:** 01 Module, project layout, and config

**Status:** done

- [x] migrations create users, sessions (encrypted password + key id), mailbox index (UIDVALIDITY/UIDNEXT/HIGHESTMODSEQ/EXISTS), envelope cache, and rate-limit tables with the composite cache key
- [x] migration runner applies pending migrations in order and is idempotent
- [x] applied against dev Postgres; migration tests pass

**Post-merge note:** shipped without `sessions.last_seen`; the gap was closed forward by migration `0002_sessions_last_seen.sql` (ticket 06), per supervisor direction.
