# Research: In-process protocol fakes for hermetic CI (ticket 23)

> Also recorded (byte-identical) at the run's authoritative artifact path:
> `…/subagent-artifacts/outputs/27730939-…/research.md`.

## Summary

A hermetic in-process fake tier is **mostly achievable**, but it falls short of the full
"critical protocol path" set. `github.com/emersion/go-imap/v2`'s `imapmemserver` covers
**IDLE, UIDPLUS `UID EXPUNGE` (when UIDPLUS is enabled), SASL `PLAIN`, LIST-STATUS/ESEARCH,
APPEND/COPY/MOVE, NAMESPACE, and the full FETCH/BODYSTRUCTURE/SEARCH surface**, so auth, pool,
IDLE delivery, initial/incremental sync, deletes, search, drafts/Sent append, attachments, and the
sanitization suite can run hermetically. Three named paths are **not** covered: **CONDSTORE
`CHANGEDSINCE`** (no server-side CONDSTORE exists in the pinned `beta.8` at all),
**QUOTA** (no QUOTA support anywhere in `imapserver`), and **true `LIST (SPECIAL-USE)`
attribute discovery** (the protocol plumbing exists but the fake has no public way to tag a
mailbox with a special-use attribute). The send path has **no ready-made in-process SMTP
submission server**, but `emersion/go-smtp` lets you build a ~60-line in-memory backend
that runs in-process with STARTTLS + AUTH. Recommendation: run everything except
CONDSTORE-CHANGEDSINCE, QUOTA, and true special-use discovery hermetically in CI; keep those
three in the real-stack pre-release suite.

## Findings

### A. IMAP — what `imapmemserver` (pinned `v2.0.0-beta.8`) actually covers

The fake is two layers: `imapserver` (protocol/routing/capabilities) and
`imapmemserver` (the in-memory backend). Both matter. Capabilities are **caller-controlled** via
`imapserver.Options.Caps` — the backend only backs a subset.

1. **IDLE — SUPPORTED.**
   **Claim:** IDLE works: `imapserver` always advertises `IDLE` for IMAP4rev1 (and it is mandatory
   in IMAP4rev2); `imapmemserver` implements `Idle`/`Poll` via a `MailboxTracker`, and APPEND /
   STORE / EXPUNGE queue unilateral `EXISTS` / `EXPUNGE` / flag updates to the tracker.
   **Sources:** [imapserver/capability.go](https://raw.githubusercontent.com/emersion/go-imap/v2/imapserver/capability.go) (always-on IDLE block);
   [imapmemserver/mailbox.go](https://raw.githubusercontent.com/emersion/go-imap/v2.0.0-beta.8/imapserver/imapmemserver/mailbox.go) (`Idle`/`Poll`, `QueueNumMessages`/`QueueExpunge`/`QueueMessageFlags`);
   [imapmemserver/session.go](https://raw.githubusercontent.com/emersion/go-imap/v2/imapserver/imapmemserver/session.go) (`UserSession.Idle`).
   **Support:** direct evidence. **Confidence:** high.

2. **CONDSTORE `CHANGEDSINCE` — ABSENT. Not available in the fake.**
   **Claim:** There is **no server-side CONDSTORE** in the pinned release. `imapserver`'s
   capability list never adds `CONDSTORE`; `FetchResponseWriter` has no `MODSEQ` writer;
   `imap.SelectData`/`selectDataLocked()` carry no `HIGHESTMODSEQ`; and the FETCH parser
   (`handleFetch`) accepts only `numSet` + a FETCH-attribute list — it does not parse the
   `(CHANGEDSINCE …)` modifier, so a client sending it would get a client-bug/BAD response.
   The `Session` interface has no `ChangedSince`/modseq parameter at all. Server support is an
   **open upstream issue** (#690, "imapserver: Add CONDSTORE and QRESYNC extension support",
   opened Jun 2025, still open) with an unmerged PR.
   **Sources:** [imapserver/capability.go](https://raw.githubusercontent.com/emersion/go-imap/v2/imapserver/capability.go);
   [imapserver/fetch.go](https://raw.githubusercontent.com/emersion/go-imap/v2.0.0-beta.8/imapserver/fetch.go) (`handleFetch`, no ChangedSince/VANISHED);
   [imapserver/session.go](https://raw.githubusercontent.com/emersion/go-imap/v2.0.0-beta.8/imapserver/session.go) (`Session` interface);
   [go-imap issue #690](https://gitmemories.com/emersion/go-imap/issues/690).
   **Support:** direct evidence. **Confidence:** high.
   *Note:* the **client** does support `FetchOptions.ChangedSince` (pkg.go.dev lists
   `ChangedSince uint64 // requires CONDSTORE`), so the mismatch is server-side only.
   The ticket's incremental-sync path therefore cannot be exercised against `imapmemserver`.

3. **`UID EXPUNGE` (UIDPLUS) — SUPPORTED (enable UIDPLUS).**
   **Claim:** `imapserver` advertises `UIDPLUS` when `Options.Caps` includes it, and
   `imapmemserver.Mailbox.Expunge(w, uids)` honours the UID set (only expunges `\Deleted`
   messages whose UID is contained). So `STORE \Deleted` + `UID EXPUNGE` is testable.
   **Sources:** [imapserver/capability.go](https://raw.githubusercontent.com/emersion/go-imap/v2/imapserver/capability.go);
   [imapmemserver/mailbox.go `Expunge`](https://raw.githubusercontent.com/emersion/go-imap/v2.0.0-beta.8/imapserver/imapmemserver/mailbox.go).
   **Support:** direct evidence. **Confidence:** high. *(Caveat: the harness must set
   `imap.CapUIDPlus` in `Caps`; the minimal `cmd/imapmemserver` example does not enable it.)*

4. **`LIST (SPECIAL-USE)` — PARTIAL / effectively not testable for attributes.**
   **Claim:** The protocol layer is implemented (`Mailbox.list` handles `SelectSpecialUse`,
   `ReturnSpecialUse`, and `ReturnStatus`; `imapserver` advertises `SPECIAL-USE` when
   `imap.CapSpecialUse` is in `Caps`). **But the fake provides no public API to assign a
   special-use attribute to a mailbox:** `NewMailbox(name, uidValidity)` takes no attributes,
   the `specialUse` field has no setter, and `User.Create(name, options)` **discards
   `options`** (including `CreateOptions.SpecialUse`). Result: every fake mailbox reports *no*
   special-use attribute, so the client's special-use discovery returns none and silently falls
   back to name heuristics — which is not the same code path the real Dovecot server exercises.
   **Sources:** [imapmemserver/mailbox.go](https://raw.githubusercontent.com/emersion/go-imap/v2.0.0-beta.8/imapserver/imapmemserver/mailbox.go) (`NewMailbox`, `list`, unexported `specialUse`);
   [imapmemserver/user.go](https://raw.githubusercontent.com/emersion/go-imap/v2.0.0-beta.8/imapserver/imapmemserver/user.go) (`Create` ignores `options`);
   [imapmemserver package index](https://pkg.go.dev/github.com/emersion/go-imap/v2/imapserver/imapmemserver) (no `SetSpecialUse`).
   **Support:** direct evidence. **Confidence:** medium-high.
   **Flag / contradiction:** the shipped example `cmd/imapmemserver/main.go` *passes*
   `imap.CreateOptions{SpecialUse: …}` for Drafts/Sent/Trash/etc., implying the author expected
   `Create` to honour it. Since the pinned source shows it does not, this looks like an upstream
   bug or a doc/example drift — **worth a 5-line local verification** before designing around it.
   Either way, do not rely on the fake to prove special-use discovery.

5. **QUOTA — ABSENT. Not available in the fake (and not on the real server either).**
   **Claim:** `imapserver` has no QUOTA support: no `SessionQuota`/`GetQuotaRoot` handler, and
   `QUOTA` never appears in the capability list. There is no quota concept in `imapmemserver`.
   `go-imap`'s QUOTA lives historically in the separate `go-imap-quota` extension project, not in
   the core server. Note the project itself records that **the provided server does not advertise
   QUOTA** (BLUEPRINT §1.5), and the v0.2 goal is to exercise QUOTA against a live
   QUOTA-capable server — so QUOTA tests must stay on the real-stack suite regardless.
   **Sources:** [imapserver/capability.go](https://raw.githubusercontent.com/emersion/go-imap/v2/imapserver/capability.go) (no QUOTA);
   [imapserver/session.go](https://raw.githubusercontent.com/emersion/go-imap/v2.0.0-beta.8/imapserver/session.go) (no quota interface);
   [docs/BLUEPRINT.md §1.5](../../BLUEPRINT.md) (QUOTA absent on provided server).
   **Support:** direct evidence. **Confidence:** high.

6. **SASL `PLAIN` — SUPPORTED. SASL `LOGIN` — not advertised by default (small shim needed).**
   **Claim:** `imapserver`'s `availableCaps` always offers `AUTH=PLAIN` (plus `SASL-IR`) unless the
   session implements `SessionSASL`, in which case it uses the session's mechanism list.
   `imapmemserver.UserSession` implements neither `AuthenticateMechanisms` nor `Authenticate`,
   so only `AUTH=PLAIN` is advertised; `AUTH=LOGIN` would require wrapping the session in a type
   that implements `imapserver.SessionSASL` (using `go-sasl`). `go-sasl` ships only a LOGIN
   *client* (`NewLoginClient`); the server-side LOGIN mechanism is not shipped and would be a
   ~20-line implementation.
   **Sources:** [imapserver/capability.go](https://raw.githubusercontent.com/emersion/go-imap/v2/imapserver/capability.go) (`mechs := []string{"PLAIN"}`, `SessionSASL`);
   [imapserver/session.go](https://raw.githubusercontent.com/emersion/go-imap/v2.0.0-beta.8/imapserver/session.go) (`SessionSASL`);
   [imapmemserver/user.go `Login`](https://raw.githubusercontent.com/emersion/go-imap/v2.0.0-beta.8/imapserver/imapmemserver/user.go);
   [go-sasl/login.go](https://raw.githubusercontent.com/emersion/go-sasl/master/login.go) (client only).
   **Support:** direct evidence. **Confidence:** high. *(The primary path the wrapper uses — SASL
   PLAIN — is fully covered; only the LOGIN fallback needs the shim.)*

7. **Other paths exercised by the client that the fake also backs.**
   **Claim:** `imapmemserver` implements SELECT/EXAMINE, STATUS, APPEND (with UID returned),
   COPY, MOVE, NAMESPACE, SUBSCRIBE/UNSUBSCRIBE, SEARCH (flags, date, size, header/body/text,
   NOT/OR, UID/seq), FETCH including `BODY.PEEK[HEADER.FIELDS …]`, `BODYSTRUCTURE`, and
   `BODY.PEEK[<part>]` slicing. `User.Create` bumps `prevUidValidity`, so **delete + re-create
   simulates a UIDVALIDITY change** for the cache-wipe test. `imapserver` supports STARTTLS
   (`Options.TLSConfig`) and `InsecureAuth` for a plain-loopback test connection.
   **Sources:** [imapmemserver/mailbox.go](https://raw.githubusercontent.com/emersion/go-imap/v2.0.0-beta.8/imapserver/imapmemserver/mailbox.go);
   [imapmemserver/message.go](https://raw.githubusercontent.com/emersion/go-imap/v2.0.0-beta.8/imapserver/imapmemserver/message.go);
   [imapmemserver/user.go](https://raw.githubusercontent.com/emersion/go-imap/v2.0.0-beta.8/imapserver/imapmemserver/user.go);
   [imapserver/server.go](https://raw.githubusercontent.com/emersion/go-imap/v2/imapserver/server.go) (`TLSConfig`, `InsecureAuth`).
   **Support:** direct evidence. **Confidence:** high.

### B. SMTP submission server for the send path

8. **No ready-made in-process submission server; build a small one (feasible).**
   **Claim:** `emersion/go-smtp` ships a full `Server` (STARTTLS via `TLSConfig`, AUTH via the
   session, PIPELINING, size limits) but **no built-in in-memory backend** — you implement
   `smtp.Backend` (`NewSession`) returning an `smtp.Session` (`Mail`, `Rcpt`, `Data`, `Reset`,
   `Logout`); add `AuthSession` (`AuthMechanisms`, `Auth`) for AUTH PLAIN/LOGIN. That is a
   ~50–60 line fake that captures `MAIL FROM`/`RCPT TO`/`DATA`, runs fully in-process, and is
   enough to cover the compose→SMTP client path. `go-smtp` explicitly advertises STARTTLS + AUTH
   support for servers.
   **Sources:** [go-smtp/backend.go](https://raw.githubusercontent.com/emersion/go-smtp/master/backend.go) (`Backend`, `Session`, `AuthSession`);
   [go-smtp/server.go](https://raw.githubusercontent.com/emersion/go-smtp/master/server.go) (`Server.TLSConfig`, limits);
   [go-smtp README (pkg.go.dev)](https://pkg.go.dev/github.com/emersion/go-smtp).
   **Support:** direct evidence. **Confidence:** high.
   **Missing evidence:** whether this project's send tests need `smtp.Size`/`MaxMessageBytes`
   rejection semantics — the fake must reproduce those if the test asserts 4xx/5xx mapping.

### C. Recommended split (feeds the implementation ticket)

**Hermetic CI (`go test ./...`, no external services) — can move to fakes:**
- Auth: SASL PLAIN login, bad-password rejection, logout (SASL LOGIN only with a session shim).
- Pool: reuse (dial-count), reconnect + re-SELECT, cap enforcement, UIDVALIDITY-change signal.
- IDLE delivery: second connection APPENDs → EXISTS reaches the watcher; flag/EXPUNGE events.
- Initial sync + pagination: batched `UID FETCH` (headers/BODYSTRUCTURE/flags/INTERNALDATE/size),
  page_size+1 lookahead, cold vs warm (IMAP-fetch-count assertion).
- Incremental sync: flag changes via second client (using `FETCH FLAGS` / `UID SEARCH`, **not**
  CHANGEDSINCE), new-mail append, deletes via `STORE \Deleted` + `UID EXPUNGE`.
- Search (SEARCH/ESEARCH), drafts + Sent copy via APPEND, attachments via `BODY.PEEK[part]`.
- Send: compose writer → `go-smtp` client → in-process capture backend (STARTTLS + AUTH PLAIN).
- MIME parse / robustness / sanitize / render-cache — already pure unit, no server.

**Real-stack pre-release suite (`tests/integration`, provided Dovecot/Postfix) — must stay real:**
- **CONDSTORE `CHANGEDSINCE`** (and any QRESYNC/VANISHED) — no fake support.
- **QUOTA** — no fake support (and provided server lacks it; needs a QUOTA-capable host).
- **True `LIST (SPECIAL-USE)` attribute discovery** — fake cannot set attributes.
- Real TLS handshake semantics (implicit 993 / STARTTLS 587), Postfix relay + relay-denied and
  size rejection, real deliverability (recipient INBOX), Dovecot quirks (unsolicited updates,
  disconnects, `Still here`), UIDVALIDITY behaviour under real conditions, and
  10k-message / throughput benchmarks.

### D. Fake harness shape (proposed)

- Package `internal/imaptest` (or `internal/testutil/fakes`): a `StartIMAP(t)` helper that builds
  `imapmemserver.New()`, seeds users (`NewUser`, `Create`, `Subscribe`, `Append`), and runs
  `imapserver.New(&imapserver.Options{ NewSession: memServer.NewSession, InsecureAuth: true,
  Caps: imap.CapSet{ IMAP4rev1, IMAP4rev2, CapSpecialUse, CapUIDPlus, CapNamespace, CapMove,
  CapESearch, CapSearchRes, CapListExtended, CapListStatus, CapChildren }, TLSConfig: <self-signed
  optional> }).Serve(loopback ephemeral :0)`. Return the address + a teardown.
- A `StartSMTP(t)` helper: `smtp.NewServer(inMemBackend)` on `127.0.0.1:0`, `TLSConfig` self-signed
  for STARTTLS, backend implementing `Backend`/`Session`/`AuthSession`.
- Optional `specialUseSession` / `saslSession` wrappers around `imapmemserver.UserSession` to add
  `AUTH=LOGIN` and (if the upstream `Create` gap is confirmed) special-use attributes.
- Capability note for tests: the harness MUST include `CapSpecialUse`/`CapUIDPlus`/etc. in `Caps`;
  the minimal `cmd/imapmemserver` example enables neither.

## Contradictions

- **SPECIAL-USE:** the shipped `cmd/imapmemserver/main.go` creates mailboxes with
  `CreateOptions.SpecialUse`, but the pinned `User.Create` ignores `options` and `NewMailbox`
  accepts no attributes — the two cannot both be right. Resolved in favour of the source
  (`Create` discards options); flagged as an apparent upstream bug to confirm locally.
- **CONDSTORE client vs server:** the `imap` package exposes `FetchOptions.ChangedSince`, which
  could be read as "CONDSTORE is supported"; it is client-only. Server support is absent/open.
- **QUOTA:** the v0.2 map states QUOTA will be "exercised against a live QUOTA-capable server"
  while BLUEPRINT §1.5 records QUOTA absent on the provided server — no in-process substitute
  exists, so a QUOTA-capable host must be provisioned for that test.

## Missing evidence

- No independent runtime execution: the verdicts are from reading pinned source
  (`v2.0.0-beta.8`) and package indexes, not from compiling/running a probe. A ~30-minute local
  spike (start `imapserver`+`imapmemserver`, run the client through LIST (SPECIAL-USE),
  CHANGEDSINCE, and AUTH=LOGIN) would convert "medium-high" items to "high".
- Exact current contents/coverage of `tests/integration` were not listed (directory read is not
  available to this tool); the scenario list is taken from the ticket text and
  `docs/BLUEPRINT.md` §8.2 ("login/auth, folder discovery, cold+warm sync, incremental sync with
  concurrent second client, IDLE event, send round-trip, draft save/load, flag ops, UIDVALIDITY
  rotation simulation, quota").
- Whether upstream `v2` (post-`beta.8`) has merged CONDSTORE/QRESYNC yet — issue #690 was still
  open at last activity; if a later release merges it, the CHANGEDSINCE verdict changes and the
  repo pin (`beta.8`) would need revisiting.

## Sources

- **Kept:**
  - [imapserver/capability.go](https://raw.githubusercontent.com/emersion/go-imap/v2/imapserver/capability.go) — decisive for IDLE/UIDPLUS/SPECIAL-USE/QUOTA/SASL capability advertisement.
  - [imapmemserver/session.go](https://raw.githubusercontent.com/emersion/go-imap/v2/imapserver/imapmemserver/session.go), [mailbox.go (beta.8)](https://raw.githubusercontent.com/emersion/go-imap/v2.0.0-beta.8/imapserver/imapmemserver/mailbox.go), [user.go (beta.8)](https://raw.githubusercontent.com/emersion/go-imap/v2.0.0-beta.8/imapserver/imapmemserver/user.go), [message.go](https://raw.githubusercontent.com/emersion/go-imap/v2.0.0-beta.8/imapserver/imapmemserver/message.go) — the fake's real behaviour.
  - [imapserver/fetch.go](https://raw.githubusercontent.com/emersion/go-imap/v2.0.0-beta.8/imapserver/fetch.go) and [imapserver/session.go](https://raw.githubusercontent.com/emersion/go-imap/v2.0.0-beta.8/imapserver/session.go) — proof CONDSTORE is absent server-side.
  - [go-imap issue #690](https://gitmemories.com/emersion/go-imap/issues/690) — CONDSTORE/QRESYNC server support is unmerged/open.
  - [cmd/imapmemserver/main.go](https://raw.githubusercontent.com/emersion/go-imap/v2.0.0-beta.8/cmd/imapmemserver/main.go) — canonical harness/Caps example (and the SPECIAL-USE contradiction).
  - [go-smtp/backend.go](https://raw.githubusercontent.com/emersion/go-smtp/master/backend.go) and [server.go](https://raw.githubusercontent.com/emersion/go-smtp/master/server.go) — the in-process SMTP path.
  - [go-sasl/login.go](https://raw.githubusercontent.com/emersion/go-sasl/master/login.go) — LOGIN is client-only in go-sasl.
- **Rejected/deprioritized:** DeepWiki pages (secondary, AI-derived), pkg.go.dev imapclient page (used only for the `ChangedSince` client note), assorted IMAP-server explainers and SEO comparisons of CONDSTORE/IDLE (no primary value).

## Next steps

1. Local 30–60 min spike: boot `imapserver`+`imapmemserver`, run the repo client through
   LIST (SPECIAL-USE), AUTH=PLAIN/LOGIN, and a CHANGEDSINCE attempt; confirm the SPECIAL-USE
   `Create` gap empirically.
2. Decide the CHANGEDSINCE fallback: keep it real-stack-only, or build a thin hand-rolled
   session/fork that emits `HIGHESTMODSEQ`/`MODSEQ` for a hermetic incremental-sync test.
3. Provision a QUOTA-capable server (or drop QUOTA from CI) for the v0.2 QUOTA goal.
4. Write the fake harness (`internal/imaptest` + SMTP capture backend) as the implementation
   ticket, mirroring the `cmd/imapmemserver` Caps list plus UIDPLUS/SPECIAL-USE/etc.
