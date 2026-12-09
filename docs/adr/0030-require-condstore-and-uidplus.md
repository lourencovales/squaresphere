# v2.0 requires CONDSTORE and UIDPLUS, checked at login

**Status:** accepted (v2.0). Tightens the support envelope in
[`docs/compatibility.md`](../compatibility.md), whose Dovecot row already names
the only tested server.

## Context

The envelope cache and the triage paths are built on two IMAP extensions:

- **CONDSTORE** (RFC 7162) is what the validation ladder patches through. A
  cached `HIGHESTMODSEQ` is the rung that says "nothing changed"; a
  `CHANGEDSINCE` fetch is the rung that says "only these messages changed".
  Without the extension the ladder can never know what changed, so every folder
  open re-fetches every message's headers — a 5,000-message folder costs 5,000
  header fetches per view.
- **UIDPLUS** (RFC 4315) is what `UID EXPUNGE` and the draft save rely on. The
  pre-release sweep found that `internal/imap/drafts.go` issued UID EXPUNGE
  unconditionally, so on a server without UIDPLUS every draft save and discard
  failed — after marking the previous draft `\Deleted`, so the failure repeated
  on every later save — while `internal/imap/delete.go` deliberately carried a
  plain-EXPUNGE fallback for exactly that class of server. One path tolerated a
  server the other path broke on.

Both extensions have shipped in Dovecot — the only server the support envelope
names as tested — since long before the 2.3 floor the envelope records, and in
every mainstream server in the deployment class (Cyrus, Gmail, Outlook.com,
Fastmail). The fallbacks exist for servers the project has never tested against
and never received a report from. The 2.0 line has never served a production
workload, so the release can tighten the requirement instead of widening the
fallbacks.

## Decision

**`auth.Authenticate` requires both extensions.** After a successful LOGIN it
reads the server's capability set and refuses with `ErrUnsupportedServer` when
CONDSTORE or UIDPLUS is absent, naming what is missing. The login handler maps
the sentinel to its own 502 message naming both extensions, releases the
lockout reservation (a server's capability set says nothing about the
credentials), and audits the outcome as `unsupported_server`. A server that
answers LOGIN but stalls on CAPABILITY is the unreachable case, not a
capability verdict.

What deliberately stays as defence in depth, unchanged:

- `delete.go`'s plain-EXPUNGE fallback. The gate runs at login, but a session's
  pool reconnects mid-session; if the server's administrator disables UIDPLUS
  in that window, the fallback keeps triage working for the remainder of the
  session instead of failing every delete. The ladder's zero-modseq rungs stay
  for the same reason.
- `drafts.go` takes no fallback. With the gate, `UID EXPUNGE` is guaranteed on
  every server a session can log in to; a fallback would be unreachable code
  for a configuration the product now refuses.

## Considered Options

- **Add the missing UIDPLUS fallback to the draft path.** Rejected: it would
  spend code on the one server class the product is choosing not to support,
  and the sweep's finding is better closed by the requirement than patched
  around.
- **Keep best-effort and document the rebuild cliff.** Rejected: the
  documentation would promise behaviour ("works without CONDSTORE") that the
  draft bug already disproved, and the performance cliff — a full folder
  re-fetch per open — reads as a bug to whoever hits it, with nothing in the
  interface explaining it.
- **Require the extensions without enforcing them.** Rejected: an unenforced
  requirement is the "config-gated" prose failure ADR-0029 removed; the
  capability check at login is the only point every session passes through.

## Consequences

- **The support envelope gains a hard floor** where it previously said only
  "supported means we test this; the rest is best-effort". A server without
  either extension now fails at sign-in with a message naming the extensions,
  rather than degrading invisibly after sign-in. This is a breaking change for
  any best-effort deployment on an extension-less server, called out in the
  v2.0 `CHANGELOG`.
- **One extra CAPABILITY round trip per login.** Logins are rare and bounded;
  the pooled paths keep their own cached capability probes, so no request path
  pays it.
- **The kept fallbacks are defence in depth, not contract.** If a server drops
  UIDPLUS mid-session, deletes keep working through the fallback and the next
  login refuses; nothing documents the fallback as supported behaviour.
- **The drafts bug is closed by the gate**, verified by the auth seam tests:
  a session cannot exist on a server where `UID EXPUNGE` would fail.
