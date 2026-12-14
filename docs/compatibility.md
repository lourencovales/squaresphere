# Compatibility and support policy

What a deployment can rely on at v2.0: what is frozen, how it may change, and
what is tested.

## What is frozen

- **The configuration key surface.** [`configuration.md`](configuration.md) lists
  every key and default. Unknown keys are rejected at startup, so removing a key
  breaks a boot rather than defaulting silently.
- **The route families.** [`routes.md`](routes.md) lists every registered route
  and whether it needs a session. Adding a route is additive; moving one is a
  deprecation.
- **The markup contract**, below — the only markup promised at all.
- **The mail-server, submission and browser contracts**, below: required
  extensions, and for every probed extension what it buys and what degrades.

## The markup contract

Every HTML surface is one document on every entry path — a click, a typed URL, a
reload, a no-JS load, Back, an htmx region swap, a history restore. Held exactly
once: `main#main`, `header.app-bar`, `footer.app-footer`, and no id twice.
`GET /login` and `GET /leave` draw no bar or footer and are otherwise under the
same rule. The swap sites named in `hx-select` with `outerHTML` are contract too:
`#message-list`, `#mail-pane`, `#contacts-list` — never `#main`.

The bar's four destinations are contract: **Mail, Calendar, Contacts, Settings**.

Every other id, class, attribute, element order, template name and all styling is
**not** contract; changing a selector or destination above is a decision, not an
edit.

## The mail-server contract

**Required at sign-in:** CONDSTORE (RFC 7162) and UIDPLUS (RFC 4315). A server
lacking either is refused with a message naming the extensions.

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

The envelope cache is keyed by (user, mailbox, UIDVALIDITY, UID, modseq). Rows
never outlive their UIDVALIDITY generation, and a modseq the server's change
history no longer covers triggers a full refetch — a normal sync outcome, not an
error.

## The submission contract

Implicit TLS on 465 and STARTTLS on 587 are both supported (RFC 8314 §3.3);
`[smtp] tls_mode` chooses. Credentials are never sent over a connection that is
not TLS: the client refuses rather than falling back. The client declares `SIZE`
and, when the envelope carries an internationalized mailbox, `SMTPUTF8`;
`BODY=8BITMIME` is declared to servers that advertise it. Addresses travel
exactly as typed; comparisons are normalized, the wire is not.

## The browser contract

The markup contract above, plus:

- **Realtime** is one server-sent-event stream per session carrying modseq
  deltas. A reverse proxy must not buffer the stream (`X-Accel-Buffering: no` is
  sent; see [`deployment.md`](deployment.md)).
- **Reminders** deliver over Web Push (RFC 8030/8291/8292, `aes128gcm`) when
  VAPID keys are configured; unconfigured, in-page notifications remain. Desktop
  push arrives only while the browser process runs.
- Every surface remains a page without JavaScript.

## Not adopted

- **QRESYNC** (RFC 7162 full, including VANISHED): no supported client needs it
  yet. When adopted, `VANISHED` is applied as a deletion set, never reconciled
  as a count.
- **IMAP4rev2** (RFC 9051): experimental and off by default in Dovecot 2.4,
  absent in 2.3 and Cyrus. Its ingredients are adopted per capability instead.
- **UTF8=ACCEPT** (RFC 6855): not enabled on target servers; mUTF-7 stays
  mandatory.
- **OAuth2** (OAUTHBEARER/XOAUTH2): not used with mail-server passdb; revisit
  when an operator names an IdP.
- **JMAP**: not implemented.
- **COMPRESS, NOTIFY**: server support is disjoint; never portable, never
  promised.

## Deprecation policy

A frozen interface is deprecated before it is removed: the release that deprecates
it says so and warns where it can; it keeps working for at least one further minor
release; it is removed in a major release, never in a minor one. A config key
therefore warns before it goes, a renamed route serves the old path as an alias,
and a column is dropped only after the release that stopped writing it.

## Support envelope

"Supported" means this is tested; the rest is best-effort, not a release blocker.

| Component | Supported | Notes |
| --- | --- | --- |
| Dovecot | 2.3, 2.4 | special-use folders, IDLE, `mail_max_userip_connections` ≥ the connection budget |
| IMAP server extensions | CONDSTORE (RFC 7162), UIDPLUS (RFC 4315) | **Required**, checked at sign-in with a refusal naming the extensions; other servers advertising both are best-effort |
| Postfix | 3.x | submission on 587 with STARTTLS or 465 with implicit TLS |
| Postgres | 14+ | the default backend |
| SQLite | via the CGO-free `modernc.org/sqlite` | **single writer**; one instance, local disk, never a network filesystem |
| Browsers | evergreen, current and previous major | Chrome, Firefox, Safari, Edge |
