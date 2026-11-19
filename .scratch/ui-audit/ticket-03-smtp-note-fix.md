# Ticket 03 — SMTP certificate exception note fix

Record correction only. No source, test, template or `static/` file was touched,
and no ticket `**Status:**` was changed.

## 1. Where the expired-certificate exception was recorded

`grep -rn -iE 'certificate has expired|x509|SMTP cert|environmental' .scratch/webmail-v1.10/`
(plus a wider sweep for `expir|openssl|smtp|notAfter|TLS` over `spec.md` and
every issue) found the exception in exactly one ticket location:

- `issues/03-pinned-footer.md:256` (pass 3) — SMTP 587 still on
  `notBefore=Aug 21 09:10:44 2026 GMT`, `notAfter=Nov 19 09:10:43 2026 GMT`,
  `issuer=C=US, O=Let's Encrypt, CN=YE1`.
- `issues/03-pinned-footer.md:315` — "**The remaining failure is environmental
  and unrelated to this ticket.**", with the phase recorded as needing the
  submission service to reload its renewed certificate.
- `issues/04-phone-density.md:175` — already records the renewal and the green
  gate; it is not a stale exception and was left alone.
- `spec.md` — no mention of the certificate, of an environmental exception, or of
  a known-red gate. No correction needed there.
- `.scratch/ui-audit/*.md` — point-in-time evidence (review/pass/resolve
  artifacts); deliberately untouched per the boundary.

## 2. The correction added

Appended to the end of `issues/03-pinned-footer.md`'s `## Comments`:

```
### 2026-11-19 — SMTP certificate exception LIFTED

The submission service on `mail.assilvestrar.club:587` has now reloaded the
renewed certificate — sha256 Fingerprint=76:CC:45:C0:41:F8:0B:C1:DF:99:79:B4:A3:EB:4C:A2:F2:16:E2:FF:D1:3E:C1:BC:CE:CE:2A:0E:10:57:66:F9,
notBefore=Nov 16 18:35:49 2026 GMT, notAfter=Feb 14 18:35:48 2027 GMT, issuer
Let's Encrypt YE1 — so the pass-3 note above is superseded and stands only as
what was true at 11:23 that day.
The gate now runs green with the three SMTP-egress tests included: ticket 04's
pass recorded `go test -count=1 ./...` exit 0, 30 packages ok,
`tests/integration` 47.99s, with TestDevEnvironmentSMTP, TestSendRoundTrip and
TestComposeSendCopiesToSentFolder passing (../../ui-audit/ticket-04-pass.md).
The environmental exemption no longer applies to any subsequent ticket.
```

The correction is additive: no original sentence was deleted or reworded, so the
pass-2 and pass-3 records still read as the state they described. Ticket 03 stays
`**Status:** resolved`.

## 3. Verification

- `grep -rn 'LIFTED' .scratch/webmail-v1.10/` →
  `issues/03-pinned-footer.md:331:### 2026-11-19 — SMTP certificate exception LIFTED`
  (1 hit, the only ticket/spec location that carried the exception).
- `git diff --stat -- .scratch/webmail-v1.10/` →
  `issues/03-pinned-footer.md | 16 ++++` (mine) and
  `issues/04-phone-density.md | 107 +++++-` (pre-existing, not mine — it is the
  ticket-04 pass record that already states the renewal).
- No files outside `.scratch/webmail-v1.10/` were edited by this run. This
  report is the only new untracked file, written to the configured output path.

## 4. Not touched, and why

- `.scratch/ui-audit/*.md` — point-in-time evidence; editing them would rewrite
  the record rather than supersede it.
- `issues/04-phone-density.md` — its text is already correct (certificate
  renewed, three tests passing, gate exit 0); a correction there would be noise.
- `spec.md` — no exception text to correct.
- Ticket statuses, source, tests, templates, `static/`, `tools/`, `docs/` — out
  of boundary.
