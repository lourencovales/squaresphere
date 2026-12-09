# Research: modern client protocol practice (QRESYNC, IMAP4rev2, UTF8, literals, realtime, Web Push, htmx 4 SSE, ID)

Scope: what shipped clients and servers actually do in 2025–2026, for a pre-v2.0 contract rewrite targeting
Dovecot 2.3/2.4. Every claim is cited; mailing-list posts and source files are labelled as such, never as docs.

## Summary

Real implementations converge on IMAP4rev1 plus a per-capability opt-in set: CONDSTORE, UIDPLUS, MOVE, ESEARCH, LIST-EXTENDED/LIST-STATUS, SPECIAL-USE, IDLE, LITERAL- and ID. IMAP4rev2 is real on Stalwart but on Dovecot it is a build-time experiment (2.4 only, off by default, itself requiring the experimental mail-UTF8 build) and is absent from both Dovecot 2.3 and Cyrus's inventory — so "require rev2" cannot be the contract. QRESYNC is niche in shipped clients: Thunderbird's patch is reviewed but unlanded and defaults to disabled, aerc has no QRESYNC at all, and our own library lacks it. UTF8=ACCEPT is new and experimental in 2.4 and absent from 2.3, so mUTF-7 stays mandatory across the whole envelope. In the browser the mainstream transport is server-sent events (Fastmail since 2012, still one EventSource per session from a shared worker in 2024), with WebSocket at Proton; Web Push (RFC 8030/8291/8292) is the only mechanism that wakes a closed page. htmx 4 does ship SSE — as the first-party `hx-sse` extension in a second file, not inside `htmx.min.js` — so our long-poll rationale is half-stale rather than false.

## Findings

### 1. QRESYNC (RFC 7162) — useful, and niche in shipped clients

1. **QRESYNC needs `ENABLE QRESYNC` after auth and adds `VANISHED`/`VANISHED (EARLIER)` so expunges arrive as UIDs** ([RFC 7162](https://www.rfc-editor.org/rfc/rfc7162.txt)). Direct evidence; confidence high.
2. **Thunderbird does not ship it**: patch reviewed (`r=mkmelin`) but gated behind `mail.server.serverX.use_condstore` defaulting to *disabled*, still needing a unit test, bug still `NEW`, author has "no immediate plans". The same bug records the server split — CONDSTORE+QRESYNC: Dovecot, Cyrus, Zimbra, iCloud; CONDSTORE only: Gmail — and that Dovecot, Cyrus and iCloud send `* VANISHED (EARLIER)` inside `SELECT` ([Bug 1747311](https://bugzilla.mozilla.org/show_bug.cgi?id=1747311)). Direct evidence; high on status, medium that current releases still lack it.
3. **aerc implements only "IDLE, SORT, THREAD, LIST-STATUS, X-GM-EXT-1"** — no QRESYNC, no CONDSTORE ([aerc-imap(5)](https://man.archlinux.org/man/aerc-imap.5.en)). Direct evidence; high.
4. **Our library cannot do it**: go-imap's matrix lists QRESYNC client ✗ / server ✗, and the open client PR #757 deliberately omits the `SELECT (QRESYNC …)` parameter ([issue 533](https://github.com/emersion/go-imap/issues/533), [PR 757](https://github.com/emersion/go-imap/pull/757)). Direct evidence; high.
5. **The interop hazard is over-reporting, not absence**: Zimbra's `VANISHED (EARLIER)` can list far more UIDs than were expunged, so VIDs must be applied as a deletion set, never reconciled as a count ([Bug 1747311 comment 4](https://bugzilla.mozilla.org/show_bug.cgi?id=1747311)). Direct evidence for Zimbra; medium when generalised.

→ **for webmail:** keep CONDSTORE+UIDPLUS as the login requirement (ADR-0030 stands) and make QRESYNC optional. Requiring it fails on Gmail-class servers, matches no mainstream client, and needs a library patch first.

### 2. IMAP4rev2 (RFC 9051) — a Stalwart feature, an opt-in experiment on Dovecot

6. **Dovecot 2.4 exposes rev2 only when built with `--enable-experimental-imap4rev2` *and* configured with `imap4rev2_enabled=yes`**, and that flag requires the `--enable-experimental-mail-utf8` build option ([Dovecot 2.4.5 installation](https://doc.dovecot.org/2.4.5/installation/installation.html), [v2.4.5 release mail](https://dovecot.org/mailman3/archives/list/dovecot-news@dovecot.org/thread/D7FJQODYCY23BG3FWUZXCJRCLCPT7RZT/)). Direct evidence; high.
7. **rev2 arrived in the 2.4 series (2.4.2), so Dovecot 2.3 does not have it** ([2.4.2 coverage](https://linuxiac.com/dovecot-2-4-secure-imap-server-adds-experimental-imap4rev2-support/), secondary; plus the 2.4-only configure flag). Interpretation; medium-high.
8. **Dovecot's 2.4.5 RFC inventory omits RFC 9051 while listing the rev2-era set**: ESEARCH (4731), SEARCHRES (5182), LIST-EXTENDED (5258), CONTEXTS (5267, partial), STATUS-in-LIST (5819), STATUS=SIZE (8438), MOVE (6851), UNSELECT (3691), QRESYNC (7162), LITERAL- (7888), ID (2971) ([Dovecot RFCs](https://doc.dovecot.org/latest/core/summaries/rfc.html)). Direct evidence; high.
9. **Stalwart claims full IMAP4rev2 with rev1 fallback; Cyrus 3.8's inventory has no RFC 9051** and files 7162, 7888 and 6855 under "RFC Wishlist" ([Stalwart IMAP](https://www.stalw.art/docs/email/imap/), [Cyrus RFCs](https://www.cyrusimap.org/3.8/imap/rfc-support.html)). Direct evidence; high.
10. **Client support is thin**: a list participant reports "the predominant mail clients (evolution, fairemail on android and apple email on macos/ios) don't appear to have IMAP4rev2 support" ([dovecot list, Jan 2026](https://dovecot.org/mailman3/archives/list/dovecot@dovecot.org/message/SEJNYPHBMGID7HDOSRQ5UOMWGJKMDIBH/)). Direct quotation, no method shown; low-medium.

→ **for webmail:** do not require rev2. Adopt its ingredients per capability, in payoff order — ESEARCH return options for list counters, `LIST-EXTENDED`+`LIST-STATUS` to collapse `LIST`+`STATUS`, `STATUS=SIZE`, `MOVE`, `UNSELECT` — each advertised separately by 2.3 *and* 2.4, so one code path covers the envelope.

### 3. UTF8=ACCEPT (RFC 6855) and EAI — experimental on 2.4, absent on 2.3

11. **"Experimental SMTPUTF8 and IMAP UTF8=ACCEPT support has been added. Needs `--enable-experimental-mail-utf8` configure option and `mail_utf8_extensions=yes` setting"** ([Dovecot v2.4.0 release mail](https://dovecot.org/mailman3/archives/list/dovecot-news%40dovecot.org/thread/UYNR6GBP25XEGFCS633SWPR4HXV3NSS3/)). Direct evidence; high.
12. **The switch exists because the feature is unfinished**: the maintainer says it can be disabled "in case it does not work correctly", that "eventually this setting will go away", and that CE packages are built with support enabled ([dovecot list, Jan 2026](https://dovecot.org/mailman3/archives/list/dovecot@dovecot.org/thread/DQXHSN7ZJCSW34VHHAB7JDW3JGSELR2B/)). Direct evidence (maintainer); high.
13. **Enabling UTF8 mailbox naming has a client-visible cost**: with `mail_utf8_extensions=yes`, Outlook is reported to see mUTF-7-encoded folder names ([thread "mail_utf8_extensions and IMAP Folder Naming"](https://dovecot.org/mailman3/archives/list/dovecot@dovecot.org/thread/IL7VBH3L7ORH5OXZNWYQKSDNR44VDIHF/)). Direct evidence of a report, thread body not fully read; low-medium.
14. **UTF8=ACCEPT is absent from Dovecot's 2.4.5 RFC inventory (no 6855)**; go-imap marks 6855 client ✓ / server ✓ and the newer UTF8 work (RFC 9755) ✗/✗ ([Dovecot RFCs](https://doc.dovecot.org/latest/core/summaries/rfc.html), [go-imap issue 533](https://github.com/emersion/go-imap/issues/533)). Direct evidence; high.

→ **for webmail:** the gain is two things only — non-ASCII mailbox names and non-ASCII SEARCH strings — and only on a 2.4 built with the experimental flag. Keep the mUTF-7 codec mandatory and UTF8=ACCEPT opportunistic; EAI at submission is a separate switch needing Postfix `SMTPUTF8` and the `MAIL FROM` parameter.

### 4. LITERAL+ / LITERAL- (RFC 7888) — free latency, nothing user-visible

15. **Dovecot has shipped LITERAL- since 2.2.25 as `imap_literal_minus` (default `no`)**, described as "Enable IMAP LITERAL- extension (replaces LITERAL+)?"; 2.4's RFC list carries both 2088 and 7888, and go-imap supports `LITERAL-` client-side ([Dovecot 2.3 core settings](https://doc.dovecot.org/2.3/settings/core/), [Dovecot RFCs](https://doc.dovecot.org/latest/core/summaries/rfc.html), [go-imap issue 533](https://github.com/emersion/go-imap/issues/533)). Direct evidence; high.
16. **The win is one fewer round trip per literal** (`APPEND`, SEARCH keys, `LOGIN`) wherever the server advertises it. Interpretation of the RFC's purpose; medium.

→ **for webmail:** never a requirement or login check, since nothing client-visible improves — but using non-synchronising literals when advertised is free upload latency on large `APPEND`s, decided per command.

### 5. Realtime transport — SSE is what a modern webmail does

17. **Fastmail has pushed instant new-mail notifications over SSE since 2012**, choosing it over WebSockets for browser support ([Fastmail blog, 2012](https://www.fastmail.com/blog/building-the-new-ajax-mail-ui-part-1-instant-notifications-of-new-emails-via-eventsourceserver-sent-events/)). Direct evidence; high, but dated — see 18.
18. **In 2024 it is still an EventSource**: "a persistent EventSource push connection while the app is open", moved from the service worker to a shared worker because the service worker is short-lived ([Fastmail blog, Dec 2024](https://www.fastmail.com/blog/offline-architecture/)). Direct evidence; high.
19. **The payload is a *modseq*, not content** — `event: push` with `data: {"mailModSeq":…,"calendarModSeq":…}` — and the client then fetches only what changed, explicitly tied to RFC 7162 modseqs ([Fastmail blog, 2014](https://www.fastmail.com/blog/dec-3-push-it-real-good/)). Direct evidence; high.
20. **Proton's web clients use a WebSocket transport with heartbeats and an event controller** (`Realtime/WebsocketConnection.ts`, `RealtimeController.ts`) ([ProtonMail/WebClients](https://github.com/ProtonMail/WebClients/blob/main/packages/docs-core/lib/Realtime/WebsocketConnection.ts)). Source code, no design doc read; medium-high.
21. **Zimbra's web client is described in its own forums as long-polling** (`NoOpRequest` with Jetty continuation) ([Zimbra forums](https://forums.zimbra.org/viewtopic.php?t=2740)) — 2009–2010 forum text, not documentation; low.

→ **for webmail:** re-argue the long poll on merits (proxy buffering, per-user connection cost, the 25 s hold), not on "the bundle has no SSE". Fastmail's modseq-only payload (19) is the strongest precedent: send `HighestModSeq` deltas and let the existing cache diff do the rendering.

### 6. Web Push (RFC 8030/8291/8292) — the only answer for a closed page

22. **A subscription needs `userVisibleOnly: true` and, in Chrome, `applicationServerKey`** — an ECDSA P-256 public key, *not* the ECDH encryption key — after which messages must use VAPID (a JWT signed with the matching private key); the subscription carries a per-subscription endpoint plus `p256dh`/`auth` values to encrypt to ([MDN PushManager.subscribe()](https://developer.mozilla.org/en-US/docs/Web/API/PushManager/subscribe), [MDN PushSubscription](https://developer.mozilla.org/en-US/docs/Web/API/PushSubscription)). Direct evidence; high.
23. **Payloads use `aes128gcm` (RFC 8291 / 8188), which user agents must support**; VAPID is RFC 8292 and delivery RFC 8030 ([MDN supportedContentEncodings](https://developer.mozilla.org/en-US/docs/Web/API/PushManager/supportedContentEncodings_static), [RFC 8291](https://www.rfc-editor.org/rfc/rfc8291), [RFC 8292](https://www.rfc-editor.org/rfc/rfc8292), [RFC 8030](https://www.rfc-editor.org/rfc/rfc8030)). Direct evidence; high.
24. **Desktop caveat: "if Chrome isn't running, push messages won't be received"**, unlike Android/ChromeOS ([Chrome for Developers, 2015](https://developer.chrome.com/blog/push-notifications-on-the-open-web)). Direct evidence but 2015-dated; medium, freshness not re-verified.

→ **for webmail:** this is the only mechanism that can fire a calendar reminder with the tab closed, and the cost here is small: a VAPID keypair in config, a `push_subscription(user, endpoint, p256dh, auth, ua)` table, one encrypted POST per due reminder, pruning on 404/410. Keep the service worker; make notifications push-triggered.

### 7. htmx 4.x SSE — present, first-party, but not inside `htmx.min.js`

25. **In htmx 4.0.2 SSE is the `hx-sse` *extension***: install is two script tags (`htmx.min.js`, then `dist/ext/hx-sse.min.js`); usage is `hx-sse:connect`/`hx-sse:close`; it enhances ordinary `hx-get`/`hx-post` so a `text/event-stream` response streams swaps ([hx-sse docs](https://four.htmx.org/extensions/hx-sse/)). Direct evidence; high.
26. **It is built on `fetch()` + `ReadableStream` rather than `EventSource`** (so any method/headers), with `Last-Event-ID` replay, exponential reconnect with jitter, and `sse.pauseOnBackground` defaulting to `true` for `hx-sse:connect` ([hx-sse docs](https://four.htmx.org/extensions/hx-sse/)). Direct evidence; high.
27. **Extensions ship separately, but `htmax.js` pre-bundles most of them**, and the docs list `hx-sse`/`hx-ws`/`hx-multipart` as shipping with htmx, recommending SSE as "our default recommendation for streaming responses" ([htmx docs](https://four.htmx.org/docs/)). Direct evidence; high.

→ **for webmail:** the rationale is stale in substance, true only by accident — the bare `htmx.min.js` we vendored has no SSE, but htmx 4 ships a maintained first-party SSE extension built for exactly this pattern with replay semantics better than hand-rolled polling. Honest cost: one extra vendored file (or `htmax.js`).

### 8. Login-time practice: ID, and OAuth2's actual role

28. **Dovecot logs client identity from RFC 2971 `ID` via `imap_id_log`** (e.g. `ID sent: name=Thunderbird, version=52.7.0`), but "not all clients send IMAP ID commands" and some send it only after authenticating ([dovecot list 2018](https://dovecot.org/mailman3/archives/list/dovecot@dovecot.org/thread/LNJKIC2X2EG3DO73HBBHH2ISKQIR6GUH/), [dovecot list 2024](https://dovecot.org/mailman3/archives/list/dovecot@dovecot.org/message/QBBGPVXLIZIB6IJ65NUSXF3HKL5JT5DK/)). Direct evidence; high.
29. **Dovecot supports `ID` and both OAuth SASL families** (`XOAUTH2`, RFC 7628 OAUTHBEARER); aerc exposes `imaps+oauthbearer`/`imaps+xoauth2` beside PLAIN/LOGIN ([Dovecot RFCs](https://doc.dovecot.org/latest/core/summaries/rfc.html), [aerc-imap(5)](https://man.archlinux.org/man/aerc-imap.5.en)). Direct evidence; high.
30. **go-imap marks `ID` client-only (✓/✗)**, so sending it needs no library change ([go-imap issue 533](https://github.com/emersion/go-imap/issues/533)). Direct evidence; high.

→ **for webmail:** send `ID` right after login, naming *this* client in `name`/`version`/`vendor` — one round trip, and the only way an operator can tell our sessions from Thunderbird's in `imap_id_log`. Do not build the contract around OAuth2: with a Postgres passdb it is unused, and requiring it would bind us to an IdP we lack.

## Contradictions

- **Cyrus vs QRESYNC.** Thunderbird's implementer lists Cyrus as CONDSTORE+QRESYNC and Cyrus claims 4551/5161/5162 — yet RFC 7162 sits under Cyrus's "RFC Wishlist" beside 6855 and 7888. Reading: Cyrus implements the pre-7162 split, not the revised document. Recorded, not resolved ([TB 1747311](https://bugzilla.mozilla.org/show_bug.cgi?id=1747311), [Cyrus RFCs](https://www.cyrusimap.org/3.8/imap/rfc-support.html)).
- **Dovecot rev2 readiness.** The code exists from 2.4.2, but behind a build flag, a config switch and a hard dependency on the also-experimental UTF8 build — so a packaged 2.4 (built with UTF8) may advertise rev2 while a hand-built one will not.
- **Yahoo.** A list comment cites Yahoo documenting CONDSTORE+QRESYNC; Thunderbird's developer checked his own `CAPABILITY` and saw neither, calling the page "mainly just a proposal". Unresolved.

## What I did not verify

- No `CAPABILITY` capture from a live Dovecot 2.3 or 2.4; §2 rests on docs and mailing lists.
- Gmail's browser transport: no first-party source found. Google's only documented mechanism is Pub/Sub push for the Gmail API — a server-to-server webhook that does not answer the browser question.
- Google Calendar's and Fastmail's browser-notification transport: no first-party documentation of whether reminders use Web Push, an in-page timer, or both. "Web Push is the standard answer" rests on the API's capabilities (22–24), not on a published vendor design.
- K-9/Thunderbird-Android and Apple Mail QRESYNC/rev2 support: not checked; only aerc and desktop Thunderbird were.
- RFC 9755 was not read; I only report go-imap's ✗ entries for it.
- Chrome's current desktop push behaviour (24) rests on a 2015 post, and htmx 4's `hx-sse` behind a buffering reverse proxy (`X-Accel-Buffering`, HTTP/1.1 vs h2) is untested.
- Zimbra's long-poll description (21) is forum text from 2009–2010.

## Sources

- Kept: [Dovecot RFC inventory 2.4.5](https://doc.dovecot.org/latest/core/summaries/rfc.html) — decisive: what Dovecot 2.4 claims, and what it omits (9051, 6855).
- Kept: [Dovecot 2.4.5 installation](https://doc.dovecot.org/2.4.5/installation/installation.html) and the [v2.4.0 release mail](https://dovecot.org/mailman3/archives/list/dovecot-news%40dovecot.org/thread/UYNR6GBP25XEGFCS633SWPR4HXV3NSS3/) — rev2 and mail-UTF8 are build-time experiments, and UTF8=ACCEPT dates to 2.4.
- Kept: [Cyrus RFC support](https://www.cyrusimap.org/3.8/imap/rfc-support.html) — supported vs wishlist split.
- Kept: [go-imap issue 533](https://github.com/emersion/go-imap/issues/533) — the library's own matrix; bounds what the contract can ask for.
- Kept: [Bug 1747311](https://bugzilla.mozilla.org/show_bug.cgi?id=1747311) — the only detailed public record of QRESYNC interop against Dovecot/Cyrus/Zimbra/iCloud/Gmail.
- Kept: [aerc-imap(5)](https://man.archlinux.org/man/aerc-imap.5.en) — a maintained client's real extension list.
- Kept: [hx-sse docs](https://four.htmx.org/extensions/hx-sse/), [htmx docs](https://four.htmx.org/docs/) — settles the SSE question, including install shape and replay.
- Kept: Fastmail [2012](https://www.fastmail.com/blog/building-the-new-ajax-mail-ui-part-1-instant-notifications-of-new-emails-via-eventsourceserver-sent-events/), [2014](https://www.fastmail.com/blog/dec-3-push-it-real-good/), [2024](https://www.fastmail.com/blog/offline-architecture/) — same transport for twelve years, plus the modseq-payload precedent.
- Kept: [MDN subscribe()](https://developer.mozilla.org/en-US/docs/Web/API/PushManager/subscribe), [MDN PushSubscription](https://developer.mozilla.org/en-US/docs/Web/API/PushSubscription) — Web Push's server-side requirements; [ProtonMail/WebClients](https://github.com/ProtonMail/WebClients/blob/main/packages/docs-core/lib/Realtime/WebsocketConnection.ts) — WebSocket transport, from source.
- Rejected: linuxiac / linuxtoday Dovecot summaries (secondary rewrites of release mails read directly); generic Web Push tutorials and Reddit threads (no primary value); [Zimbra forums](https://forums.zimbra.org/viewtopic.php?t=2740) deprioritized to a low-confidence aside.

## Next steps

1. Capture `CAPABILITY` from a real Dovecot 2.3 and a packaged 2.4 for the same account and walk our login path against both — turns §2 and §3 from documentation into evidence.
2. Decide SSE on operational grounds (proxy buffering, one EventSource per user alongside 29-minute IDLE churn) before rewriting the realtime section of the contract.
3. Prototype Web Push with one VAPID keypair and a subscription table behind a flag; measure a reminder with the tab closed.
