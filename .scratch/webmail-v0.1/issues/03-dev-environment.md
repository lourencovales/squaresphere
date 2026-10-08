# 03: Dev environment: provided mail server and local Postgres

**What to build:** A documented, verifiable dev environment — the provided IMAP/SMTP server reachable and authenticating, and a local Postgres cluster running — so integration tests run against real services with no docker.

**Blocked by:** 01 Module, project layout, and config

**Status:** ready-for-agent

- [ ] IMAP 993 (implicit TLS) and SMTP 587 (STARTTLS) authenticate for test1/test2/test3@assilvestrar.club; credentials read from the shared env file (`/home/claude/webmail-dev/dev.env`, chmod 600) and never committed
- [ ] capability probe recorded: IDLE, CONDSTORE, QRESYNC, SORT, ESEARCH, UIDPLUS, MOVE, SPECIAL-USE, NAMESPACE, NOTIFY present; QUOTA absent
- [ ] local Postgres cluster running on 127.0.0.1:55432, database `webmail`, DSN in the shared env file; start/stop documented
- [ ] docs/dev-environment.md documents the server, accounts, and Postgres with no secrets
- [ ] no docker or docker-compose appears anywhere in the build or tests
