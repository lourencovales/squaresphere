# 21: Implement ManageSieve filter editing

**Type:** task
**Blocked by:** 19, 20
**Status:** resolved

**What to build:** user-facing Sieve filter editing per the client decision (ticket 19) and the UI decision (ticket 20). Drive with the `tdd` skill.

- [x] ManageSieve connection + auth (reusing the vault credential path) with reconnect handling
- [x] script list / get / put / activate
- [x] editor UI per ticket 20; compile errors surfaced, never silently dropped
- [x] integration test against the dev ManageSieve server; no credential values committed

## Resolution (2026-10-10)

Implemented on `pi-subagents/worker-…` (`22f6bdeb`), merged to `v0.2` (`29f13c8`); review fixes in `70dc80e4` (merged `71613df`). `internal/managesieve` is an RFC 5804 client (implicit-TLS/STARTTLS, SASL PLAIN with LOGIN fallback gated on `SASL-IR`, correct literal/quoted framing, bounded reads) behind a narrow interface; `[managesieve]` config mirrors `[imap]`; CSRF-guarded `/filters` routes; one view with **both** a rules builder and a raw Sieve editor, the builder handing generated Sieve to the editor. Review: **OK with notes**; the six P2s are fixed. Fake-server coverage is complete.

**Live verification pending:** `mail.assilvestrar.club:4190` is **connection refused** (verified 2026-10-10), so the integration test skips and the feature is unproven against real Pigeonhole. Recorded as a v0.2 limitation unless provisioned.

### Provisioning checklist (HITL — operator, on the mail host)

1. Install/enable Pigeonhole and add the protocol: `protocols = imap lmtp sieve`.
2. Add a ManageSieve listener (TLS mode per deployment — implicit or STARTTLS; set `WEBMAIL_MANAGESIEVE_TLS_MODE` to match):
   ```conf
   service managesieve-login {
     inet_listener sieve { port = 4190 }
   }
   ```
3. Ensure Postfix delivers via Dovecot LMTP/LDA so Sieve actually runs — if it delivers straight to the mailbox, scripts are stored but never executed.
4. Verify `CAPABILITY` on 4190 advertises `SIEVE` with extensions, then run `go test ./tests/integration/ -run ManageSieve -count=1 -v`.
