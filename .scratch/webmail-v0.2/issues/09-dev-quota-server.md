# 09: QUOTA-capable dev dovecot

**Type:** task
**Blocked by:** none
**Status:** resolved

**What to do:** the reference dev dovecot does not advertise `QUOTA`, so the quota footer is only ever exercised through its graceful-unavailable path. Provision a QUOTA plugin/dict on the reference server so `GETQUOTAROOT` is answered, and record how it was done. Human-in-the-loop provisioning — use the `wizard` skill to produce the checklist if useful.

- [ ] `QUOTA`/`GETQUOTAROOT` advertised, verified against a probe mailbox
- [ ] provisioning documented in `docs/dev-environment.md`
- [ ] no credential values committed

## Provisioning checklist (HITL — operator runs this on the mail server)

The reference server (`mail.assilvestrar.club:993`) currently advertises no `QUOTA`. These steps add it to Dovecot; run them on that host (not from the repo).

1. **Load the plugins.** In the Dovecot config:
   ```conf
   mail_plugins = $mail_plugins quota
   protocol imap {
     mail_plugins = $mail_plugins imap_quota
   }
   ```
2. **Define a quota rule** (adjust size):
   ```conf
   plugin {
     quota = maildir:User quota
     quota_rule = *:storage=1G
     quota_rule2 = Trash:storage=+100M
     quota_grace = 10%%
   }
   ```
3. **Restart Dovecot** and confirm it comes back cleanly (the quota dict must initialise).
4. **Verify the server side:** `doveadm quota get -u test1@assilvestrar.club` should print a quota row (no "Quota not enabled").
5. **Verify the wire:** log in over implicit TLS and ask `GETQUOTAROOT INBOX` (e.g. `openssl s_client -connect mail.assilvestrar.club:993 -quiet`), and confirm `QUOTA` now appears in the post-login `CAPABILITY`.
6. **Record the result** in `docs/dev-environment.md`: replace the "Absent: `QUOTA`" note with the new capability and the rule used. Then ticket 10 adds the live integration test and the debt line closes.

## Re-scoped out of v0.2 (operator, 2026-10-10)

The operator does not run the QUOTA plugin and does not want to enable it now. Live QUOTA verification is **deferred** and removed from the v0.2 destination; the shipped behavior stays the graceful-unavailable path (unchanged from v0.1). Recorded in the map's Out of scope and in the v0.2 release notes. The checklist above is kept for whenever it is revisited.
