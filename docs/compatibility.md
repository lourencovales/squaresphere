# Compatibility and support policy

What a deployment may rely on at v2.0: what is frozen, how it may change, and
what we test against. This is the first contract anyone can rely on — v2.0
never served a production deployment, so nothing here amends an earlier
release ([ADR-0031](adr/0031-v2-contract-reset.md)).

## What is frozen

- **The configuration key surface.** [`configuration.md`](configuration.md) lists
  every key and default, and that list is frozen. Unknown keys are rejected at
  startup, so removing a key breaks a boot rather than defaulting silently.
- **The route families.** [`routes.md`](routes.md) is the inventory of registered
  routes and their authentication requirement from `internal/server/routes.go`.
  Adding a route is additive; moving one is a deprecation.
- **The markup contract**, below — the only markup promised at all.
- **The mail-server, submission and browser contracts**, below: the required
  extensions, and for every probed extension what it buys and what degrades.

## The markup contract

Every HTML surface is one document on every entry path — a click, a typed URL, a
reload, a no-JS load, Back, an htmx region swap, a history restore. Held exactly
once: `main#main`, `header.app-bar`, `footer.app-footer`, and no id twice.
`GET /login` and `GET /leave` draw no bar or footer and are otherwise under the
same rule. The regions a swap site names in `hx-select` with `outerHTML` are
contract too: `#message-list`, `#mail-pane`, `#contacts-list` — never `#main`.

The bar's four destinations are contract — **Mail, Calendar, Contacts,
Settings** — not the five the 2.0 line first froze: Quota and ManageSieve left the
product ([ADR-0029](adr/0029-quota-and-managesieve-are-not-in-the-2.0-surface.md)).

Every other id, class, attribute, element order, template name and all styling is
**not** contract; changing a selector or destination above is a decision, not an
edit ([ADR-0020](adr/0020-one-composition.md)).

## The mail-server contract

**Required at sign-in** ([ADR-0030](adr/0030-require-condstore-and-uidplus.md)):
CONDSTORE (RFC 7162) and UIDPLUS (RFC 4315). A server lacking either is refused
with a message naming the extensions.

**Everything else is probed, and the degradation is the promise:**

| Extension | Used for | Without it |
| --- | --- | --- |
| ID (RFC 2971) | names this client in the server's `imap_id_log` | not sent |
| IDLE (RFC 2177) | realtime change events | folders refresh on their next open |
| LIST-STATUS (RFC 5819) | unread badges, one command per folder tree | no unread badges |
| SPECIAL-USE (RFC 6154) | folder roles | name heuristics |
| MOVE (RFC 6851) | the move control | the control is hidden |
| ESEARCH (RFC 4731) | search result options | plain SEARCH |
| SORT (RFC 5256) | server-side list ordering | client-side ordering |
| UIDPLUS COPYUID | move undo by destination UID | move undo by Message-ID |
| LITERAL-/LITERAL+ (RFC 7888) | non-synchronising literals | synchronising literals |

**The sync-cursor contract.** The envelope cache is keyed by (user, mailbox,
UIDVALIDITY, UID, modseq); rows never outlive their UIDVALIDITY generation, and
a modseq the server's change history no longer covers — history is bounded
server-side (Stalwart keeps 10,000 entries, truncated daily) — yields a full
refetch. That is a normal sync outcome, not an error.

## The submission contract

Implicit TLS on 465 and STARTTLS on 587 are both supported (RFC 8314 §3.3);
`[smtp] tls_mode` chooses. Credentials are never sent over a connection that is
not TLS: the client refuses rather than falling back. The client declares
`SIZE` always and `SMTPUTF8` when the envelope carries an internationalized
mailbox; `BODY=8BITMIME` is declared on every submission to a server that
advertises it (RFC 6152 permits it on any message). Addresses travel exactly
as the user typed them; *comparisons* are normalized to a common form, the
wire is not.

## The browser contract

The markup contract above, plus:

- **Realtime** is one server-sent-event stream per session carrying modseq
  deltas, through the first-party htmx `hx-sse` extension (vendored,
  content-addressed like the core bundle). A reverse proxy must not buffer the
  stream (`X-Accel-Buffering: no` is sent; see [`deployment.md`](deployment.md)).
- **Reminders** deliver over Web Push (RFC 8030/8291/8292, VAPID, `aes128gcm`)
  when VAPID keys are configured; unconfigured, in-page notifications remain
  and nothing degrades silently. Desktop push arrives only while the browser
  process runs — a stated limitation.
- Every surface remains a page without JavaScript.

## Not adopted, with revisit criteria

- **QRESYNC** (RFC 7162 full, incl. VANISHED): go-imap's client half is not
  merged and no mainstream shipped client uses it. Revisit when the library
  ships it; when adopted, `VANISHED` is applied as a deletion *set*, never
  reconciled as a count (the Zimbra over-reporting hazard).
- **IMAP4rev2** (RFC 9051): experimental and off by default in Dovecot 2.4,
  absent in 2.3 and Cyrus. Its ingredients are adopted per capability instead.
  Revisit when the envelope's servers ship it enabled.
- **UTF8=ACCEPT** (RFC 6855): experimental-only on the envelope's servers;
  mUTF-7 stays mandatory. Revisit with IMAP4rev2.
- **OAuth2** (OAUTHBEARER/XOAUTH2): unused with the envelope's passdb. Revisit
  when an operator names an IdP.
- **JMAP**: transfers as design — the sync cursor — not protocol. Revisit if
  `GETJMAPACCESS` ever answers on a target server.
- **COMPRESS, NOTIFY**: server support is disjoint (Stalwart declines both,
  Dovecot ships both); never portable, never promised.

## Deprecation policy

A frozen interface is deprecated before it is removed: the release that deprecates
it says so and warns where it can; it keeps working for at least one further minor
release; it is removed in a major release, never in a minor one. A config key
therefore warns before it goes, a renamed route serves the old path as an alias,
and a column is dropped only after the release that stopped writing it.

## Support envelope

"Supported" means we test this; the rest is best-effort, not a release blocker.
Install and prerequisites: [`deployment.md`](deployment.md).

| Component | Supported | Notes |
| --- | --- | --- |
| Dovecot | 2.3, 2.4 | special-use folders, IDLE, `mail_max_userip_connections` ≥ the connection budget |
| IMAP server extensions | CONDSTORE (RFC 7162), UIDPLUS (RFC 4315) | **Required**, checked at sign-in with a refusal naming the extensions ([ADR-0030](adr/0030-require-condstore-and-uidplus.md)); other servers advertising both are best-effort |
| Postfix | 3.x | submission on 587 with STARTTLS or 465 with implicit TLS |
| Postgres | 14+ | the default backend |
| SQLite | via the CGO-free `modernc.org/sqlite` | **single writer**; one instance, local disk, never a network filesystem |
| Browsers | evergreen, current and previous major | Chrome, Firefox, Safari, Edge |

## How this document is maintained

Reviewed, not tested: no test reads a document
([ADR-0027](adr/0027-documentation-is-generated-or-pruned.md)). Changing what is
frozen, the policy or the envelope needs an ADR; the one generated part is
[`routes.md`](routes.md), which `cmd/docsgen` derives from the router, and
[`README.md`](README.md) places this file in the operator tier.
