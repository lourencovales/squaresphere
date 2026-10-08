# 06: Store scaffolding and user/session repositories

**What to build:** The pgx-backed store layer supports creating, loading, touching, and invalidating sessions, so login has somewhere to persist.

**Blocked by:** 05 Postgres schema, migrations, and migration runner

**Status:** done

- [x] store scaffolding with connection-pool config and context-aware queries
- [x] session repository: create, load by id, touch last_seen, delete, purge expired, cap sessions per user
- [x] unit tests against dev Postgres pass
