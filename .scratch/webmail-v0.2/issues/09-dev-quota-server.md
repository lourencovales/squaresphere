# 09: QUOTA-capable dev dovecot

**Type:** task
**Blocked by:** none
**Status:** open

**What to do:** the reference dev dovecot does not advertise `QUOTA`, so the quota footer is only ever exercised through its graceful-unavailable path. Provision a QUOTA plugin/dict on the reference server so `GETQUOTAROOT` is answered, and record how it was done. Human-in-the-loop provisioning — use the `wizard` skill to produce the checklist if useful.

- [ ] `QUOTA`/`GETQUOTAROOT` advertised, verified against a probe mailbox
- [ ] provisioning documented in `docs/dev-environment.md`
- [ ] no credential values committed
