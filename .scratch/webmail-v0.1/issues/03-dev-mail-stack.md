# 03: Dev mail stack (compose)

**What to build:** `docker compose up` brings a real dovecot + postfix + postgres stack healthy, so integration tests and manual smoke tests run against real servers.

**Blocked by:** 01 Module, project layout, and config

**Status:** ready-for-agent

- [ ] docker-compose.yml defines dovecot (993/143, maildir, special-use folders), postfix (submission 587, dovecot SASL socket, relay permit_sasl_authenticated), postgres
- [ ] stack reaches healthy; `docker compose exec dovecot doveadm auth test user1@example.test secret` succeeds
- [ ] README dev section documents bring-up and reset
