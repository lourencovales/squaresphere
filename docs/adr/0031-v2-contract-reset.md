# The v2.0 contract replaces the v1.0 contract: probing with degradation, modern submission, SSE realtime, Web Push

**Status:** accepted (v2.0).

## Context

v2.0 has never served a production workload, so the release can write its own
contract instead of amending the v1.0 one. Three inputs converged before the
operator ratified the direction on 2026-12-09:

- **The pre-release sweep** found the codebase disciplined but its contract
  stale in substance: the realtime rationale ("the vendored bundle ships no
  SSE") was true only by accident, unread badges were rendered as a permanent
  0 waiting for a STATUS source no ticket ever built, and submission
  configuration predated RFC 8314's dual-port guidance.
- **`docs/research/07-stalwart-server-practice.md`** (Stalwart docs and
  source): the modern-server lesson is "make the sync cursor, not the poll,
  the contract", capability advertisement is a menu to probe — Stalwart and
  Dovecot advertise disjoint extension sets, so no single vector describes a
  modern server — and the most modern mail server in the class recommends
  IMAP webmails (Roundcube, SnappyMail) and ships none. A hardened IMAP
  contract is the mainstream path; a JMAP migration is not.
- **`docs/research/08-modern-client-protocol-practice.md`** (RFCs, Dovecot
  docs and release mails, Thunderbird bugzilla, shipped-client docs, htmx
  docs): real clients converge on IMAP4rev1 plus a per-capability opt-in set;
  IMAP4rev2, UTF8=ACCEPT and QRESYNC are experimental, unlanded or
  library-blocked on every server the support envelope names; SSE is the
  mainstream browser transport (Fastmail, twelve years of it, payload = a
  modseq delta); Web Push is the only mechanism that fires with the tab
  closed; and htmx 4 ships a first-party, maintained `hx-sse` extension in a
  second file.

The library audit bounds what the contract can ask: go-imap v2 beta.9 has no
client-side QRESYNC (its PR deliberately omits `SELECT (QRESYNC …)`), but it
has `ID` (RFC 2971), `ListOptions.ReturnStatus` (RFC 5819 LIST-STATUS) and
automatic LITERAL-/LITERAL+ handling; go-smtp v0.26's `MailOptions` carries
`Body`, `Size`, `UTF8` and `RequireTLS`.

The operator ratified on 2026-12-09: switch realtime to SSE, build Web Push
for reminders, and adopt the small-wins bundle (ID, LIST-STATUS, implicit-TLS
submission, 8BITMIME/SMTPUTF8, EAI normalization).

## Decision

**`docs/compatibility.md` is rewritten as the v2.0 contract.** Its organizing
principle: **capability probing with defined degradation is the contract —
never a vendor, version or capability vector.** For each probed extension the
document promises what is used and what degrades; the only requirements are
CONDSTORE and UIDPLUS at sign-in ([ADR-0030](0030-require-condstore-and-uidplus.md)),
the floor the sync ladder and triage paths are built on.

The ratified items land as tickets in this release, each adding its probe-table
row or contract section as it ships:

1. **ID (RFC 2971)** after LOGIN, when the server advertises it, naming this
   client — the one way an operator can tell our sessions from another
   client's in `imap_id_log`.
2. **LIST-STATUS (RFC 5819)** for unread badges: one `LIST "" "*"` with
   `RETURN STATUS UNSEEN` per render replaces the permanently-zero badge; a
   server without the extension keeps no badge rather than paying one STATUS
   per folder.
3. **EAI hygiene**: addresses travel exactly as typed; comparisons
   (recipient dedupe, contact matching, iMIP attendee match) normalize the
   domain to A-label form. Stalwart's own EAI gaps are the evidence that the
   client must not assume server-side normalization.
4. **Submission (RFC 8314 §3.3)**: `[smtp] tls_mode` (`implicit|starttls|none`)
   replaces the `starttls` bool — implicit TLS on 465 joins STARTTLS on 587 —
   and the client declares `SIZE` always and `SMTPUTF8` when the envelope
   carries an internationalized mailbox; `BODY=8BITMIME` is declared on every
   submission to a server that advertises it (RFC 6152). AUTH stays TLS-only.
5. **Realtime over SSE**: the first-party htmx `hx-sse` extension is vendored
   beside the core bundle; one `text/event-stream` per session carries
   modseq-delta events from the existing watcher bus (Fastmail's payload
   pattern); the 25-second long-poll and its route are removed. ADR-0026's
   long-poll rationale is superseded: it argued from a missing extension that
   htmx ships maintained and first-party.
6. **Web Push (RFC 8030/8291/8292)** for calendar reminders: VAPID keys in
   config, a `push_subscriptions` table in both backends, `aes128gcm` delivery,
   prune on 404/410; unconfigured, today's in-page notifications remain and
   nothing degrades silently.

**The not-adopted list enters the contract with revisit criteria** rather than
silence: QRESYNC (library-blocked; when adopted, `VANISHED` is applied as a
deletion set, never reconciled as a count — the Zimbra over-reporting hazard),
IMAP4rev2 (experimental and off by default in Dovecot 2.4, absent in 2.3 and
Cyrus), UTF8=ACCEPT (experimental-only; mUTF-7 stays mandatory), OAuth2
(unused with the envelope's passdb), JMAP (transfers as design — the modseq
cursor — not protocol), COMPRESS/NOTIFY (disjoint server support; never
portable).

**Two v2.0-only breaks are authorized here** because no deployment exists to
break: the `smtp.starttls` configuration key is removed (unknown keys abort
startup, so the break is loud and names the setting), and the `GET /mail/updates`
long-poll route is removed without an alias.

## Considered Options

- **Require IMAP4rev2.** Rejected: experimental behind two build flags in
  Dovecot 2.4, absent in 2.3; the contract would refuse the envelope's own
  reference server. Its ingredients are adopted per capability instead.
- **Require QRESYNC.** Rejected: no mainstream shipped client uses it
  (Thunderbird's patch is unlanded and disabled by default; aerc has none) and
  our library cannot send the SELECT parameter. Requiring it would fail on
  Gmail-class servers for no capability the ladder needs.
- **Keep the long-poll.** Rejected: the rationale was stale in substance; the
  first-party extension exists with replay semantics better than hand-rolled
  polling, and Fastmail's twelve years of SSE is the operating precedent.
- **Migrate to JMAP.** Rejected: unreachable through the envelope's servers;
  what transfers (state-token sync, per-account push) transfers as design the
  IMAP contract already embodies.

## Consequences

- **The contract's authority is the probe table.** Every future extension
  adoption lands as a row with its degradation, not as prose elsewhere; a row
  without a degradation column entry is a requirement in disguise.
- **Operators gain one config key and lose one** (`tls_mode` replaces
  `starttls`), must not buffer `/mail/events` at their proxy, and can opt into
  push by configuring VAPID keys. Each is called out in the CHANGELOG as it
  ships.
- **QRESYNC adoption is pre-shaped**: the deletion-set rule is contract today,
  so the eventual implementation cannot reconcile counts.
- **The sync-cursor contract is stated**: a modseq the server's history no
  longer covers yields a full refetch — a normal outcome, not an error. This
  was already the ladder's behaviour; now a deployment can rely on it.
- **Realtime gains `Last-Event-ID` replay** from the htmx extension, which the
  long-poll never had: a page restored after a reconnect re-syncs from its
  last event instead of its next poll.
