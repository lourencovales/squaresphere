# Blueprint

> **Generated file — do not edit by hand.** The plan of record is `docs/blueprint.json`; this file is rendered from it by `scripts/render-blueprint.py`. Work status lives in the issue tickets under `.scratch/`.

## Objective

Build a self-hosted webmail client in Go + htmx (Roundcube-class feature set) that integrates with the user's existing postfix + dovecot + postgres mail stack. Read mail via IMAP (emersion go-imap/v2), send via SMTP (emersion go-smtp), parse MIME with emersion go-message. MVP: login (IMAP auth), folder list, message list, read text/HTML mail, reply, compose+send via SMTP. Hard requirements: Go only; optimize for postfix+dovecot+postgres; envelope cache lives in Postgres; user password stored in server-side session (Roundcube model); no plugins in v1 but architecture keeps cheap plugin seams and a design doc for a Roundcube-like plugin system.

---

## Phase 1: Foundation: scaffolding, config, Postgres schema, HTTP skeleton

Greenfield Go module + htmx. Project layout, config, Postgres migrations (users, sessions, envelope caches), HTTP server with middleware, htmx baseline, and the dev environment (the provided IMAP/SMTP server plus a local Postgres cluster) so integration tests run against real services. Library decisions locked in: go-imap/v2 (module github.com/emersion/go-imap/v2, pin a recent commit >= v2.0.0-beta.8; do NOT use v1 or go-mail/mail which is an archived gomail fork), go-smtp v0.24+, go-message v0.18.2 + blank-import charset, go-sasl, bluemonday, jaytaylor/html2text, jackc/pgx/v5, stdlib net/http (Go 1.22+ routing) + html/template partials.

### Tasks

### 1.1 Initialize Go module and project layout

**Depends on:** none

go mod init (e.g. github.com/<you>/webmail). Layout: cmd/webmail/main.go; internal/{config,server,session,auth,imap,cache,mailparse,sanitize,compose,smtp,web,plugins} (message model lives in mailparse; no separate internal/message package); migrations/; templates/ (base.html + partials/); static/; docs/; tests/integration/. Wire all deps.

**Acceptance criteria:**

- go build ./... succeeds with all pinned deps
- README documents library stack and why go-mail/mail is excluded
- directory layout matches spec

**File targets:** `go.mod`, `cmd/webmail/main.go`, `internal/`, `templates/`, `static/`, `migrations/`, `docs/`, `README.md`

### 1.2 Config package

**Depends on:** 1.1

internal/config: load TOML+env with sections: server (listen addr, base URL, TLS), imap (host, port 993, TLS mode, pool size), smtp (host, port 587, STARTTLS, timeouts), postgres (DSN, pool), session (cookie name, TTL, encryption key + key id), limits (max message size, max attachments, page size). Validation with clear errors; secrets from env with sane dev defaults.

**Acceptance criteria:**

- config parses from file + env overrides
- invalid config fails fast with actionable error
- config doc example committed

**File targets:** `internal/config/config.go`, `config.example.toml`, `docs/configuration.md`

### 1.3 Postgres schema and store layer

**Depends on:** 1.1

migrations/ with embedded migrations: users, sessions (encrypted_password bytea, csrf_token, expires_at, ip, user_agent), envelope_cache (user_id, mailbox, uidvalidity, uid, flags int bitmask, envelope jsonb, modseq, size, internaldate; PK (user_id, mailbox, uidvalidity, uid)), mailbox_index (user_id, mailbox, uidvalidity, uidnext, highestmodseq, exists_count, uid_list jsonb, sort_field, valid; PK (user_id, mailbox)). internal/store on pgxpool. Roundcube cache_index/cache_messages design is the reference: validated index + per-message rows with flags bitmask so flag sync is an UPDATE.

**Acceptance criteria:**

- migrations apply cleanly on a fresh postgres
- store methods: CreateUser, GetUser, CreateSession, GetSession, TouchSession, DeleteSession
- cache repository stub with UpsertEnvelope/GetEnvelopePage/InvalidateMailbox signatures (impl in phase 3)

**File targets:** `migrations/0001_init.sql`, `internal/store/store.go`, `internal/store/users.go`, `internal/store/sessions.go`

### 1.4 HTTP server, middleware, htmx baseline

**Depends on:** 1.2, 1.3

internal/server: stdlib mux method+path routing; middleware chain (recover htmx-aware, slog logging + request-id, security headers, CSRF on non-GET, auth guard loading user + decrypted password into context). internal/web: render helper detecting HX-Request (fragment vs full layout); base.html with vendored htmx asset (no CDN), CSRF meta token, HX-Trigger wiring. Corrected at v2.0: the renderer now builds one shell model for every route and every entry path, so an htmx swap is answered with the same document the page is and takes its region out of it with `hx-select`; the HX-Request branch this ticket's third acceptance criterion asserts survives only as the transition seam (`internal/web/render.go`, pinned by `internal/server/composition_internal_test.go`). Login/logout pages wired to placeholder auth.

**Acceptance criteria:**

- GET /login renders; POST /login round-trips through placeholder auth
- unauthenticated request to /mail redirects to /login
- htmx partial rendering works (HX-Request header detected: fragment returned for htmx requests, full page otherwise)
- CSRF token validated on POST
- security headers present (CSP, X-Content-Type-Options, Referrer-Policy)

**File targets:** `internal/server/server.go`, `internal/server/middleware.go`, `internal/server/routes.go`, `internal/web/render.go`, `internal/web/handlers/login.go`, `templates/base.html`, `templates/partials/login.html`, `static/htmx.min.js`

### 1.5 Dev environment: provided mail server and local Postgres

**Depends on:** 1.1

Dev environment uses the PROVIDED mail server (mail.assilvestrar.club): IMAP 993 implicit TLS, SMTP submission 587 STARTTLS, three accounts (test1/test2/test3@assilvestrar.club) whose IMAP and SMTP passwords match. Credentials come from a gitignored env file OUTSIDE the repo (/home/claude/webmail-dev/dev.env) and are never committed. INBOX is empty on all three, so the corpus is seeded by IMAP APPEND; special-use \Sent \Drafts \Trash \Junk exist. Local Postgres (cluster /home/claude/webmail-pg/data, port 55432, database webmail) replaces the docker-compose stack. Server CAPABILITY includes IDLE CONDSTORE QRESYNC SORT ESEARCH UIDPLUS MOVE SPECIAL-USE NAMESPACE NOTIFY; QUOTA is ABSENT. No docker, no docker-compose. Use one account per parallel lane so IDLE/EXPUNGE in one lane cannot disturb another.

**Acceptance criteria:**

- IMAP 993 and SMTP 587 authenticate for all three accounts; credentials read from the shared env file and never committed
- capability probe recorded (IDLE, CONDSTORE, QRESYNC, SORT, ESEARCH, UIDPLUS, MOVE, SPECIAL-USE, NAMESPACE, NOTIFY present; QUOTA absent)
- local Postgres cluster running on 127.0.0.1:55432 with database webmail; start/stop documented
- docs/dev-environment.md documents the server, accounts, and Postgres with no secrets
- no docker or docker-compose appears anywhere in the build or tests

**File targets:** `docs/dev-environment.md`, `scripts/seed-mail.sh`, `scripts/import-corpus.sh`

### Verification Gates

- go test ./... passes (unit: config, store, render)
  ```sh
  cd /home/claude/webmail && go vet ./... && go test ./...
  ```
- Provided mail server authenticates all three test accounts and local Postgres is reachable
  ```sh
  set -a; . /home/claude/webmail-dev/dev.env; set +a; psql "$WEBMAIL_POSTGRES_DSN" -tAc "select 1"
  ```
- go vet ./... and go build ./... pass

---

## Phase 2: Auth and IMAP connection core

Real login (verify credentials over IMAP), server-side sessions holding the AES-GCM-encrypted password (Roundcube model per user decision), and the IMAP connection layer: a small bounded pool (2-3 connections/user, well under Dovecot mail_max_userip_connections=10) plus a per-user IDLE watcher. Uses go-imap/v2 imapclient with WordDecoder wired to go-message/charset and UnilateralDataHandler for unsolicited updates. Reconnect must re-SELECT and re-check UIDVALIDITY. Note: go-imap v2 has CONDSTORE client support but full QRESYNC (VANISHED) is still in-review upstream - baseline sync uses UID ranges + CHANGEDSINCE.

### Tasks

### 2.1 IMAP client wrapper on go-imap/v2

**Depends on:** 1.4, 1.5

internal/imap/client.go: wrapper around imapclient.Client - dial (implicit TLS 993; also STARTTLS/plain for dev), ClientOptions{WordDecoder: charset decoder, UnilateralDataHandler with Expunge/Mailbox/Fetch callbacks feeding an update channel, DebugWriter optional}, Login/Authenticate (SASL PLAIN/LOGIN via go-sasl), capability negotiation, selected-mailbox state, read timeouts, graceful Close/Logout. Quirk: Dovecot may send unsolicited updates mid-command - route through UnilateralDataHandler, never block it (buffer slow work).

**Acceptance criteria:**

- wrapper connects+logs in against the provided mail server with SASL PLAIN
- capability negotiation surfaces IDLE/CONDSTORE/QRESYNC/MOVE/SORT/SPECIAL-USE/UIDPLUS/QUOTA/COMPRESS presence
- unsolicited FETCH/EXISTS/EXPUNGE events flow through a channel without deadlocking
- logout is clean (no lingering connections)

**File targets:** `internal/imap/client.go`, `internal/imap/caps.go`

### 2.2 Bounded per-user connection pool

**Depends on:** 2.1

internal/imap/pool.go: per-account pool holding 1 command connection + 1 idle-watcher connection (+1 transient worker), hard cap 3 (config) - respect mail_max_userip_connections=10. Checkout/checkin with context; on stale/broken connection re-dial+login, re-SELECT last mailbox, verify UIDVALIDITY unchanged (else signal cache wipe). Idle connections closed after N minutes; channel-based acquisition. Reuse across HTTP requests - Go daemon model beats Roundcube's per-request login.

**Acceptance criteria:**

- pool reuses connections across requests (verified by connection-count assertion: no LOGIN per request)
- broken connection transparently reconnects and re-SELECTs
- pool never exceeds configured cap (concurrency test)
- UIDVALIDITY change on reconnect triggers cache-invalidation signal

**File targets:** `internal/imap/pool.go`, `internal/imap/pool_test.go`

### 2.3 Login flow, session password vault, logout

**Depends on:** 1.4, 2.1

internal/auth: Authenticate(user, pass) - dial IMAP, LOGIN, close (fast fail with friendly errors). internal/session: vault AES-GCM-encrypting the password at rest in the sessions table; cookie (HttpOnly, Secure, SameSite=Lax, rotating ID). POST /login validates CSRF, authenticates, creates session, redirects to /mail. POST /logout destroys session. Session expiry + last_seen touch; max-sessions-per-user cap; failed-login rate limiting (sliding window in Postgres). The vault ciphertext records the key id used to encrypt it, so the session encryption key can be rotated in a later version without a blind re-encrypt (rotation itself is out of scope for v1).

**Acceptance criteria:**

- login succeeds with valid creds against the provided mail server and creates session row with encrypted password
- wrong password returns generic error and increments rate-limit counter
- CSRF protects login/logout
- logout invalidates session server-side
- session expires after TTL and on rotation old cookie invalid
- vault ciphertext carries a key id (rotation-ready, no rotation yet)

**File targets:** `internal/auth/auth.go`, `internal/session/vault.go`, `internal/session/cookie.go`, `internal/server/handlers/login.go`, `internal/server/handlers/logout.go`, `internal/store/ratelimit.go`

### 2.4 IDLE watcher and update bus

**Depends on:** 2.2

internal/imap/idle.go: per-user goroutine holding the idle connection; SELECT the active mailbox, issue IDLE (go-imap v2 Client.Idle), re-issue every ~29 min (RFC 2177; Dovecot sends 'Still here' every 2 min - keepalive, not error). On EXISTS/EXPUNGE/FETCH events from UnilateralDataHandler publish to an in-process update bus (internal/updates). Web layer subscribes (phase 7). Connection drop: exponential backoff, resubscribe. One watched mailbox at a time.

**Acceptance criteria:**

- IDLE watcher receives new-mail EXISTS event when a message is APPENDed via a second IMAP client
- IDLE re-issued before 30-min cutoff
- watcher survives connection drop with backoff and resubscribes
- events publish to bus with correct folder/uid payloads

**File targets:** `internal/imap/idle.go`, `internal/updates/bus.go`, `internal/imap/idle_test.go`

### 2.5 Per-user connection pool registry

**Depends on:** 2.2

A concurrency-safe registry owning one imap.Pool per user: lazy create on first use, reuse across requests, CloseUser on logout, idle eviction. Implements the folder-source seam introduced by ticket 12 so production /mail lists real folders; also used by initial sync. Without this, pools are built per request and ticket 10's reuse is wasted.

**Acceptance criteria:**

- no double-create race across concurrent requests; one pool per user
- pool reused across requests (dial-count assertion)
- CloseUser closes and removes a user's pool and is called on logout
- idle eviction closes unused pools but never one that is checked out
- implements the ticket 12 folder-source seam; usable by ticket 14

**File targets:** `internal/imap/registry.go`, `internal/imap/registry_test.go`

### Verification Gates

- Unit + integration tests pass (auth round-trip, pool reuse, IDLE event)
  ```sh
  cd /home/claude/webmail && go test ./internal/... -count=1
  ```
- Integration test logs in, reuses connection, receives IDLE event

---

## Phase 3: Folder list and envelope cache - the performance core

The heart of the project: folder discovery, and the Postgres envelope/index cache that makes message lists fast. Cache key is (user_id, mailbox, uidvalidity, uid) - never sequence numbers, never bare UID (RFC 2683). List rendering never fetches bodies: batched UID FETCH with BODY.PEEK[HEADER.FIELDS (...)] + BODYSTRUCTURE + FLAGS + INTERNALDATE + RFC822.SIZE. Incremental sync via CONDSTORE CHANGEDSINCE (+ UID FETCH FLAGS) with a Roundcube-style validation ladder: HIGHESTMODSEQ unchanged -> valid; UIDNEXT+EXISTS append-only; else rebuild; UIDVALIDITY change -> wipe mailbox. Deletes via UID EXPUNGE (UIDPLUS). Server-side SORT (ARRIVAL) when available, pagination with page-size+1 lookahead.

### Tasks

### 3.1 Folder model and LIST discovery

**Depends on:** 2.2

internal/imap/folders.go: LIST with NAMESPACE for prefix/separator; parse SPECIAL-USE (\Sent \Drafts \Trash \Junk \Archive \All) when advertised, else name heuristics; LIST (SPECIAL-USE) RETURN (SPECIAL-USE) efficient path. Folder tree model (children via hierarchy separator; CHILDREN \HasChildren). Per-folder STATUS (MESSAGES, UNSEEN, UIDNEXT, UIDVALIDITY). Exclude virtual mailboxes. Folder list partial: name, children, unread badge, special-use icon.

**Acceptance criteria:**

- folder list matches the provided mail server (INBOX, Sent, Drafts, Trash, Junk, Archive + a created subfolder)
- special-use flags correctly identified (\Sent etc.)
- unread counts correct via STATUS
- folder tree renders nested children

**File targets:** `internal/imap/folders.go`, `internal/web/handlers/folders.go`, `templates/partials/folder-list.html`

### 3.2 Cache repositories: mailbox index + envelope cache

**Depends on:** 1.3, 3.1

internal/cache: implement phase-1 stubs. mailbox_index: sorted uid_list + uidvalidity/uidnext/highestmodseq/exists_count/sort_field/valid. envelope_cache: per-message jsonb envelope (subject, from, to, cc, date, size, message-id, in-reply-to, references, bodystructure summary, preview/snippet) + flags bitmask (seen=1, deleted=2, answered=4, flagged=8, draft=16, has_attachment=65536). Validation ladder: UIDVALIDITY mismatch -> wipe; empty-vs-non-empty -> wipe; valid=0 -> rebuild; HIGHESTMODSEQ equal -> valid (fast path, zero IMAP round trips); UIDNEXT mismatch -> rebuild; EXISTS count mismatch -> rebuild; max-UID mismatch -> rebuild. TTL + GC.

**Acceptance criteria:**

- Validate() implements the full ladder and returns cache state enum
- flag updates are UPDATE-only on the bitmask column
- UIDVALIDITY change wipes only that mailbox's rows
- concurrent readers see consistent snapshots (transactions)
- benchmark: page of 50 envelopes served from cache without IMAP (asserted by test hook counting IMAP fetches)

**File targets:** `internal/cache/index.go`, `internal/cache/envelopes.go`, `internal/cache/validate.go`, `internal/cache/cache_test.go`

### 3.3 Initial sync and paginated list fetch

**Depends on:** 3.2

internal/imap/sync.go: ensure index via server-side SORT (ARRIVAL) when advertised (much cheaper than FETCH-everything; fall back to UID SEARCH ALL + client sort by INTERNALDATE); fetch page with one batched UID FETCH command: (UID FLAGS INTERNALDATE RFC822.SIZE BODY.PEEK[HEADER.FIELDS (From To Cc Subject Date Message-ID In-Reply-To References)] BODYSTRUCTURE) - one command per page, never per message (Dovecot imapc lesson: per-message fetches are ~13-16ms each). RFC 2047 decode via configured WordDecoder; store jsonb. Pagination: fetch page_size+1 UIDs to detect more pages. modseq recorded for incremental sync.

**Acceptance criteria:**

- page load issues exactly one batched FETCH when cache cold, zero when warm
- envelope fields correct incl. RFC 2047-decoded subject and from
- pagination shows next-page correctly (page_size+1 detection)
- BODYSTRUCTURE-derived has_attachment flag set
- list renders fast on 10k+ seeded messages (see phase 8 benchmark)

**File targets:** `internal/imap/sync.go`, `internal/imap/envelope.go`, `internal/web/handlers/messages.go`, `templates/partials/message-list.html`

### 3.4 Incremental sync, flag changes, deletes

**Depends on:** 3.3

internal/imap/sync.go (incremental path): after SELECT compare HIGHESTMODSEQ; if changed, UID FETCH <known uids> (FLAGS) (CHANGEDSINCE <modseq>) + VANISHED when QRESYNC available (monitor go-imap PR #757; else UID SEARCH 1:last and diff). Update flag bitmask rows; delete expunged uids from index+envelope rows. New mail: UID FETCH lastuid+1:* partial fetch, append to index. Flag ops: mark \Seen on open (STORE +FLAGS.SILENT, update cache async), toggle \Flagged, delete = STORE \Deleted + UID EXPUNGE (UIDPLUS; fallback STORE+EXPUNGE+restore - Dovecot has it). NEVER use sequence numbers in commands or cache keys.

**Acceptance criteria:**

- flag change made via a second IMAP client appears after sync without full refetch
- expunged messages disappear from cache index
- new mail appends to cache incrementally
- mark-as-read updates cache bitmask and does not refetch envelope
- delete uses UID EXPUNGE and removes rows

**File targets:** `internal/imap/sync.go`, `internal/cache/index.go`, `internal/web/handlers/messages.go`, `templates/partials/message-row.html`

### 3.5 Message list UI

**Depends on:** 3.4

htmx message list: rows with sender, subject (thread-arrow for replies), date, size, attachment icon, unread bold + dot; click opens message (hx-get /mail/folder/{f}/msg/{uid} target #message-pane); prev/next page buttons; folder switch re-targets list pane; unread badge via HX-Trigger after sync; empty state; loading skeleton; error toast. Row markup stable for OOB swaps in phase 7. Landing note: message-row.html and pagination.html were folded into message-list.html, and static/app.js was never written - the list is server-rendered htmx with keyboard handling in static/keyboard.js.

**Acceptance criteria:**

- list renders from cache with correct states (read/unread/flagged/attachment)
- click navigates to message view without full page reload
- pagination and folder switching work with htmx partials
- keyboard shortcuts skeleton (j/k) wired to htmx events

**File targets:** `templates/partials/message-list.html`, `templates/partials/message-row.html`, `templates/partials/pagination.html`, `static/app.js`, `static/style.css`

### Verification Gates

- Cache correctness + perf tests pass
  ```sh
  cd /home/claude/webmail && go test ./internal/cache/... ./internal/imap/... -count=1
  ```
- Integration: cold-sync 200 messages, second page, warm-cache zero-fetch assertion
- Manual smoke: folder list + message list render in browser against dev environment
  ```sh
  cd /home/claude/webmail && go run ./cmd/webmail
  ```

---

## Phase 4: Message reading and MIME edge cases

Open a message: fetch only what's needed (BODY.PEEK[HEADER] + the specific text part BODY.PEEK[n] using BODYSTRUCTURE part numbers), stream-parse with go-message, and survive real-world broken MIME. Robustness core: charset fallback chain (declared -> utf-8-valid check -> windows-1252), RFC 2047 encoded-words, missing Content-Type/CTE defaults, multipart/alternative last-renderable selection, message/rfc822 recursion, RFC 2231 filename continuations, lenient base64/quoted-printable, folded/duplicate headers, CR/LF injection guard on every value before storage/rendering. Regression corpus from enmime testdata. Attachments: streaming download with size caps and inline cid: mapping.

### Tasks

### 4.1 Message open fetch and streaming parse

**Depends on:** 3.4

internal/imap/msg.go: open path - one command UID FETCH uid (BODY.PEEK[HEADER] BODY.PEEK[<text part from BODYSTRUCTURE>] FLAGS) with partial slicing for huge parts (SectionPartial cap ~1MB; flag truncation). internal/mailparse: go-message CreateReader streaming walk; classify inline text vs attachments (disposition=inline, or text/* without disposition -> inline); select the best text part: within multipart/alternative take text/plain whenever present (it is the universal fallback; never assume plain comes first - enmime's rule), else the last renderable part per RFC 2046; honor user preference. Never hold whole message in memory beyond config limit. Message model: headers decoded, plain body, html body (raw; sanitized in phase 5), attachments meta, inline cid map, truncated flag, mime errors list.

**Acceptance criteria:**

- open fetch issues at most 1-2 FETCH commands and respects part numbers from BODYSTRUCTURE
- multipart/alternative picks plain when present, else html
- huge text part is truncated at cap with truncation flag surfaced in UI
- parse errors are collected per-part, never fatal to the whole message
- message/rfc822 forwarded message recurses and is presented as attachment with its own headers

**File targets:** `internal/imap/msg.go`, `internal/mailparse/parse.go`, `internal/mailparse/model.go`

### 4.2 MIME robustness layer

**Depends on:** 4.1

internal/mailparse/robust.go: (1) charset fallback chain (windows-1252 leaning; go-message charset.Reader + import _ charset; IsUnknownCharset keeps usable reader); (2) RFC 2047 via mime.WordDecoder with CharsetReader; tolerate malformed words; (3) missing CT -> text/plain; missing CTE -> passthrough, sniff base64 density when plausible; (4) RFC 2231 filename* continuations (stdlib handles only ASCII/UTF-8 single-segment - implement multi-segment assembly); fallback filename* -> filename -> name=; (5) lenient base64: strip whitespace, tolerate bad padding via RawStdEncoding, non-fatal partial on corrupt input; (6) quoted-printable: soft breaks, LWSP edge cases, line-length cap; (7) folded headers unfold, duplicates preserved, CR/LF stripped before storage/render (header injection guard). Regression corpus from enmime testdata fixtures.

**Acceptance criteria:**

- corpus of ~40 broken messages parses without panic and with documented partial data
- each robustness rule has a unit test (charset fallback, rfc2231 continuation, bad base64, qp soft breaks, missing CT, encoded-word in name=)
- no parsed value containing CR/LF reaches storage or templates (fuzz test)
- snippet/preview generation returns sane text for text parts

**File targets:** `internal/mailparse/robust.go`, `internal/mailparse/robust_test.go`, `internal/mailparse/snippet.go`, `tests/fixtures/mime/`

### 4.3 Attachments: model, streaming download, cid mapping

**Depends on:** 4.1, 4.2

Attachment list from BODYSTRUCTURE (part number, filename, mime type, size, disposition, inline flag, content-id). Download endpoint /mail/msg/{uid}/part/{n}: streams via BODY.PEEK[n]<offset.size> slices with config cap (default 50MB); Content-Disposition safe filename encoding (RFC 2231 on output), Content-Type, Content-Length when known. Inline cid: parts resolved to same-origin part URLs for phase 5. message/rfc822 attachments render own headers + expandable preview. Size pre-checks.

**Acceptance criteria:**

- attachment list correct for corpus messages (names decoded via RFC 2231/2047)
- download streams and respects cap with 413/error UI
- cid: references resolve to part URLs for inline images
- message/rfc822 shows expandable embedded message

**File targets:** `internal/web/handlers/attachments.go`, `internal/imap/part.go`, `templates/partials/attachment-list.html`

### 4.4 Message view UI

**Depends on:** 4.3

Message view: header block (subject, from with avatar initial, to/cc, date local tz, size), body area rendering text/plain (escaped) or HTML placeholder (safe renderer in phase 5), 'View as plain text' toggle, attachments strip with icons + download + inline images, reply/forward/delete action bar, unread-on-open (STORE \Seen + cache bitmask update), previous/next navigation.

**Acceptance criteria:**

- message renders from model with all header fields
- plaintext toggle swaps body without reload
- attachments render and download
- opening marks \Seen once (UI + server state), reply/delete actions present
- navigation prev/next within current folder works

**File targets:** `templates/partials/message-view.html`, `internal/web/handlers/message.go`

### Verification Gates

- MIME robustness tests pass on corpus
  ```sh
  cd /home/claude/webmail && go test ./internal/mailparse/... -count=1
  ```
- Fuzz test on header values finds no CR/LF leak
- Manual smoke: open corpus messages incl. broken ones in browser
  ```sh
  cd /home/claude/webmail && go run ./cmd/webmail
  ```

---

## Phase 5: HTML sanitization and safe rendering

Render untrusted email HTML safely. Layer 1: bluemonday custom email policy (email-safe allowlist, URL scheme allowlist http/https/mailto, RequireParseableURLs, auto rel=noopener noreferrer nofollow + target=_blank, no style element). Layer 2: CSS policy - strip <style> blocks, sanitize inline style attributes with property allowlist that forbids url()/image-set()/var()/env() wrappers and position:fixed/sticky/absolute (Roundcube/Gmail bypass history: SVG feImage, SMIL animate, unquoted url() injection - trace37 8-primitive list is the test baseline). Layer 3: remote content blocked by default with click-to-load, blocked_src placeholder, cid: resolved to part URLs. Layer 4: render inside sandboxed iframe (srcdoc, no scripts) with strict parent CSP; link clicks intercepted for external-domain warning. Plaintext fallback. Probe test suite.

### Tasks

### 5.1 bluemonday email policy

**Depends on:** 4.4

internal/sanitize/policy.go: build once (built policy safe for concurrent Sanitize). Start from UGCPolicy, allow email-structural elements (html/head/body/title, tables + cells, img, a, p, div, span, blockquote, lists, br, hr, emphasis, headings, font with limited size/color/face, table attrs), attribute allowlists per element, RequireParseableURLs(true), AllowURLSchemes(http, https, mailto), RequireNoFollowOnLinks, RequireNoReferrerOnLinks, AddTargetBlankToFullyQualifiedLinks. No <style>, no AllowUnsafe. Sanitize only on per-message render path (cached, see 5.5), never the list path. Unit tests: XSS corpus (script/iframe/object/on*=, javascript:/data:/vbscript:, entity-encoded schemes, protocol-relative, base64 svg).

**Acceptance criteria:**

- XSS probe corpus sanitizes to safe markup (assert no script/on*/javascript: survives)
- links get rel=noopener noreferrer nofollow and target=_blank when external
- mailto: links preserved; data:/javascript: stripped
- policy built once and reused concurrently (race test)

**File targets:** `internal/sanitize/policy.go`, `internal/sanitize/policy_test.go`

### 5.2 CSS policy and style handling

**Depends on:** 5.1

Decision: strip <style> (Gmail-style; CSS must be inline); parse inline style attributes with a property allowlist (color, background-color, font-*, text-align/decoration, line-height, margin/padding, border*, border-radius, width/height/max-width, vertical-align) + value validation; hard-block url(), image-set(), src(), var()/env() wrappers, position:fixed/sticky/absolute, any property containing a url. Small CSS declaration parser honoring quotes/parens (semicolon-split unsafe); no @import/@media. Unit tests against trace37 8-primitive bypass corpus (var(--x,url()), image-set(), position overlays, unclosed <style>, custom-property indirection, @supports beacons).

**Acceptance criteria:**

- style attribute output contains no url()/image-set()/position:fixed/sticky/absolute
- <style> elements stripped with content
- trace37 primitive probes all neutralized (unit tests)
- unicode/entity-encoded obfuscation in CSS values decoded before validation

**File targets:** `internal/sanitize/css.go`, `internal/sanitize/css_test.go`

### 5.3 Remote content blocking and cid resolution

**Depends on:** 5.2

Remote images blocked by default: img[src] with http/https host -> blocked.svg placeholder (Roundcube blocked_src pattern) remembering original; srcset stripped; loading=lazy on allowed images; 'Remote images blocked' banner with hx-post /mail/msg/{uid}/load-images re-rendering with images permitted (per-message opt-in in Postgres + global user preference allow/ask/always). cid: srcs resolved to same-origin part URLs (always allowed). Tracking-pixel heuristic (1x1, off-screen) strip. background-image blocked via CSS policy.

**Acceptance criteria:**

- remote images replaced with placeholder + banner
- clicking 'show images' re-renders with images and persists per-message choice
- cid: inline images render from part URLs without ever hitting network
- srcset/poster/background-image remote URLs do not load
- tracking pixels (1x1) stripped

**File targets:** `internal/sanitize/remote.go`, `internal/sanitize/remote_test.go`, `internal/web/handlers/message.go`, `templates/partials/remote-content-banner.html`

### 5.4 Sandboxed render, CSP, link interception

**Depends on:** 5.3

Message body rendered in iframe via srcdoc with sandbox="" (no allow-scripts/allow-same-origin/allow-forms); CSP SCOPING: the sandboxed MESSAGE IFRAME (srcdoc) carries its own strict policy (default-src 'none'; img-src 'self' data:; style-src 'unsafe-inline') - scripts are already disabled by the sandbox attribute; the PARENT app document keeps the app-global CSP from 8.1 (default-src 'self'; style-src 'self' 'unsafe-inline'; script-src 'self'; frame-ancestors 'none'). Keep the two scopes distinct; never weaken the parent policy for the iframe. Body height auto-fit from parent. Link interception: wrap external http(s) links at sanitize time with data-external marker + parent click handler (external-domain confirm); javascript: never survives sanitize. Plaintext fallback when no html part or output empty (escaped). html/template autoescaping everywhere; injection probe tests.

**Acceptance criteria:**

- email HTML renders inside sandboxed iframe; parent CSP never relaxes
- no script execution inside iframe (verified with probe message)
- external links intercepted with confirm UI; internal anchors work
- plaintext fallback renders when HTML absent or fully stripped
- template injection probes (subject with </script><img onerror>) safe

**File targets:** `templates/partials/message-body.html`, `internal/sanitize/render.go`, `static/message-frame.js`

### 5.5 Sanitizer probe suite + render cache

**Depends on:** 5.4

tests: XSS filter-evasion corpus (OWASP samples), mXSS corpus (parser-disagreement payloads), trace37 CSS primitives, Roundcube CVE regressions (SVG feImage, SMIL animate, unquoted url() injection, position:fixed overlay). Render cache: per-message sanitized HTML in Postgres (message_render keyed (user, mailbox, uidvalidity, uid, sanitize_version, images_allowed)); invalidate on images_allowed toggle only. Benchmark: sanitize typical marketing email < 10ms.

**Acceptance criteria:**

- probe suite green incl. Roundcube CVE regression payloads
- render cache hit avoids re-sanitize (asserted)
- benchmark recorded in docs/benchmarks.md
- sanitize_version bump invalidates stale cache rows

**File targets:** `internal/sanitize/suite_test.go`, `internal/cache/rendercache.go`, `docs/benchmarks.md`

### Verification Gates

- Sanitizer probe suite passes
  ```sh
  cd /home/claude/webmail && go test ./internal/sanitize/... -count=1
  ```
- No XSS/mXSS/CSS-bypass probe survives; render cache correct
- Manual smoke: render hostile corpus messages in browser, confirm sandbox
  ```sh
  cd /home/claude/webmail && go run ./cmd/webmail
  ```

---

## Phase 6: Reply, compose, and SMTP send

Compose UI (htmx), draft save to \Drafts (IMAP APPEND), reply/forward with References/In-Reply-To and quoting, and sending via go-smtp against Postfix submission 587 (STARTTLS, AUTH PLAIN/LOGIN with the session password). Message construction with go-message writer: multipart/alternative text+html, RFC 2047 subject encoding, attachment MIME, header CR/LF injection guards (CVE-2024-6923 class). Sent copy via APPEND to \Sent. Compose works with plain or html body, attachments with size caps and progress.

### Tasks

### 6.1 Compose UI (htmx)

**Depends on:** 4.4

Compose view: To/Cc/Bcc inputs, Subject, body textarea, attach button (multiple files), draft auto-save timer, send/cancel. Validation: net/mail address parsing, required To, subject optional, attachment size cap (default 25MB, checked vs smtp SIZE capability). htmx partials: /compose, POST /compose/preview, POST /compose/send, POST /compose/draft, POST /compose/attach (temp upload), DELETE /compose/attach/{id}. Draft auto-save indicator. CSRF everywhere.

**Acceptance criteria:**

- compose view renders; add/remove attachments client+server state
- validation errors inline (bad email, no recipient, oversized attachment)
- draft auto-save POSTs on timer and shows saved state
- attachments upload to temp store (disk under size cap) and survive page refresh mid-compose

**File targets:** `internal/web/handlers/compose.go`, `templates/partials/compose.html`, `templates/partials/compose-toolbar.html`, `static/compose.js`

### 6.2 Message writer: MIME construction + injection guards

**Depends on:** 6.1

internal/compose/writer.go on go-message (mail.NewWriter): multipart/alternative (text/plain always; text/html when composing html or replying with quoted html), RFC 2047 subject encoding via mail.Header.Set, quoted-printable text parts (UTF-8), base64 attachments with RFC 2231 filenames, inline cid: embedding optional, RFC 5322 date. Guards: reject/encode CR/LF in any header value (header injection prevention), validate From matches user identity, cap message size via smtp SIZE. Unit tests: round-trip parse; injection payloads neutralized.

**Acceptance criteria:**

- composed message parses back via go-message with correct structure (alternative parts, attachments)
- subject with non-ASCII round-trips as RFC 2047
- header injection payloads (CR/LF in subject/name) rejected or encoded
- multipart/alternative orders plain before html
- attachment filenames RFC 2231-encoded on output

**File targets:** `internal/compose/writer.go`, `internal/compose/writer_test.go`

### 6.3 Reply/forward: quoting and threading headers

**Depends on:** 6.2

internal/compose/reply.go: reply -> quoted body (attribution line + '>' quoted text) + optional quoted html; In-Reply-To: <orig id> and References: <orig references> + <orig id>; subject 'Re: ' (strip existing Re:/Fwd: before prefixing); To = original From (or Reply-To if present), Cc minus self. forward -> 'Fwd: ' subject, body with original header block + full body quoted, attachments optionally re-attached. Draft-from-reply reuses compose. Unit tests for prefix normalization and references chains.

**Acceptance criteria:**

- reply subject normalizes Re: prefixes correctly
- References/In-Reply-To chains correct per RFC 5322
- quote block well-formed for plain text
- forward includes original header block and body

**File targets:** `internal/compose/reply.go`, `internal/compose/reply_test.go`

### 6.4 SMTP send path and Sent copy

**Depends on:** 6.3, 2.2, 2.3, 3.1

internal/smtp/client.go on go-smtp: DialStartTLS(host:587), AUTH PLAIN (fallback LOGIN) with session password, EHLO, Mail(from) with SIZE, Rcpt(all), Data streaming writer; timeouts; 4xx/5xx mapped to friendly per-recipient errors. Sent copy: after 250, APPEND to \Sent via IMAP. Failure UX: toast with server message, keep compose content, retry. Integration: send round-trip through the provided mail server (Sent copy + recipient INBOX), size-limit rejection handled. Uses the decrypted session password from the vault (2.3) and resolves \Sent via special-use discovery (3.1).

**Acceptance criteria:**

- send round-trip succeeds against dev environment: message in recipient INBOX + Sent copy
- AUTH failure and relay-denied produce actionable errors
- network failure mid-send does not lose compose content
- Sent APPEND uses \Sent special-use folder
- send timeouts respected

**File targets:** `internal/smtp/client.go`, `internal/compose/send.go`, `internal/web/handlers/send.go`, `tests/integration/send_test.go`

### Verification Gates

- Compose/writer/smtp tests pass
  ```sh
  cd /home/claude/webmail && go test ./internal/compose/... ./internal/smtp/... -count=1
  ```
- End-to-end send round-trip via the provided mail server
  ```sh
  cd /home/claude/webmail && go test ./tests/integration/ -run TestSendRoundTrip -count=1
  ```
- Manual compose+send+reply smoke in browser

---

## Phase 7: Realtime updates, search, quota, UX polish

Connect the IDLE update bus to the UI (folder badges, list refresh via htmx OOB swaps), server-side SEARCH over cached envelopes with IMAP SEARCH/ESEARCH fallback, quota display via GETQUOTAROOT, and UX polish (keyboard nav, states, responsive, settings).

### Tasks

### 7.1 Realtime folder/message updates

**Depends on:** 2.4, 3.4, 3.5

internal/web/updates.go: SSE endpoint (or htmx polling fallback) subscribing to the update bus; on EXISTS for active folder -> re-sync (3.4) and push updated list partial via HX-Trigger/OOB swap; folder unread badges refresh for non-active folders (STATUS). Debounced (~1s) to batch bursts. Multi-tab: last-writer-wins badge updates. Graceful degradation: 30s htmx poll when SSE unsupported.

**Acceptance criteria:**

- new mail in active folder appears within ~2s without manual refresh
- unread badges update in folder pane
- debounce prevents hammering IMAP on event bursts
- multi-tab updates do not fight (badge consistency)
- SSE falls back to polling gracefully

**File targets:** `internal/web/updates.go`, `internal/web/handlers/events.go`, `static/app.js`

### 7.2 Search

**Depends on:** 3.5

Search UI (search box in list pane, hx-get /mail/search?q=...): server-side SEARCH (SUBJECT/TO/FROM/BODY) via go-imap Search with ESEARCH when available; map results onto cached envelopes (fetch missing uids' envelopes on demand); recent searches in Postgres; all-folders search = per-folder SEARCH fan-out limited to N folders. Paginated with page-size+1 mechanism; results reuse message-row partial.

**Acceptance criteria:**

- subject/from/body search returns correct results on corpus
- search results render in list pane and open in message view
- recent searches persist per user
- search on large folder doesn't fetch envelopes for non-result uids
- empty result state clear

**File targets:** `internal/web/handlers/search.go`, `internal/imap/search.go`, `templates/partials/search-results.html`, `internal/store/searches.go`

### 7.3 Quota display

**Depends on:** 3.1, 2.2

GETQUOTAROOT INBOX (go-imap v2 GetQuotaRoot) + STATUS; quota partial (used/total bar, percentage, threshold colors) in folder pane footer; cache result ~60s TTL; graceful absence without QUOTA capability.

**Acceptance criteria:**

- quota bar renders from GETQUOTAROOT against the provided mail server
- quota cached with TTL, refresh button
- no crash when QUOTA unsupported

**File targets:** `internal/web/handlers/quota.go`, `templates/partials/quota.html`

### 7.4 UX polish

**Depends on:** 7.1, 7.2

Keyboard navigation (j/k select, o/enter open, r reply, d delete, f flag, s search) via app.js dispatching htmx events; loading skeletons; error toasts; empty states; responsive three-pane layout; light/dark theme (CSS variables + prefers-color-scheme); settings page (page size, default view html/plain, images allow/ask/never, timezone) persisted in Postgres; a11y baseline (landmarks, aria-labels, focus management). Landing note: keyboard handling shipped in static/keyboard.js (not app.js), settings in internal/server/settings.go with internal/store/settings.go (not internal/store/prefs.go), and the shortcut reference in templates/partials/keyboard-shortcuts.html (docs/keybindings.md was never written).

**Acceptance criteria:**

- keyboard shortcuts work and are documented
- settings persisted and honored (page size, html/plain default, image policy)
- responsive layout usable on mobile width
- a11y baseline: semantic landmarks, aria labels, focus visible
- all states (loading/error/empty) styled

**File targets:** `templates/settings.html`, `internal/web/handlers/settings.go`, `internal/store/prefs.go`, `static/app.js`, `static/style.css`, `docs/keybindings.md`

### Verification Gates

- All tests pass
  ```sh
  cd /home/claude/webmail && go test ./... -count=1
  ```
- Manual review of realtime updates, search, quota, polish

---

## Phase 8: Hardening, testing, deployment, and plugin architecture notes

Security hardening (login rate limiting, session hygiene, headers, input limits), the full test pyramid (unit + integration against the provided mail server + benchmarks), deployment docs (systemd, config, dovecot tuning for webmail workloads, nginx optional), and - per 'no plugins in v1' - the plugin-ready seams plus a design doc for a Roundcube-like plugin system (typed hook bus introduced in 8.4 and retrofitted into the message.render / message.send / folder.list seams; plugin manifest; server-rendered partial slots; compile-time registration now, gRPC/WASM loaders as documented future). Also a short datastar vs htmx note.

### Tasks

### 8.1 Security hardening pass

**Depends on:** 7.3

Complete and audit, don't rebuild: failed-login rate limiting is already in 2.3 (harden limits/backoff here) and 1.4 sets baseline security headers (verify them here). Session hardening (absolute+idle expiry, rotation on privilege change, cap concurrent sessions); APP-GLOBAL CSP (default-src 'self'; img-src 'self' data:; style-src 'self' 'unsafe-inline'; script-src 'self'; frame-ancestors 'none') - the sandboxed message iframe (5.4) has its own stricter default-src 'none' policy; keep the two scopes distinct. Plus HSTS, X-Frame-Options, Referrer-Policy, Permissions-Policy; body/size limits everywhere; CSRF double-submit; SSRF hygiene documented (image proxy out of scope); secrets from env, AES-GCM nonce handling, log redaction. Attack tests: XSS probes, auth bypass, path traversal on part numbers/filenames, decompression-bomb caps.

**Acceptance criteria:**

- login brute-force blocked after N attempts with backoff
- all security headers present and strict
- part number/attachment filename inputs validated (no traversal)
- no passwords/sensitive data in logs (redaction test)
- CSP never weakened for message iframe
- decompression/size caps prevent resource exhaustion

**File targets:** `internal/server/security.go`, `internal/store/ratelimit.go`, `docs/security.md`

### 8.2 Test pyramid completion

**Depends on:** 8.1

Unit: cache ladder, sanitizer, MIME corpus, header injection fuzz, writer round-trip, pool concurrency. Integration (tests/integration, provided server + local Postgres): login/auth, folder discovery, cold+warm sync, incremental sync with concurrent second client, IDLE event, send round-trip, draft save/load, flag ops, UIDVALIDITY rotation simulation, quota. scripts/ci.sh: docker compose up, migrate, go vet, go test ./... -race, integration. Coverage report.

**Acceptance criteria:**

- go test ./... -race passes
- integration suite green against the provided mail server and local Postgres
- UIDVALIDITY rotation test proves cache wipe
- CI script reproducible from clean checkout
- coverage report generated (docs/coverage.md)

**File targets:** `tests/integration/`, `scripts/ci.sh`, `docs/coverage.md`

### 8.3 Benchmarks and tuning

**Depends on:** 8.2

Benchmarks: envelope pagination p95 cold/warm on 10k-message mailbox, sanitize throughput, full open path (fetch+parse+sanitize), IDLE wake-to-UI latency. Document tuning knobs: dovecot mail_max_userip_connections, imap_idle_notify_interval, mail_always_cache_fields (imap.envelope/imap.bodystructure), sdbox vs maildir note, pool size, cache TTLs, page size. Results in docs/benchmarks.md with hardware note; >20% knobs surfaced in README.

**Acceptance criteria:**

- benchmarks executable (go test -bench) and documented
- cold page p95 target: < 500ms on 10k messages over loopback; warm page: < 50ms
- sanitize typical marketing email < 10ms
- tuning section in README with measured values

**File targets:** `internal/cache/bench_test.go`, `internal/sanitize/bench_test.go`, `docs/benchmarks.md`, `README.md`

### 8.4 Plugin-ready seams + plugin architecture design doc

**Depends on:** 7.4

Cheap hook seams at: message.render (pre/post sanitize), message.send (pre/post), folder.list, message.load, login_after, settings.render - introduce the internal typed hook bus (internal/plugins/hookbus.go) and RETROFIT it into the seams built as plain calls in earlier phases: message.render (sanitize/render.go), message.send (compose/send.go), folder.list, message.load, login_after, settings.render - the phase 5/6 call sites are updated to dispatch through the bus (a later loader swap stays behind this seam). docs/plugins.md: Roundcube-analogous design - hook registry with typed args + abort/break (exec_hook contract: $args = $ret + $args), plugin manifest (name/version/require/config - info()/composer.json equivalent), lifecycle Register->Attach (load_plugin vs init()), per-request scoping, UI extension via server-rendered partial slots + htmx OOB/HX-Trigger (template_container/register_handler equivalent), loader options: compile-time blank-import (recommended; stdlib plugin pkg documented non-option), subprocess gRPC via hashicorp/go-plugin (+4-8wk), WASM via wazero (+3-6wk); decision tree and effort. docs/frontend.md: htmx vs datastar comparison and rationale. Explicitly v1-deferred (documented, not silently forgotten): app-UI i18n, Prometheus/structured metrics beyond slog + request-id, session-encryption key rotation.

**Acceptance criteria:**

- hook bus is used by >=3 real seams (message.render, message.send, folder.list) with typed args + abort
- docs/plugins.md complete: contract, lifecycle, UI slots, loader decision tree, effort
- docs/frontend.md compares datastar vs htmx with rationale
- no external plugin loading code in v1 (by design)

**File targets:** `internal/plugins/hookbus.go`, `internal/plugins/hookbus_test.go`, `docs/plugins.md`, `docs/frontend.md`, `internal/sanitize/render.go`, `internal/compose/send.go`

### 8.5 Deployment docs and final review

**Depends on:** 8.2

docs/deployment.md: systemd unit, config reference with production values (behind nginx/caddy or direct TLS), Postgres user/database setup, Dovecot notes (special-use folders, mail_max_userip_connections >= pool cap, imap_idle_notify_interval, NOTIFY needs mailbox_list_index=yes), Postfix submission verification (587 STARTTLS, relay policy), backup (Postgres dump), upgrade path (binary replace + migrations), optional Roundcube migration note. Final: run CI, review security-critical files, update README (screenshots, quickstart, feature matrix vs Roundcube), tag v0.1. Non-blocking for the v0.1 tag: 7.4 (UX polish), 8.3 (benchmarks), and 8.4 (plugin architecture design doc) may trail the tag. Explicit v1 defers: application-UI i18n and Prometheus/structured metrics do not ship in v1. (Corrected during the v1.0 effort: session-key rotation IS implemented — it shipped in v0.2 as task v0.2-2.2, with the read-side keyring recorded in ADR-0010 — so the claim that it was "designed-for (vault key id) but not implemented" was stale and is withdrawn.)

**Acceptance criteria:**

- deployment doc followed from clean server boots webmail against real stack
- README quickstart complete with screenshots
- full CI green on clean checkout
- v0.1 tagged

**File targets:** `docs/deployment.md`, `systemd/webmail.service`, `README.md`

### Verification Gates

- Full CI green (vet, race tests, integration, benchmarks)
  ```sh
  cd /home/claude/webmail && ./scripts/ci.sh
  ```
- All unit+integration tests pass with race detector
- Final review of hardening, docs, and v0.1 tag

---

## Phase v0.2-1: Cold-sync performance and per-mailbox realtime

Pay down the two measured v0.1 performance/realtime debts: the per-message autocommit cache population and the per-user (not per-mailbox) IDLE watcher.

### Tasks

### v0.2-1.1 Batched sync and progressive first paint

**Depends on:** none

One transaction per fetched page (additive UpsertBatch write path) replaces the per-message autocommit path; the newest page paints from a partial cache with an honest syncing marker (migration 0005) while a detached background fill (context.WithoutCancel) completes the population. A per-user+mailbox single-flight coordinator prevents concurrent duplicate syncs.

**Acceptance criteria:**

- cold-sync population of a 10k mailbox drops from ~19s to ~1.0s
- first page renders from a partial cache, never a false empty state
- benchmark numbers recorded and race + integration suites pass

**File targets:** `internal/cache/`, `internal/imap/`, `migrations/0005_sync_state.sql`, `docs/benchmarks.md`

### v0.2-1.2 Per-user+mailbox IDLE

**Depends on:** v0.2-1.1

The realtime watcher is keyed per user+mailbox: INBOX plus the currently viewed folder, cap 2 per user with LRU eviction that never evicts INBOX; one update bus per user; per-user stop on grace/logout/close.

**Acceptance criteria:**

- changes in a watched non-selected folder push live
- connection count stays within the pool budget; eviction path tested

**File targets:** `internal/imap/`, `internal/updates/`, `tests/integration/`

### Verification Gates

- Cold-page and warm-page benchmarks meet the design gate (time-to-first-page p95 < 500ms) with measured full-population throughput
- Race and integration suites pass serially

---

## Phase v0.2-2: Mail actions and operator tooling

Ship the on-screen delete/star actions that the v0.1 notes wrongly claimed existed, and implement session-encryption key rotation.

### Tasks

### v0.2-2.1 On-screen delete and star actions with shortcuts

**Depends on:** none

Delete = expunge with a client-side confirm (existing imap.Deleter); star = UID STORE +/- \Flagged reflected in the cache and list. Both routes are requireAuth + CSRF; the d and s shortcuts trigger the real controls and the ? help surface marks them implemented.

**Acceptance criteria:**

- on-screen delete and star controls with wiring/unit/integration tests
- d/s shortcuts suppressed while a text field is focused
- the inaccurate v0.1 release-notes claim is corrected

**File targets:** `internal/server/`, `internal/imap/`, `static/keyboard.js`, `templates/`

### v0.2-2.2 Session key rotation

**Depends on:** none

A read-side keyring (active key seals, retired keys decrypt only) plus an offline webmail-rotate-key CLI that re-encrypts every vault row under the active key with idempotent resume; `[[session.retired_keys]]` keeps old ciphertext readable.

**Acceptance criteria:**

- rotation works without plaintext leaving the vault
- key_id bookkeeping is correct across rotation and restart
- interrupted rotation leaves the vault readable and can be repeated

**File targets:** `cmd/webmail-rotate-key/`, `internal/session/`, `docs/configuration.md`

### Verification Gates

- Independent reviewer pass per ticket; unit + integration green

---

## Phase v0.2-3: Address book, identities, and filters

Three named v0.2 features: a CardDAV address book, send-as identities, and config-gated ManageSieve filter editing.

### Tasks

### v0.2-3.1 CardDAV address book

**Depends on:** none

internal/addressbook wraps emersion/go-webdav/carddav as the source of truth (no local contacts table; in-memory read cache). Contacts list/search/edit plus compose autocomplete, authenticated with the session credential and CSRF-guarded writes; new [carddav] url config.

**Acceptance criteria:**

- contact CRUD over CardDAV with nothing stored in plaintext
- UI follows the existing htmx patterns; writes are CSRF-guarded
- unit + integration tests; no credential values committed

**File targets:** `internal/addressbook/`, `internal/server/`, `config.example.toml`, `docs/configuration.md`

### v0.2-3.2 Send-as identities and aliases

**Depends on:** none

Migration 0006 adds a Postgres identity store; an identity (display name + From + optional Reply-To) drives From/Reply-To on draft and send, and reply/reply-all select the identity matching the received address. SMTP still authenticates with the session credential.

**Acceptance criteria:**

- identity store + selection in compose/reply
- correct From/envelope handling; credential path unchanged
- unit + integration tests

**File targets:** `internal/store/identities.go`, `internal/server/`, `migrations/0006_identities.sql`

### v0.2-3.3 ManageSieve filter editing (config-gated)

**Depends on:** none

RFC 5804 client (implicit TLS/STARTTLS, SASL PLAIN with LOGIN fallback gated on SASL-IR, bounded reads, reconnect handling) behind a narrow interface; [managesieve] config mirrors [imap]; CSRF-guarded /filters routes; one view with both a rules builder and a raw Sieve editor, the builder handing generated Sieve to the editor.

**Acceptance criteria:**

- script list/get/put/activate; compile errors surfaced, never dropped
- covered against an in-process ManageSieve fake
- live Pigeonhole (4190) verification unsupported in 1.0 (see v0.2-5)

**File targets:** `internal/managesieve/`, `internal/server/`, `templates/`, `docs/configuration.md`

### Verification Gates

- Independent reviewer pass per ticket; unit + fake-tier + integration green

---

## Phase v0.2-4: Hermetic CI, release engineering, and closeout

Move the client's protocol paths into a hermetic in-process test tier, host the repo on Gitea with mirrored CI and a tag-triggered release job, and close the release.

### Tasks

### v0.2-4.1 In-process hermetic fake tier

**Depends on:** none

tests/faketier stands up an in-process IMAP server (imapserver + imapmemserver, UIDPLUS + IDLE) and an in-memory go-smtp submission backend, driving the real client paths for auth, pool/registry, IDLE, cold sync, delete, search, drafts/Sent append, attachments, sanitization, and send. Reads no dev.env; runs under plain go test. Additive to the real-stack pre-release gate.

**Acceptance criteria:**

- go test ./... runs the fake tier with no external services
- CONDSTORE CHANGEDSINCE, QUOTA, and true SPECIAL-USE discovery stay in tests/integration
- covered/uncovered split documented

**File targets:** `tests/faketier/`, `.gitea/workflows/ci.yaml`

### v0.2-4.2 Hosted Gitea CI and tag-triggered release

**Depends on:** none

The repo lives on git.assilvestrar.club with a host-mode, no-Docker CI workflow mirroring hivedav's test -> build shape (gofmt/build/vet/race+coverage) and a separate, filter-free, tag-only release workflow that extracts the matching ## [vX.Y.Z] CHANGELOG section, cross-builds with the tag injected, and publishes.

**Acceptance criteria:**

- CI green on the hosted runner
- release dry run publishes a binary reporting its tag
- tag pushes can never be path-filtered out

**File targets:** `.gitea/workflows/ci.yaml`, `.gitea/workflows/release.yaml`, `CHANGELOG.md`, `docs/deployment.md`

### v0.2-4.3 v0.2 release closeout

**Depends on:** v0.2-1.1, v0.2-1.2, v0.2-2.1, v0.2-2.2, v0.2-3.1, v0.2-3.2, v0.2-3.3, v0.2-4.1, v0.2-4.2

Close the release: refresh the v0.1 debt ledger, add the CHANGELOG v0.2 section and docs/release-notes-v0.2.md, refresh the README feature matrix and GLOSSARY, record the two deferred items, and take an independent reviewer pass before tagging v0.2.

**Acceptance criteria:**

- every v0.1 debt line is closed or consciously re-scoped
- CHANGELOG v0.2 section in the ## [vX.Y.Z] form the release job extracts
- docs, blueprint, and release notes current; reviewer pass done; tag v0.2 cut

**File targets:** `.scratch/webmail-v0.2/issues/22-v0.2-closeout.md`, `CHANGELOG.md`, `docs/release-notes-v0.2.md`, `README.md`, `GLOSSARY.md`, `docs/blueprint.json`

### Verification Gates

- Full local gate green (gofmt, build, vet, race tests, integration)
  ```sh
  ./scripts/ci.sh
  ```
- Independent reviewer pass on the release as a whole

---

## Phase v0.2-5: Declared unsupported in 1.0 (not deferred)

Two operator-scoped verifications were re-scoped out of v0.2. Until the v1.0 effort they read as "deferred", which implies delivery is planned; it is not. They are now declared **unsupported in 1.0**: the client code ships and its degradation path is tested, but the live paths have never been exercised against a server that provides them. Dovecot with the quota plugin and Pigeonhole on 4190 are both standard, so the code is kept for deployments that have them, and the operator carries the risk. The provisioning checklists are retained in .scratch/webmail-v0.2/.

### Tasks

### v0.2-5.1 Live QUOTA verification

**Depends on:** none

**Unsupported in 1.0.** The quota client and its footer ship, and its graceful-unavailable path is unit- and integration-tested (the reference server does not advertise QUOTA, so the folder pane degrades to an unavailable state instead of failing the folder load). Live QUOTA/GETQUOTAROOT against a server that DOES advertise it has never been run: the operator here does not enable the Dovecot quota plugin. A deployment that has the plugin may use the footer, on its own. The provisioning checklist is retained in .scratch/webmail-v0.2/issues/09-dev-quota-server.md. Not deferred: nothing is planned to close it.

**Acceptance criteria:**

- graceful-unavailable path remains unit-tested and shipped
- deferral recorded in the v0.2 release notes

**File targets:** `docs/release-notes-v0.2.md`, `docs/dev-environment.md`

### v0.2-5.2 Live ManageSieve (Pigeonhole 4190) verification

**Depends on:** none

**Unsupported in 1.0.** The ManageSieve client, the rules builder and the raw Sieve editor ship, config-gated, verified against fakes only. mail.assilvestrar.club:4190 is connection-refused, so the integration test skips when 4190 does not answer, and the rules page reports unavailable rather than appearing to have no scripts. A deployment running Pigeonhole may use it, on its own. The provisioning checklist is retained in .scratch/webmail-v0.2/issues/21-managesieve-impl.md. Not deferred: nothing is planned to close it.

**Acceptance criteria:**

- fake-server coverage is complete
- live verification recorded as an accepted v0.2 limitation

**File targets:** `docs/release-notes-v0.2.md`

---

## Phase v0.3-1: Calendar data plane: shared DAV discovery and the CalDAV client

Read events from the CalDAV server (Radicale) as the source of truth. Factor the address book's RFC 6764 discovery into a shared internal/dav package, wrap go-webdav/caldav as internal/calendar, add the [caldav] config, and model events with timezone-aware recurrence. No local events table and no mirror.

### Tasks

### v0.3-1.1 Shared DAV discovery and CalDAV client

**Depends on:** none

internal/dav holds the RFC 6764 discovery path (/.well-known/caldav -> current-user-principal -> calendar-home-set) that the address book now delegates to; internal/calendar wraps emersion/go-webdav/caldav (list calendars, create-if-missing via Extended MKCOL, calendar-query window, get/put/delete) and authenticates with the session mail credential from the vault, never logging it. New [caldav] config (url, calendar_name, env overrides) mirroring [carddav].

**Acceptance criteria:**

- address book and calendar share one discovery implementation
- default calendar created via Extended MKCOL when none exists
- calendar-query time-range REPORT drives the agenda window
- unit tests over httptest cover discovery, create-if-missing, query, get/put/delete

**File targets:** `internal/dav/`, `internal/calendar/`, `internal/config/config.go`, `docs/configuration.md`

### v0.3-1.2 Event model and recurrence/timezone handling

**Depends on:** v0.3-1.1

Event domain type (UID, summary, start/end, all-day, location, notes, calendar, recurrence rule, timezone) round-tripping iCalendar via emersion/go-ical. Expand recurrences over the agenda window (RRULE COUNT/UNTIL, RDATE, EXDATE) DST-correct via rrule-go, plus RECURRENCE-ID overrides; keep TZID/VTIMEZONE as authored and convert for display; default new events to the user's timezone. Resilient per-event parsing surfaces a warning instead of blanking the view.

**Acceptance criteria:**

- iCalendar parse/serialise round-trip is safe
- RRULE/RDATE/EXDATE expansion is DST-correct
- RECURRENCE-ID overrides and all-day events handle correctly
- TZID is preserved as authored

**File targets:** `internal/calendar/`

---

## Phase v0.3-2: Agenda view, event CRUD, and recurrence edits

The user-facing calendar: an agenda of upcoming events grouped by day, event create/edit/delete behind auth + CSRF, multi-calendar preferences, and the single-occurrence vs whole-series edit model.

### Tasks

### v0.3-2.1 Agenda view and event CRUD

**Depends on:** v0.3-1.1, v0.3-1.2

/calendar agenda over a live calendar-query window, grouped by day with per-calendar colour dots, a visibility legend, and an empty state. Event create/edit/delete routes follow the htmx/message-action shape behind requireAuth + CSRF; the event form covers title, when, all-day, recurrence, timezone, notes, calendar; multiple calendars merge into one agenda with colour/visibility preferences in migration 0007_calendar_prefs.sql.

**Acceptance criteria:**

- agenda groups events by day over the agreed window
- event CRUD routes are requireAuth + CSRF guarded
- multi-calendar prefs persisted (migration 0007)
- empty state and refresh behaviour are handled

**File targets:** `internal/web/`, `templates/`, `migrations/0007_calendar_prefs.sql`

### v0.3-2.2 Single-occurrence vs series edits

**Depends on:** v0.3-1.2

Editing an occurrence writes a RECURRENCE-ID override and leaves the master and its RRULE untouched; editing the series rewrites the master while keeping its overrides; deleting an occurrence cancels it (STATUS:CANCELLED override) and deleting a series removes it. The UI asks which scope applies and the server honours it — a missing or unparseable scope on a recurring event is an error, not a silent default.

**Acceptance criteria:**

- occurrence edit writes a RECURRENCE-ID override, series edit rewrites the master
- occurrence vs series delete both implemented
- server rejects an empty scope on a recurring event
- authored recurrence rules survive unrelated edits

**File targets:** `internal/calendar/`, `internal/web/`

---

## Phase v0.3-3: Verification and release closeout

Prove the calendar paths both live and hermetically, then close the release.

### Tasks

### v0.3-3.1 Live Radicale and hermetic calendar verification

**Depends on:** v0.3-2.1, v0.3-2.2

tests/integration TestCalDAVClientRoundTrip runs the internal/calendar client against the real Radicale deployment (discover, create/edit-occurrence/read/delete) and skips cleanly when unavailable. tests/faketier drives the same client against an in-process CalDAV server (go-webdav handler + in-memory backend) covering discover/create/query/get/put/delete with no external service. Calendar terms added to GLOSSARY.md; [caldav] documented in configuration.md and deployment.md; ./scripts/ci.sh prints CI OK.

**Acceptance criteria:**

- live CalDAV round-trip passes against Radicale (or skips cleanly)
- hermetic faketier covers the calendar paths in CI
- GLOSSARY and config/deployment docs current
- ./scripts/ci.sh prints CI OK

**File targets:** `tests/integration/caldav_test.go`, `tests/faketier/`, `GLOSSARY.md`, `docs/configuration.md`, `docs/deployment.md`

### v0.3-3.2 v0.3 release closeout

**Depends on:** v0.3-1.1, v0.3-1.2, v0.3-2.1, v0.3-2.2, v0.3-3.1

Close the release: CHANGELOG v0.3 section and docs/release-notes-v0.3.md, refresh the README feature matrix and GLOSSARY, add the v0.3 blueprint record, take a whole-release independent reviewer pass, and tag v0.3 through the tag-only Release workflow.

**Acceptance criteria:**

- CHANGELOG v0.3 section in the ## [vX.Y.Z] form the release job extracts
- docs, blueprint, and release notes current; reviewer pass done; tag v0.3 cut

**File targets:** `.scratch/webmail-v0.3/issues/12-v0.3-closeout.md`, `CHANGELOG.md`, `docs/release-notes-v0.3.md`, `README.md`, `GLOSSARY.md`, `docs/blueprint.json`

### Verification Gates

- Full local gate green (gofmt, build, vet, race tests, integration)
  ```sh
  ./scripts/ci.sh
  ```
- Independent reviewer pass on the release as a whole

---

## Phase v0.4-1: htmx 4.0.0 runtime upgrade

Upgrade the vendored, self-hosted htmx bundle from 2.0.4 to 4.0.0 with no build step or npm dependency, apply the mechanical 4.0 port (explicit attribute inheritance and the htmx:phase:action event scheme), adopt 4.0's swap-all error-response handling with server-rendered fragments, and replace the removed upload-progress bar with an in-flight indicator. Behaviour-preserving: no user-visible feature, schema, or config change.

### Tasks

### v0.4-1.1 Vendor htmx 4.0.0 and apply the mechanical port

**Depends on:** none

Replace static/htmx.min.js with the byte-identical htmx.org@4.0.0 artifact (sha256 + SRI recorded in docs/frontend.md), still self-hosted with no CDN and no frontend build step. Port every template and script: hx-disabled-elt to hx-disable; event listeners renamed to htmx:config:request / htmx:before:request / htmx:after:request / htmx:after:swap with detail read from evt.detail.ctx.*; and the one place that relied on 2.x implicit inheritance, templates/partials/filters.html, fixed with hx-target:inherited / hx-swap:inherited and pinned by a regression test.

**Acceptance criteria:**

- static/htmx.min.js is htmx 4.0.0, byte-identical to the published artifact and self-hosted
- no hx-disabled-elt remains; event listeners use the htmx:phase:action names and evt.detail.ctx
- filters.html carries hx-target:inherited/hx-swap:inherited, pinned by a regression test

**File targets:** `static/htmx.min.js`, `templates/`, `static/`, `docs/frontend.md`

### v0.4-1.2 Swap-all error fragments and the compose upload indicator

**Depends on:** v0.4-1.1

Drop the transitional noSwap override: htmx 4 swaps every response except 204/304, so htmx-reachable error bodies render fragments (a renderError floor plus section-specific renderComposeStatus/renderMessageStatus) instead of http.Error plain text; browser resource fetches in part.go stay plain text. Replace the removed htmx:xhr:progress upload bar with an indeterminate htmx-indicator on the compose form, inherited by the Send button via hx-indicator:inherited.

**Acceptance criteria:**

- no htmx-reachable error path yields plain text; part.go stays plain text
- no noSwap override and no upload-progress bar remain in templates/
- compose form shows an in-flight htmx-indicator for autosave and Send

**File targets:** `templates/`, `internal/server/`, `static/`

### v0.4-1.3 v0.4 htmx 4 verification and release closeout

**Depends on:** v0.4-1.1, v0.4-1.2

Run npx htmx.org@4.0.0 upgrade-check -- . against the repo and classify every finding (only the intentional hx-disable rename and confirmed false positives remain), take the full local gate green including the real-stack integration suite, update docs/frontend.md and add docs/adr/0012-htmx-4-runtime.md, record the CHANGELOG v0.4 section and release-notes-v0.4.md, add the v0.4 blueprint phase and re-render docs/BLUEPRINT.md, add v0.4 to the CI branch filters, and take a whole-release independent reviewer pass.

**Acceptance criteria:**

- upgrade checker run recorded with no unclassified finding
- full gate green (gofmt, build, vet, tests including integration)
- frontend/ADR/CHANGELOG/release notes and the CI filter updated
- whole-release reviewer pass done

**File targets:** `docs/frontend.md`, `docs/adr/0012-htmx-4-runtime.md`, `CHANGELOG.md`, `docs/release-notes-v0.4.md`, `docs/blueprint.json`, `docs/BLUEPRINT.md`, `.gitea/workflows/ci.yaml`

### Verification Gates

- Full local gate green (gofmt, build, vet, tests including integration)
  ```sh
  ./scripts/ci.sh
  ```
- htmx 4 upgrade checker clean (no unclassified finding): npx htmx.org@4.0.0 upgrade-check -- .

---

## Phase v0.5-1: Calendar depth and the browser smoke harness

Close the UI-shaped v0.3 calendar limitations and give the browser smoke checks a versioned home: a whole-series-edit merge fix, day/week/month views, VALARM reminders parsed from events, and the out-of-repo probe moved into a nested tools/browser-smoke module. No schema or configuration change.

### Tasks

### v0.5-1.1 Series edit merges onto the parsed master

**Depends on:** none

A whole-series calendar edit applied the form's fields onto the parsed master instead of rebuilding it, so authored EXDATE/RDATE/STATUS and unmodelled properties such as ORGANIZER survive.

**Acceptance criteria:**

- A series edit preserves authored EXDATE/RDATE/STATUS and unmodelled properties
- Pinned by a handler test that fails on the rebuild

**File targets:** `internal/server/calendar.go`, `internal/calendar/event.go`

### v0.5-1.2 Browser smoke harness as a nested module

**Depends on:** none

Move the throwaway chromedp probe into tools/browser-smoke as a nested Go module (cmd/smoke, cmd/diag), so the checks are versioned but the main module keeps no browser dependency and go test ./... stays hermetic.

**Acceptance criteria:**

- tools/browser-smoke is a nested module excluded from the parent build
- Root go.mod/go.sum unchanged
- cmd/smoke/cmd/diag reproduce the probe results

**File targets:** `tools/browser-smoke/`, `AGENTS.md`, `docs/dev-environment.md`

### v0.5-1.3 Day/week/month calendar views

**Depends on:** none

Add view=day|week|month alongside the agenda over one window/expand/place pipeline: a fixed 6x7 month grid with Monday-first, local-midnight windows, bookmarkable view/date navigation, and click-a-day-cell to create.

**Acceptance criteria:**

- Windows are local midnights and a DST day is its true length
- The 42-cell month grid covers leading/trailing days
- Navigation and day-cell create work in the browser harness

**File targets:** `internal/server/calendar.go`, `templates/partials/calendar.html`, `static/app.css`

### v0.5-1.4 Calendar alarms (open-tab reminders)

**Depends on:** none

Parse VALARM (ACTION:DISPLAY, relative/absolute TRIGGER including RELATED=END, description fallback) and surface the next 24h as open-tab browser notifications behind a consent control.

**Acceptance criteria:**

- VALARM is parsed and attached to occurrences
- Pending reminders render CSP-safely
- The browser check sees the consent control

**File targets:** `internal/calendar/event.go`, `internal/server/calendar.go`, `static/calendar-alarms.js`

### Verification Gates

- Full local gate green
  ```sh
  ./scripts/ci.sh
  ```
- Browser smoke harness green
  ```sh
  cd tools/browser-smoke && go run ./cmd/smoke
  ```

---

## Phase v0.5-2: Email-based invitations (iMIP)

Add calendar invitations over the existing SMTP/IMAP path (iMIP) because the reference CalDAV server exposes no scheduling: an attendee/organizer/SEQUENCE model, sending REQUEST/CANCEL as a disposition-less text/calendar part, and receiving REQUEST/REPLY/CANCEL with RSVP. Unsigned (no S/MIME), with a prompt on arrival and confirmation before an organizer reply is applied.

### Tasks

### v0.5-2.1 iMIP design note

**Depends on:** none

Pin the model, MIME structure, identity mapping, SEQUENCE/DTSTAMP rules, and receive/RSVP rules against RFC 6047/5546/5545.

**Acceptance criteria:**

- RFC-cited design note
- Ready for 06-08 to implement without re-deciding

**File targets:** `docs/research/v0.5/imip-invitations.md`

### v0.5-2.2 Attendee and organizer model

**Depends on:** none

Make ORGANIZER, ATTENDEE (PARTSTAT/CN/ROLE/RSVP/CUTYPE) and SEQUENCE first-class on calendar.Event, encoded Del-then-Add so the raw clone cannot duplicate them.

**Acceptance criteria:**

- Parse/encode round-trip preserves the parameters
- A no-op save neither duplicates nor reorders
- The merge-on-edit path keeps them

**File targets:** `internal/calendar/event.go`

### v0.5-2.3 Send invitations (method=REQUEST / CANCEL)

**Depends on:** none

A compose CalendarPart emitted as the last part of multipart/alternative with no Content-Disposition; an iTIP encode that sets METHOD/CALSCALE and a fresh DTSTAMP; and the event form sending REQUEST per attendee on save and CANCEL on delete.

**Acceptance criteria:**

- The calendar part has no Content-Disposition and carries method/component
- Attendees receive REQUEST; a significant change bumps SEQUENCE and resends
- A failed send is retryable and resends with the stored SEQUENCE
- A removed attendee receives CANCEL

**File targets:** `internal/compose/message.go`, `internal/calendar/itip.go`, `internal/server/calendar.go`, `internal/server/calendar_invite.go`

### v0.5-2.4 Receive invitations and RSVP

**Depends on:** none

Keep text/calendar parts in the parser; correlate ORGANIZER/ATTENDEE to send-as identities; prompt on an incoming REQUEST (writing nothing until the user chooses); confirm an organizer-side REPLY before applying it, newer-wins on SEQUENCE.

**Acceptance criteria:**

- A REQUEST renders the prompt and writes nothing
- Accept sends REPLY and stores the event
- A newer REQUEST refreshes the stored copy
- A REPLY mutates only on confirm; an older SEQUENCE is ignored

**File targets:** `internal/mailparse/`, `internal/server/invitation.go`, `templates/partials/message-invite.html`

### v0.5-2.5 v0.5 closeout and release

**Depends on:** none

Release notes, CHANGELOG, blueprint phase, README matrix, ADR-0013, and the tag/release.

**Acceptance criteria:**

- Release notes and CHANGELOG carry a v0.5 section
- ADR-0013 records the iMIP decision
- The whole-release review passes

**File targets:** `docs/release-notes-v0.5.md`, `CHANGELOG.md`, `docs/adr/0013-imip-invitations.md`, `README.md`

### Verification Gates

- Full local gate green
  ```sh
  ./scripts/ci.sh
  ```

---

## Phase v0.5-3: Deferred out of v0.5 (accepted limitations)

What remains of the v0.5 deferred list is recorded as accepted limitations in docs/release-notes-v0.5.md and, where inherent, in docs/release-notes-v0.8.md. It no longer reads as a backlog: the DTSTAMP tie-break/stale-REQUEST gate and the removed-attendee CANCEL gap shipped in v0.8 (task v0.8-1.4), and the month/week/day views, invitations, and series-edit field preservation shipped in v0.5. A task with status "inherent" is a permanent limitation with no planned work; "deferred" is genuine open work.

### Tasks

### v0.5-3.2 Unsigned invitations (no S/MIME)

**Depends on:** none

Inherent, not deferred. RFC 6047 requires S/MIME authentication for iMIP, and certificate handling, trust, and UI are a project of their own; the app sends and receives unsigned invitations per ADR-0013, mitigated by identity correlation and a confirmation step. There is no planned work to sign them.

**Acceptance criteria:**

- limitation recorded in the v0.5 release notes

**File targets:** `docs/release-notes-v0.5.md`, `docs/adr/0013-imip-invitations.md`

### v0.5-3.4 Calendar sharing and per-calendar ACLs

**Depends on:** none

Inherent, not deferred. The reference CalDAV server (Radicale) advertises no DAV access-control, no schedule-inbox/outbox, and no calendarserver-sharing (docs/research/v0.5/radicale-calendar-capabilities.md), so per-calendar sharing and ACLs are not buildable against it. The old bundle also listed open-tab alarms and the missing hour grid: alarms are now background/best-effort (v0.6) and the hour grid with drag/resize and keyboard moves shipped in v0.8 (task v0.8-1.5), and its drag and resize controls were then removed at v2.0 (commit `1524c82`).

**Acceptance criteria:**

- limitation recorded in the v0.5 release notes

**File targets:** `docs/release-notes-v0.5.md`, `docs/research/v0.5/radicale-calendar-capabilities.md`

---

## Phase v0.6-1: Offline / PWA and background calendar alarms

Make the app installable and useful on a flaky or absent network, and move calendar reminders to the service worker. Offline is a service worker caching rendered pages (no client data layer), and only whole pages are cached after the browser smoke harness showed that stale-while-revalidate on htmx fragments served the previous answer for every interaction. No schema or configuration change.

### Tasks

### v0.6-1.1 Web app manifest, registration, installability

**Depends on:** none

Serve /sw.js at the origin root and /manifest.webmanifest with a 192/512/maskable icon set; link the manifest and theme-color from the layout, load a failure-tolerant registration script, and name worker-src/manifest-src in the CSP.

**Acceptance criteria:**

- Both routes are public with the right content types and headers
- The manifest parses with 192/512/maskable icons that exist
- The CSP names worker and manifest sources

**File targets:** `static/manifest.webmanifest`, `static/sw.js`, `static/pwa.js`, `internal/server/routes.go`, `internal/server/middleware.go`, `templates/base.html`

### v0.6-1.2 App-shell cache, read-only offline, offline banner

**Depends on:** none

Versioned shell precache; navigations network-first with a cache fallback; static cache-first; htmx fragments and mutations never intercepted; the rendered-page cache is separate and purged when the session ends.

**Acceptance criteria:**

- An offline reload serves the cached page with the banner
- A POST is never cached or replayed
- The page cache is purged on session end so a second user cannot read the first user's mail
- Old shell caches are dropped on activate

**File targets:** `static/sw.js`, `static/pwa.js`, `static/offline.html`, `static/app.css`, `internal/server/pwa_test.go`

### v0.6-1.3 Background calendar alarms

**Depends on:** none

The page posts its pending-alarm list to the worker, which schedules it and raises the notification with no tab open; the worker re-requests the schedule on activate and periodicsync, focuses the app on click, and clears the schedule on session end.

**Acceptance criteria:**

- A due alarm shows a notification with no tab open (best-effort)
- Clicking it focuses the app or opens /calendar
- No notification without permission
- The schedule is re-requested so an edited event is not kept

**File targets:** `static/sw.js`, `static/calendar-alarms.js`

### v0.6-1.4 Verification, ADR, docs, release

**Depends on:** none

Extend the browser smoke harness with service-worker and offline checks, record ADR-0014 and the release notes, and close the release.

**Acceptance criteria:**

- The browser smoke run is green with the new checks
- ADR-0014 and the docs are consistent with what shipped
- The whole-release review passes

**File targets:** `tools/browser-smoke/cmd/smoke/main.go`, `docs/adr/0014-offline-service-worker.md`, `docs/release-notes-v0.6.md`, `CHANGELOG.md`

### Verification Gates

- Full local gate green
  ```sh
  ./scripts/ci.sh
  ```
- Browser smoke harness green
  ```sh
  cd tools/browser-smoke && go run ./cmd/smoke
  ```

---

## Phase v0.6-2: Deferred out of v0.6 (accepted limitations)

The v0.6 deferred items are recorded as accepted limitations in docs/release-notes-v0.6.md. The whole-event reply-ledger gap shipped in v0.9 (task v0.6-2.3). Queued actions/client-side calendar sync remains genuine open work (status "deferred") and is blocked on superseding ADR-0014, whose decision rules out IndexedDB, a client renderer, and queued actions and whose consequences say a client store "would be a new ADR"; guaranteed background reminders are inherent (status "inherent") — no planned work.

### Tasks

### v0.6-2.1 Queued actions and client-side calendar sync

**Depends on:** none

Open work, not shipped. Offline is read-only and page-shaped: no Background Sync of compose/flags/RSVP, no IndexedDB store, and no client-side calendar kept fresh by sync-collection/sync-token. Implementing it requires superseding ADR-0014, whose decision point 1 rules out IndexedDB, a client renderer, and queued actions, and whose consequences say a client store "would be a new ADR" — so this stays deferred until that ADR is written, not merely coded.

**Acceptance criteria:**

- limitation recorded in the v0.6 release notes

**File targets:** `docs/release-notes-v0.6.md`

### v0.6-2.2 Guaranteed background reminders

**Depends on:** none

Inherent, not deferred. Browsers do not guarantee background or alarm delivery: the service worker can be suspended between events, and there is no push channel or Notification Triggers support, so a reminder can be missed while no tab is open. v0.6 ships best-effort periodic-sync alarms; there is no planned work to make delivery guaranteed.

**Acceptance criteria:**

- limitation recorded in the v0.6 release notes

**File targets:** `docs/release-notes-v0.6.md`

### v0.6-2.3 Reply ledger survives a whole-event edit

**Depends on:** none

Shipped in v0.9 (task v0.9-1.1). A whole-event edit rebuilds the ATTENDEE lines wholesale in internal/calendar/event.go, so the per-attendee X-WEBMAIL-RESP-* reply ledger was dropped and a later out-of-order REPLY was applied rather than rejected (benign last-applied-wins); ADR-0013 also records that parameters on rebuilt ORGANIZER/ATTENDEE lines are dropped on re-encode. calendar.ReapplyAttendeeResponseRevisions now copies the stored X-WEBMAIL-RESP-SEQ/-DTSTAMP ledger from the prior body onto the matching rebuilt ATTENDEE lines on every model-rebuilding write — the whole-event edit, the occurrence save/cancel through the shared putEventsPendingCancels seam, and the stored-copy rebuild in storeAttendeeResponse — while Event.component() still strips both properties on every rebuild, so they never reach the wire. v0.8 had fixed only the analogous CANCEL ledger (task v0.8-1.4).

**Acceptance criteria:**

- limitation recorded in the v0.6 release notes

**File targets:** `docs/release-notes-v0.6.md`

---

## Phase v0.7-1: Embedded SQLite backend (Postgres default, SQLite opt-in)

Add a second storage backend so a small single-instance install can run one binary and one file without a database service, while keeping Postgres the default so an existing deployment is untouched. The cost is the storage seam, not SQLite: the data layer is small, the realtime bus is in-process (no LISTEN/NOTIFY), and no query uses CopyFrom/batch. The CGO-free build is made an enforced property, since the chosen driver (modernc.org/sqlite) is a C-to-Go port and the release binary must stay self-contained. One behaviour contract, held by a cross-driver conformance suite, keeps the two backends from drifting.

### Tasks

### v0.7-1.1 Enforce the CGO-free build

**Depends on:** none

Pin CGO_ENABLED=0 on the CI build steps, the whole release job, and scripts/ci.sh, so a future cgo dependency fails the build instead of failing late on a machine without a C toolchain and silently dropping the self-contained static binary. The race detector still needs cgo, so the constraint is a build guarantee, not a whole-job environment.

**Acceptance criteria:**

- A cgo-requiring dependency makes go build ./... fail under CGO_ENABLED=0
- The race step still runs with cgo, so coverage/race results are unchanged
- ./scripts/ci.sh passes end to end

**File targets:** `.gitea/workflows/ci.yaml`, `.gitea/workflows/release.yaml`, `scripts/ci.sh`

### v0.7-1.2 Storage seam, backend selection, and ADR-0015

**Depends on:** v0.7-1.1

Introduce internal/storage (a Backend of interface-typed seams plus Open) and select the driver at startup, choosing the smallest seam that lets a second backend exist without turning every query into an interface. Postgres is the default and the only previously-available driver, so a Postgres deployment is unchanged. Config gains storage.driver and a [sqlite] block, and ADR-0015 records the dual-backend decision, the CGO-free driver choice, and the single-writer/local-disk limits; the study is the evidence base.

**Acceptance criteria:**

- The server builds and runs unchanged against Postgres
- config.example.toml documents both backends; an invalid selection fails validation with a clear message
- ADR-0015 matches the shipped seam

**File targets:** `internal/storage/storage.go`, `internal/storage/postgres.go`, `internal/config/config.go`, `config.example.toml`, `docs/adr/0015-sqlite-storage-backend.md`

### v0.7-1.3 SQLite repositories behind the seam

**Depends on:** v0.7-1.2, v0.7-1.4

Implement the SQLite counterpart of every repository the app consumes (users, sessions and vault rotation, rate limiting, settings, calendar prefs, identities, the mailbox index, the envelope cache, the render cache, and search) with database/sql and modernc.org/sqlite. The driver opens with WAL, busy_timeout(5000), foreign_keys(1), _txlock=immediate, unix-second timestamps, StrictPragmas(true), and a bounded pool (8/8); connection-scoped state is set through the DSN, never Exec. cmd/migrate and cmd/webmail-rotate-key route through the seam so either driver works, and sessions.last_seen is inserted explicitly because the SQLite schema cannot default it to a real timestamp.

**Acceptance criteria:**

- Each repository passes its unit tests against SQLite
- Behaviour matches Postgres on the paths the conformance suite covers
- No pgx type leaks into the SQLite implementation
- A SQLite vault rotation round-trips in a test

**File targets:** `internal/storage/sqlite/`, `cmd/migrate/main.go`, `cmd/webmail-rotate-key/main.go`

### v0.7-1.4 Dual migrations and the cross-driver conformance suite

**Depends on:** v0.7-1.2

Split the migrations into migrations/postgres/ (byte-identical to before) and migrations/sqlite/ in lockstep, behind a dialect-aware runner that keeps pg_advisory_xact_lock for Postgres and a no-op for SQLite, which serialises writers anyway. Then hold the two drivers to one behaviour contract with a table-driven conformance suite (20 cases) run against a Postgres store and a SQLite store, plus schema-drift checks covering nullability and every ON DELETE. The SQLite half is hermetic (a temp file per test), so CI runs it; the Postgres half stays the pre-release gate.

**Acceptance criteria:**

- Both migration sets reach the same schema version and table/column set
- The conformance suite runs green for both drivers
- A deliberate divergence in either implementation fails the suite
- The SQLite half needs no external service

**File targets:** `migrations/postgres/`, `migrations/sqlite/`, `internal/store/migrate.go`, `internal/storage/conformance/`, `migrations/schema_test.go`

### v0.7-1.5 Ops runbook, docs, and the v0.7 release closeout

**Depends on:** v0.7-1.3, v0.7-1.4

Give an operator what running a SQLite instance needs: a VACUUM INTO backup procedure (never cp while running; the -wal/-shm files travel with the database), PRAGMA optimize on shutdown, ANALYZE after large syncs, PRAGMA integrity_check, the 0600 file permissions the encrypted vault requires, local-disk-only, and one instance per file. Record the accepted limitations (single writer, local disk, no data-migration tool, ASCII-only case folding, unix-second truncation) in ADR-0015 and the release notes, add the CHANGELOG section and README matrix row, and take an independent reviewer pass before tagging.

**Acceptance criteria:**

- Every doc above is updated and consistent with what shipped
- gofmt/build/vet/go test ./... (incl. integration) pass and the cgo-free build step is green
- The whole-release review passes

**File targets:** `docs/deployment.md`, `docs/release-notes-v0.7.md`, `CHANGELOG.md`, `README.md`, `docs/configuration.md`

### Verification Gates

- Full local gate green
  ```sh
  ./scripts/ci.sh
  ```
- Cross-driver conformance suite green for both drivers
  ```sh
  go test ./internal/storage/conformance/...
  ```
- Browser smoke harness green against a SQLite-backed instance
  ```sh
  cd tools/browser-smoke && go run ./cmd/smoke
  ```
- Independent reviewer pass on the release as a whole

---

## Phase v0.7-2: Deferred out of v0.7 (accepted limitations)

What remains of the v0.7 deferred list is recorded as accepted limitations in docs/release-notes-v0.7.md and docs/release-notes-v0.8.md. It no longer reads as a backlog: the SQLite-to-Postgres migration tool and FTS5 search shipped in v0.8 (tasks v0.8-1.2 and v0.8-1.3), and multi-writer/horizontal scale-out is reclassified as inherent (status "inherent"). Postgres remains the default and the scale answer.

### Tasks

### v0.7-2.3 Multi-writer and horizontal scale-out

**Depends on:** none

Inherent, not deferred. SQLite is one writer per database file by design and its WAL mode belongs on local disk, so a single instance cannot be horizontally scaled out; a cold sync's batched write can make a concurrent session Touch wait up to the busy timeout (5 s, non-fatal). Postgres is the scale answer — scaling an install is choosing Postgres, and the v0.8 migration tool (task v0.8-1.2) moves it there. No planned work.

**Acceptance criteria:**

- limitation recorded in the v0.7 release notes

**File targets:** `docs/release-notes-v0.7.md`, `docs/release-notes-v0.8.md`

---

## Phase v0.8-1: FTS5 search, store migration, OFD locking, re-derivable CANCEL, and the calendar hour grid

Close the v0.7 debt and the last substantial v0.5 calendar item: enable SQLite OFD locking in code rather than by an operator variable, add a SQLite-to-Postgres data-migration tool so a small install can graduate, back SQLite search with an FTS5 trigram index, make a failed removed-attendee CANCEL re-derivable, and give the day/week calendar a real hour grid with drag-move, drag-resize, and keyboard moves. Corrected at v2.0: the drag-move, drag-resize and keyboard-move controls were removed by commit `1524c82` (`calendar: drop pointer drag and resize; the whole event box opens the editor`), because the pointer-capture handler was what swallowed a press on the event title; the hour grid, its real time axis and its DST-exact placement remain, and the event block is one anchor that opens the editor. Postgres remains the default; for a Postgres deployment there is no schema or configuration change.

### Tasks

### v0.8-1.1 Enable SQLite OFD locking in code

**Depends on:** none

Call sqlite.OFDLocking(true) before the first connection opens, so a SQLite deployment takes OFD locks with no environment variable. A POSIX record lock belongs to the (process, inode) pair, so any unrelated close() could strip SQLite's transaction locks, while an OFD lock survives it. ErrOFDLockingUnavailable and ErrOFDLockingTooLate are logged, never fatal, and the mode actually in effect is logged after the ping. MODERNC_SQLITE_OFD_LOCK stays a real escape hatch (=0 switches OFD locks off).

**Acceptance criteria:**

- A SQLite deployment takes OFD locks without any environment variable
- Startup still succeeds where OFD locks are unavailable
- docs/deployment.md no longer presents the variable as required
- Tests pin the call order, both tolerated errors, and the escape hatch

**File targets:** `internal/storage/sqlite/sqlite.go`, `internal/storage/sqlite/ofd_internal_test.go`, `docs/deployment.md`

### v0.8-1.2 SQLite to Postgres data-migration tool

**Depends on:** none

cmd/webmail-migrate-store over internal/storage/migratestore copies every durable table through upserts keyed on the real primary keys, in FK order, one transaction per table, so a re-run is idempotent and an interrupted run resumes. users.id and identities.id keep their values (OVERRIDING SYSTEM VALUE) and both identity sequences are advanced, so the next created row cannot collide. bytea, jsonb, inet, and boolean conversions are pinned by tests, and a per-table row-count mismatch exits non-zero. The migrated state passes the cross-driver conformance suite. message_render and rate_limit are opt-in (-include-render-cache, -include-rate-limit).

**Acceptance criteria:**

- The app starts against Postgres with the same users, sessions, identities, preferences, cached envelopes, and rendered messages
- A re-run is a no-op and an interrupted run resumes
- The identity sequence is left correct (no collision, no id reuse)
- A row-count mismatch exits non-zero with a clear message
- The migrated state passes the cross-driver conformance suite

**File targets:** `cmd/webmail-migrate-store/main.go`, `internal/storage/migratestore/`, `docs/deployment.md`

### v0.8-1.3 FTS5-backed SQLite search

**Depends on:** none

A SQLite-only FTS5 index (migrations/sqlite/0008_envelope_fts.sql) over subject, from, and to, maintained by AFTER INSERT/DELETE/UPDATE OF envelope triggers so a flags-only write never churns it. The trigram tokenizer keeps MATCH a case-insensitive substring match and folds Unicode case for terms of three or more runes; terms shorter than three runes fall back to the original JSON scan. Postgres search is untouched. Measured on a 10k-envelope corpus: the index is ~2.54 ms vs ~24.07 ms for the scan, against ~6.98 ms for the Postgres scan.

**Acceptance criteria:**

- A SQLite search returns the same rows as before for the patterns the conformance suite exercises
- Rebuilding the FTS index from scratch reproduces the index
- Benchmarks run under go test -bench for both backends
- A deleted or flag-changed envelope is not returned by a later search

**File targets:** `migrations/sqlite/0008_envelope_fts.sql`, `internal/storage/sqlite/cache.go`, `internal/storage/conformance/conformance.go`, `docs/benchmarks.md`

### v0.8-1.4 Re-derivable removed-attendee CANCEL

**Depends on:** none

The outstanding removed-attendee CANCELs are stored on the resource as X-WEBMAIL-CANCEL-PENDING, one address per property, written in the same PUT as the edit (durable before any mail leaves) and cleared per attendee as each CANCEL is delivered; ordering is send-then-clear, bounding a crash to a duplicate CANCEL (benign under RFC 5546 newer-wins) rather than a loss. Every write re-applies mergePendingCancels, so an unrelated edit, a later removal, an occurrence write, or a whole-series delete cannot destroy the ledger, and the property is stripped on every rebuild (REQUEST, CANCEL, REPLY). A save that leaves a non-empty ledger surfaces an invitation retry, and the whole-series delete flushes the outstanding ledger before removing the resource.

**Acceptance criteria:**

- A failed removed-attendee CANCEL is re-derivable and retryable
- Exactly one CANCEL is sent per removed attendee across save and retry
- No CANCEL is sent for an attendee who was never removed

**File targets:** `internal/calendar/`, `internal/server/calendar_invite.go`, `templates/partials/calendar.html`

### v0.8-1.5 Calendar hour grid with drag, resize, and keyboard moves

**Depends on:** none

Day and week views render a real hour grid: the time axis steps one real hour (spring-forward skips 02:00, fall-back repeats 01:00) and an event is placed by the elapsed fraction of its column's local-midnight window, exact across a 23- or 25-hour DST day. Events drag to move and drag a bottom handle to resize, snapping to 15 minutes, with the same moves from the keyboard and focus restored across the htmx swap. The grid is an enhancement: the form and cell-click paths still work and it degrades without JavaScript (no inline script under script-src 'self'). The browser harness CALENDAR-GRID check exercised drag, resize, and two keyboard moves against the live stack. Corrected at v2.0: commit `1524c82` deleted `static/calendar-grid.js` and with it the document pointer listeners, the move threshold, the capture, the resize handle, the arrow-key handlers, the post-swap focus restoration and the hidden save form they submitted through; the block is now one anchor over its whole box, so a press anywhere opens the editor and Tab and Enter/Space reach it natively. The CALENDAR-GRID smoke check now presses the box body and then Tabs to the block and presses Enter. The dragging acceptance criterion above is superseded by that commit; the grid's placement and DST criteria stand.

**Acceptance criteria:**

- Day/week events render at their true position and height, including across a DST transition day
- Dragging and resizing persist the new times (browser harness) and an invitation-bearing event still follows the invitation rules
- The form path still works with the grid present and the grid is keyboard reachable
- Month and agenda views are unchanged

**File targets:** `internal/server/calendar.go`, `templates/partials/calendar.html`, `static/calendar-grid.js`, `tools/browser-smoke/`

### Verification Gates

- Full local gate green
  ```sh
  ./scripts/ci.sh
  ```
- Cross-driver conformance suite green for both drivers
  ```sh
  go test ./internal/storage/conformance/...
  ```
- Browser smoke harness green against the live stack (CALENDAR-GRID)
  ```sh
  cd tools/browser-smoke && go run ./cmd/smoke
  ```
- Independent reviewer pass on the release as a whole

---

## Phase v0.9-1: v0.9 follow-ups: reply/CANCEL ledgers, retry affordances, hour-grid DST cosmetics, blueprint status annotation, and the release

The v0.9 effort closes residuals recorded out of v0.8: the reply ledger did not survive a resource-rebuilding edit (unlike the v0.8 CANCEL ledger) and the occurrence-delete CANCEL had no retry affordance; the invitation-retry page still looked like an editor; the hour grid dropped a successful retry out of the grid and mislabelled the DST week axis and a midnight-less day. It also annotates the original 37-task MVP plan with a verified status and records this effort in the plan of record. The docs sweep and v0.9 release closeout (ticket v0.9-1.6) completes the effort.

### Tasks

### v0.9-1.1 Reply ledger survives a whole-event edit

**Depends on:** none

calendar.ReapplyAttendeeResponseRevisions copies the stored X-WEBMAIL-RESP-SEQ/-DTSTAMP ledger from the prior body onto the matching rebuilt ATTENDEE lines and is applied on every model-rebuilding write: the whole-event edit, the occurrence save/cancel (through the shared putEventsPendingCancels seam), and the stored-copy rebuild in storeAttendeeResponse. Event.component() still strips both properties on every rebuild, so they never reach the wire.

**Acceptance criteria:**

- The reply ledger survives a whole-event edit, an occurrence write, and a series delete
- After an edit, a REPLY for a superseded revision is still rejected and a newer one applied
- Neither ledger property ever appears in an outgoing REQUEST, CANCEL or REPLY body

**File targets:** `internal/calendar/event.go`, `internal/calendar/reply.go`, `internal/server/calendar.go`, `internal/server/invitation.go`

### v0.9-1.2 Invitation retry is an unambiguous, non-editable action

**Depends on:** none

When InviteRetry is set and DeleteRetry is not, calendar-form delegates to a read-only calendar-invite-retry panel carrying only csrf_token, path, uid and invite_retry, so no edit a submit could discard exists. The delete-retry variant stays on the editable branch, and a save that failed before writing still renders editable fields. The panel copy is trigger-neutral because the same flag covers an owed removal CANCEL.

**Acceptance criteria:**

- A rendered invite-retry page presents no control that accepts edits and then discards them
- Submitting the retry resends the stored invitation with the stored SEQUENCE and does not duplicate the event
- The delete-retry affordance still works and is still distinguishable
- A save that failed before writing still renders an editable form

**File targets:** `templates/partials/calendar.html`, `static/app.css`

### v0.9-1.3 Occurrence-delete retry and clear-all CANCEL identity

**Depends on:** none

An occurrence delete now flushes the removal-CANCEL ledger after writing the STATUS:CANCELLED override and re-renders a read-only calendar-occurrence-retry form scoped to the occurrence, so a failed CANCEL is retryable without becoming a whole-series delete. The ledger keeps one X-WEBMAIL-CANCEL-PENDING property per removed attendee, now carrying X-WEBMAIL-CANCEL-ORGANIZER and -ORGANIZER-CN so a retried clear-all CANCEL carries the same ORGANIZER, CN and From as the first attempt; a v0.8 address-only ledger still reads.

**Acceptance criteria:**

- An occurrence-level delete whose CANCEL failed is retryable from the rendered page, and retrying does not delete the series
- A retried clear-all CANCEL carries the same ORGANIZER and From as the first attempt, including the CN
- Exactly one CANCEL per removed attendee across the failed attempt and the retry; no CANCEL for an attendee who was never removed
- The ledger property still never reaches the wire

**File targets:** `internal/server/calendar.go`, `internal/server/calendar_invite.go`, `internal/calendar/reply.go`, `templates/partials/calendar.html`

### v0.9-1.4 Hour-grid retry re-render and DST axis cosmetics

**Depends on:** none

The invitation-retry panel carries the hidden view/date fields the submitting form came from, so a successful retry from a day/week grid re-renders that grid rather than the agenda. Each hourgrid-day column builds its own hour marks, so a label always sits on the line it names across a 23- or 25-hour DST column. dayStart/addDays give calendar-date arithmetic that resolves a missing midnight to the day's first real instant, fixing America/Havana and the midnight-less day keys.

**Acceptance criteria:**

- A successful invitation retry submitted from the day/week grid re-renders the grid, not the agenda
- Week-axis hour labels agree with the column they label across a DST transition (pinned test)
- America/Havana is pinned with the correct hour marks for the transition day
- No regression in block placement for the existing pinned zones

**File targets:** `internal/server/calendar.go`, `templates/partials/calendar.html`, `static/app.css`

### v0.9-1.5 Blueprint MVP status annotation

**Depends on:** none

Every task in the original MVP phases 1-8 carries a status verified against the tree rather than assumed, and the v0.9-1 phase records this effort. The stale AGENTS.md pointer to .scratch/webmail-v0.1/issues/ is replaced by the version-scoped .scratch/<version>/issues/ convention.

**Acceptance criteria:**

- Phases 1-8 tasks carry a status that matches the code, and any deliberate omission is explained in the resolution
- v0.9-1 exists and lists this effort's tickets with their statuses
- docs/BLUEPRINT.md is regenerated and consistent with the JSON
- AGENTS.md no longer points at a stale effort directory

**File targets:** `docs/blueprint.json`, `docs/BLUEPRINT.md`, `AGENTS.md`

### v0.9-1.6 Docs sweep, release notes, and release

**Depends on:** v0.9-1.1, v0.9-1.2, v0.9-1.3, v0.9-1.4, v0.9-1.5

Strike what this effort shipped from the v0.6-2 deferred list and the v0.8 release-notes residuals, record the remaining ones honestly, note that offline queued actions stay deferred and need a superseding ADR, and update docs/release-notes-v0.9.md, CHANGELOG.md and the README version matrix. Run the full gate including the browser smoke harness; the tag and Gitea publish follow this commit.

**Acceptance criteria:**

- No shipped item is still listed as deferred; no deferred item is implied done
- The ADR-0014 contradiction is recorded, not hidden
- All gates green, including the browser smoke run
- v0.9 tagged and published with the webmail-linux-amd64 asset

**File targets:** `docs/release-notes-v0.9.md`, `CHANGELOG.md`, `README.md`, `docs/blueprint.json`, `docs/BLUEPRINT.md`

### Verification Gates

- Full local gate green
  ```sh
  ./scripts/ci.sh
  ```
- Browser smoke harness green against the live stack
  ```sh
  cd tools/browser-smoke && go run ./cmd/smoke
  ```
- Independent reviewer pass on the release as a whole

---

## Phase v1.0-1: v1.0: the stability promise — a compatibility policy, a threat model, an upgrade path, and the release

v1.0 is a stability promise, not a feature milestone: the promise is that the interfaces are frozen with a stated deprecation policy, that an operator can run and upgrade it, and that its security properties are known and attacked. This phase writes the contract (config keys, HTTP routes and storage schema frozen; the plugin hook bus explicitly excluded as an internal seam), models the threats, reviews them (a decision-consistency pass, an adversarial pass, and a prepared brief for the external human review that this environment cannot perform), adds health/readiness endpoints, enforces the quality gate in CI, proves a tested upgrade path from v0.9 with a downgrade story, resolves the long-deferred live QUOTA/ManageSieve question by declaring those paths unsupported and testing their degradation, adds the dry-run to the existing key-rotation CLI, and ships. Live QUOTA and ManageSieve stay in the tree; application-UI i18n, Prometheus metrics and the supported scale envelope are explicitly out of 1.0.

### Tasks

### v1.0-1.1 Define v1.0: scope, compatibility policy and support envelope

**Depends on:** none

Write the v1.0 contract: the frozen interfaces (config sections, HTTP routes, storage schema, with the plugin hook API explicitly excluded), the deprecation policy, the support envelope, the supported upgrade sources (v0.9 only), and the deliberately-unaddressed list (i18n/WCAG, metrics, live QUOTA/ManageSieve, queued offline actions, sharing/ACLs, plugin loading, the unstated scale envelope). Relabel docs/plugins.md as a design document rather than a contract, add the v1.0 phase to the plan of record, and link the contract from the README.

**Acceptance criteria:**

- The compatibility document states the frozen interfaces, the deprecation policy, the support envelope and the supported upgrade sources, and is reachable from README.md
- Every config section, route family and migration file named in it exists in the tree
- The hook API appears explicitly as not frozen, and docs/plugins.md no longer reads as a contract
- The i18n/a11y non-decision and the unsupported server paths are stated rather than omitted

**File targets:** `docs/compatibility.md`, `docs/plugins.md`, `README.md`, `docs/blueprint.json`, `docs/BLUEPRINT.md`

### v1.0-1.2 Threat model for a credential-holding webmail

**Depends on:** none

Model the assets (mail content, the IMAP/SMTP credentials in the vault, the vault and session keys, the envelope cache) and the boundaries (browser, reverse proxy, IMAP/SMTP, CardDAV/CalDAV, Postgres/SQLite), with abuse cases and the mitigation each one relies on, tying mitigations to the code and the ADRs that implement them.

**Acceptance criteria:**

- Every asset and trust boundary is named, with the abuse cases against it
- Each claimed mitigation names where it is implemented and which test covers it
- Accepted risks are stated as accepted, with a reason, rather than omitted

**File targets:** `docs/security/threat-model.md`, `docs/adr/`

### v1.0-1.3 Independent security review

**Depends on:** v1.0-1.2

Attack the threat model's mitigations: a decision-consistency pass across the threat model, the ADRs and the code; a separate adversarial pass against the sanitizer, the render boundary, the session/vault path, iMIP, and the auth/rate-limiting path; and a self-contained brief so a human reviewer can start immediately, covering scope, non-goals and the exit condition. Parts 1 and 2 ran and their findings were resolved or recorded (see v1.0-2.1). No status is set on purpose: part 3, the external human review, cannot be performed in an agent environment and must not be claimed. Ticket 03 in .scratch/webmail-v1.0/issues/ is ready-for-human for the same reason.

**Acceptance criteria:**

- Every mitigation the threat model claims is attacked at least once, with the result and evidence recorded
- Findings are ticketed or explicitly accepted, never left as prose
- The human-review brief exists and names scope, non-goals and the exit condition; the ticket is labelled ready-for-human and says an agent cannot execute it

**File targets:** `docs/security/`, `docs/agents/triage-labels.md`

### v1.0-1.4 Health/readiness endpoint

**Depends on:** v1.0-1.1

Add liveness and readiness endpoints (readiness bounded by a timeout, unauthenticated and leaking nothing), document what to probe and alert on, and record that a metrics surface was deliberately not added.

**Acceptance criteria:**

- Liveness and readiness endpoints exist, leak no sensitive information, and document their semantics
- Readiness has a bounded timeout and reports the not-ready case rather than hanging
- No metrics endpoint is added and the omission is recorded

**File targets:** `internal/server/routes.go`, `docs/deployment.md`

### v1.0-1.5 Enforce the quality gate in CI

**Depends on:** v1.0-1.1

Turn the coverage report into an enforced threshold (fail below 80%) and add a shrinkage check that fails when a package loses its tests or a new package ships with none, with docs stating that the number is enforced and how to reproduce a failure.

**Acceptance criteria:**

- The build fails when coverage falls below 80%, demonstrated
- The build fails when a package loses its tests, demonstrated
- Coverage documentation states the threshold is enforced

**File targets:** `scripts/ci.sh`, `.gitea/workflows/ci.yaml`, `docs/coverage.md`

### v1.0-1.6 Tested upgrade path and downgrade story

**Depends on:** v1.0-1.1

Prove the upgrade from v0.9 on both storage backends, show the resulting schema and data match a fresh migration, and write an explicit downgrade story: what happens on a binary downgrade, how to return to the previous release, and where the boundary is.

**Acceptance criteria:**

- An upgrade from v0.9 is tested on both backends and matches a fresh migration
- The downgrade story is written and its limits are stated plainly
- The guide states that releases before v0.9 upgrade through v0.9 first

**File targets:** `docs/deployment.md`, `tests/integration/`

### v1.0-1.7 Resolve the unverified server paths (v0.2-5)

**Depends on:** v1.0-1.1

Keep the live QUOTA and ManageSieve code, declare those paths unsupported in 1.0, and test the degradation instead: a server without the quota plugin shows unavailable rather than hanging, a refused ManageSieve port reports the rules page as unavailable, and the skip reason is legible in CI.

**Acceptance criteria:**

- The deferred live QUOTA/ManageSieve tasks no longer read as deferred but as unsupported in 1.0, with the reason
- Degradation is tested for both features with a bounded timeout and no silent failure
- No skip remains that a reader could mistake for a broken test

**File targets:** `docs/compatibility.md`, `docs/deployment.md`, `docs/blueprint.json`, `tests/integration/`

### v1.0-1.8 Session-encryption key rotation: dry-run and verification

**Depends on:** v1.0-1.1

Rotation already shipped in v0.2 (v0.2-2.2, ADR-0010) with the webmail-rotate-key CLI, the read-side keyring and idempotent resume; this task adds the dry-run promised for 1.0 and demonstrates the guarantees the contract claims — idempotent skip, interrupted-run readability, key_id bookkeeping, and that plaintext never leaves the process.

**Acceptance criteria:**

- --dry-run reports rows per key and writes nothing, asserted by a test
- Each claimed guarantee is backed by a named test, or reported as not held
- ADR-0010 records the operating contract including the dry-run

**File targets:** `cmd/webmail-rotate-key/main.go`, `internal/session/rotate.go`, `internal/session/rotate_test.go`, `docs/adr/0010-session-key-rotation-keyring.md`, `docs/configuration.md`

### v1.0-1.9 Release v1.0

**Depends on:** v1.0-1.2, v1.0-1.3, v1.0-1.4, v1.0-1.5, v1.0-1.6, v1.0-1.7, v1.0-1.8

Gate the release on the promises being backed by artefacts rather than asserted, sweep the docs, update the plan of record, and publish: release notes, CHANGELOG, README matrix, tag and the static release asset.

**Acceptance criteria:**

- Every v1.0 promise is backed by an artefact or recorded as explicitly outstanding
- No shipped item reads as deferred and no deferred item reads as done
- The full gate and the browser smoke harness are green, and the published binary reports v1.0

**File targets:** `docs/release-notes-v1.0.md`, `CHANGELOG.md`, `README.md`, `docs/blueprint.json`

### Verification Gates

- Full local gate green
  ```sh
  ./scripts/ci.sh
  ```
- Browser smoke harness green against the live stack
  ```sh
  cd tools/browser-smoke && go run ./cmd/smoke
  ```
- Independent reviewer pass on the release as a whole, partitioned by angle

---

## Phase v1.0-2: Deferred out of v1.0: security follow-ups from the adversarial pass

The v1.0 adversarial security pass found no P0/P1 — the credential/mail-data blocker held — but left nine findings that are hardening rather than release blockers. Four were originally deferred (the CAPABILITY-probe bound, the unstamped-REQUEST tie-break, the service-worker page-cache age, and the vault row-identity binding); all nine are now fixed, each with the test that pins it. They are ticketed in .scratch/webmail-v1.0/issues/10-security-followups.md: gating X-Forwarded-Proto on the trusted-proxy check, naming the stalled-mail-server threat the bound now defends against, bounding the four CAPABILITY probes, rejecting an equal-SEQUENCE REQUEST with no DTSTAMP, bounding the service-worker page-cache age, serving image/svg+xml as an attachment, closing the check-then-act lockout race, sliding the rate-limit window, and binding row identity into the vault AAD.

### Tasks

### v1.0-2.1 Security follow-ups from the v1.0 adversarial pass

**Depends on:** none

The nine findings above, each now fixed with a test (or explicitly accepted with a reason), with the corresponding claim in docs/security/threat-model.md updated so the document and the code cannot drift apart again. Shipped: the issue file .scratch/webmail-v1.0/issues/10-security-followups.md is resolved, and every finding is either fixed with the test that pins it or accepted with a recorded reason, with the corresponding claim in docs/security/threat-model.md corrected.

**Acceptance criteria:**

- Each finding is fixed with a test, or accepted with the reason recorded
- docs/security/threat-model.md is updated for whatever is fixed

**File targets:** `docs/security/threat-model.md`, `.scratch/webmail-v1.0/issues/10-security-followups.md`

---

## Phase v1.2-1: The UI review and the everforest design language

v1.2 is a design-language release, not a feature release. A rendered-evidence review of v1.0 (screenshots across light/dark and desktop/phone, plus WCAG measurement of every token pair) found the palette accessible and the interface structurally wrong: unusable at phone width, no persistent announcement surface, unguarded destructive actions, and controls that had no styling at all. ADR-0016 records the direction (everforest, dark first) and, unusually for an ADR here, retracts three of the review's own findings because the implementation disproved them. Dark shipped on the v1.1 branch; v1.2 adds light, the mobile shell, a contrast gate that tests both palettes, and the accessibility mechanism.

### Tasks

### v1.2-1.1 Mobile shell and message list

**Depends on:** none

One-row app bar with a native details menu, one search field with a filters disclosure, a folder chip strip, and two-line message cards below 48rem. Size and Flags columns dropped, unread carried by weight plus a dot, row markup extracted into one shared partial used by the list, search and realtime paths. Introduces .btn-primary and .btn-danger.

**Acceptance criteria:**

- No horizontal overflow at 390x844, first row within 260px of the top
- 1440x900 unchanged except the intended column/unread changes
- Existing test assertions on message-row, data-message-row and the table classes still hold

### v1.2-1.2 Contrast gate and DESIGN.md drift check

**Depends on:** none

Parses both :root palettes out of the served stylesheet and asserts an explicit role table: text roles at 4.5, control boundaries at 3.0, --border the single documented exemption, pairs skipped only when a token is absent from that palette. A second test hand-parses DESIGN.md frontmatter and asserts it equals the dark block, so documentation drift fails CI without a YAML dependency.

**Acceptance criteria:**

- Every pair is reported with its measured ratio
- A misspelt token name fails rather than being skipped
- go.mod unchanged

### v1.2-1.3 Everforest light palette

**Depends on:** none

The light block becomes everforest light with the same hue-preserved fitted-ink rule as dark, and the control rules leave the dark media query so both themes style inputs and buttons from tokens. Two values moved from the ADR's arithmetic because they had to satisfy a tighter background: text-muted and border-control.

**Acceptance criteria:**

- Light control boundary measured at 3.29 on the panel and 3.10 on the workspace
- Dark block unchanged
- Contrast gate asserts light boundary pairs instead of skipping them

### v1.2-1.4 Accessibility mechanism

**Depends on:** none

Persistent polite and assertive regions fed by static/ui.js from whatever a swapped fragment announces; three server-rendered confirmation views for message, contact and identity deletion; field-level aria-describedby/aria-invalid via an opt-in data-error-for mapping that clears itself when the error goes; focus moved after the four measured swap cases and left alone on a folder switch; first validation of search dates; duplicate keyboard-shortcuts block removed.

**Acceptance criteria:**

- A settings save announces into the polite region
- The delete path lands focus on its confirm heading
- A folder switch keeps focus on the folder link
- Login keeps its single generic alert
- No aria-busy anywhere

---

## Phase v1.3-1: Phase C: the four surfaces, the login panel, and the reminder move

v1.2 closed the palette, the mobile shell, the contrast gate and the accessibility mechanism, and deliberately stopped before the four remaining surfaces. v1.3 gives each surface its own ticket: one-line message headers with a single action row and a container-only 72ch measure; a compose field grid with a primary Send, a secondary Save draft and a styled native attachment input; one settings form idiom grouped by fieldsets with per-section Save; a one-row calendar toolbar, month as the default view, and reminder consent moved from the calendar to settings while the scheduler stays where alarms are computed; and a login panel with prose measures. CalDAV event colours are deliberately left as the user chose them upstream. No palette or control-token change: the v1.2 contrast gate must stay green untouched.

### Tasks

### v1.3-1.1 Message view: one-line headers, one action row, 72ch measure

**Depends on:** none

Compact one-line header rows with a right-aligned date and To/Cc behind a native details; the action row moves below the headers so Reply, Forward and Delete are visible without scrolling. Reply becomes the primary action, Delete the danger ghost, all keeping their existing routes and confirm fragment. The measure is a container rule on the plain-text pre and the iframe element only; nothing is injected into the sandboxed srcdoc. Shipped with a review fix: the recipients row is omitted when neither To nor Cc exists, and a negative-control test pins it. The full-address summary plus expanded list is an accepted duplicate announcement.

**Acceptance criteria:**

- Plain-text and HTML bodies are capped at 72ch; actions are visible before the body
- From is one line, the date is right-aligned, To/Cc expand natively and stay in the HTML
- No horizontal overflow at 390x844; the delete link still reaches the confirmation
- The exact iframe opening tag is unchanged (frame tests pass)

**File targets:** `templates/partials/message.html`, `static/app.css`

### v1.3-1.2 Compose: field grid, primary Send, styled attachment input

**Depends on:** none

A shared label/field grid with full-width subject and a textarea of at least 40vh; Send becomes the primary action and Save draft the secondary one. The native multiple file input is styled from the control tokens and compose.js lists the chosen names. Autosave, the sent guard and the composing header are unchanged. Shipped with a safety review fix: Save draft is first in DOM and visual order and Send is the accent-filled primary to its right, so implicit submission (Enter in a field) saves a draft instead of sending, and focus order matches the screen. The native file input is styled and listed by static/compose.js.

**Acceptance criteria:**

- Fields align on a grid; subject and textarea span the width; textarea at least 40vh
- Send primary, Save draft secondary; both still post to their existing routes
- Chosen files are listed; the native input still works with JS off
- Autosave and the no-draft-after-send guard still hold

**File targets:** `templates/partials/compose.html`, `static/compose.js`, `static/app.css`

### v1.3-1.3 Settings: one form idiom, section fieldsets, per-section Save

**Depends on:** none

Preferences, each send-as identity and the add-identity form become fieldsets with legends and labels above fields. Each section keeps its own Save inside the fieldset; the preference Save is the only primary and stays sticky in its section. Identity error association and the delete-confirm path are preserved. Shipped as one fieldset idiom per section with per-section Save; the preferences Save is the only primary and stays sticky. Identity error association and the delete-confirm path are preserved. The sticky overlay while scrolling is accepted.

**Acceptance criteria:**

- Every group is a fieldset with a non-empty legend
- Saving preferences does not post identities and vice versa
- Identity aria-describedby/aria-invalid and the delete-confirm link still work
- The v1.2 announcement and focus hooks still fire

**File targets:** `templates/partials/settings.html`, `static/app.css`

### v1.3-1.4 Calendar: one toolbar row, month default, reminder consent in settings

**Depends on:** v1.3-1.3

The period nav, view switcher and New event share one toolbar row at desktop and wrap deliberately at phone width. parseCalendarView falls back to month; agenda remains an explicit view. Reminder consent moves to a settings section while the pending-alarm list and scheduler stay on the calendar; calendar-alarms.js separates consent from scheduling and never posts an empty schedule. The calendar letter-spacing overrides are removed. CalDAV event colours are left untouched. Shipped: month is the default view and the save path still reads the posted view, so an edit with no view re-renders the agenda (pinned by test). The toolbar is one grid row at desktop and two deliberate rows at phone width. Reminder consent lives in settings while the pending list and scheduler stay on the calendar; calendar-alarms.js guards both schedule posts against an empty list. The smoke probe moved with the control. The four calendar letter-spacing overrides were removed; CalDAV event colours are untouched.

**Acceptance criteria:**

- Bare /calendar renders month and marks Month current; ?view=agenda still works
- One toolbar row at 1440x900 and at most two deliberate rows at 390x844
- Settings shows the reminder consent and its state; a settings page never posts an empty schedule
- Reminders still fire from the calendar after permission is granted in settings
- The colour filter stays a fieldset/legend and event colours are unchanged

**File targets:** `templates/partials/calendar.html`, `templates/partials/settings.html`, `static/calendar-alarms.js`, `static/app.css`, `internal/server/calendar.go`, `internal/server/assets_test.go`

### v1.3-1.5 Login panel, prose measure, z-index scale

**Depends on:** none

Login gains a centred panel with a readable measure and a primary Sign in, keeping the generic anti-enumeration alert and the fragment swap contract. Help prose gets a 72ch measure. The stacking scale is documented once; no value changes without a stated collision. Shipped: login is a single centred panel that is its own swap target, prose is capped at 72ch, and the stacking scale is documented without changing a value.

**Acceptance criteria:**

- Login is a single centred panel on both themes and both widths
- The htmx error path swaps in place without nesting a second panel
- Help prose is capped at 72ch
- The z-index scale is documented and unchanged unless a collision is reported

**File targets:** `templates/partials/login.html`, `templates/partials/help.html`, `static/app.css`

### v1.3-1.6 Close v1.3: plan of record, changelog, release notes, DESIGN

**Depends on:** v1.3-1.1, v1.3-1.2, v1.3-1.3, v1.3-1.4, v1.3-1.5

All surface tasks are marked shipped in the blueprint and BLUEPRINT.md is regenerated. The changelog and release notes record every user-visible change and accepted limitation, including the month default and the reminder-consent move. DESIGN.md describes the shipped measures and reminder location without touching the palette tables. Final gate runs on the merged branch; tagging remains the maintainer's call. The close: blueprint statuses, rendered BLUEPRINT.md, changelog, release notes and DESIGN.md updated; full gate green on the merged branch. Tagging remains the maintainer call.

**Acceptance criteria:**

- All v1.3-1.x tasks shipped with descriptions matching the merged code
- BLUEPRINT.md is generated and drift-free
- Changelog and release notes cover the changes and limitations
- DESIGN.md reflects measures and reminder location; drift check green
- Full gate green on the merged branch

**File targets:** `docs/blueprint.json`, `docs/BLUEPRINT.md`, `CHANGELOG.md`, `docs/release-notes-v1.3.md`, `DESIGN.md`

### Verification Gates

- Formatting, build and vet
  ```sh
  gofmt -l . && CGO_ENABLED=0 go build ./... && go vet ./...
  ```
- Full test suite, including the contrast gate and accessibility tests
  ```sh
  go test ./...
  ```
- Independent reviewer pass per ticket, bounded to the commit and acceptance criteria

---

## Phase v1.4-1: Phase D: branding chrome and the carried cleanups

v1.2 changed the palette and v1.3 the surfaces; both left the browser-facing chrome on the pre-everforest placeholder. ADR-0016 decision 8 deferred the theme-color meta, the manifest colours and the icon marks on purpose, so this is the last recorded follow-up from that direction. v1.4 makes the tab strip, the PWA title bar, the splash and the installed icon carry everforest tokens; derives the expected values from static/app.css in a test instead of a second colour table; and closes the two v1.3 findings that merged report-only (a sticky preferences Save that can dock over a focused field, and a duplicated test doc comment). It also corrects the one stale blueprint status left from v1.0. No mail, calendar, storage or protocol behaviour changes, and no palette or control token moves.

### Tasks

### v1.4-1.1 Chrome colours: media-scoped theme-color in both documents, manifest to everforest

**Depends on:** none

templates/base.html and static/offline.html carry an un-scoped dark --bg theme-color first and a media=(prefers-color-scheme: light) light --bg second, so a browser without media support falls back to the dark-normative value. The manifest's background_color and theme_color become the dark workspace, because a manifest cannot follow the OS theme. A new test derives the expected values from the served static/app.css so a palette change that forgets the chrome fails instead of drifting. Shipped: two media-scoped theme-color metas in base.html and offline.html (un-scoped dark first, light override second), the manifest's background_color and theme_color at the dark workspace, and a new branding test that derives every expected value from the served static/app.css so a palette change cannot leave the chrome behind.

**Acceptance criteria:**

- Both documents carry the two theme-color metas in the required order with --bg values
- The manifest names the dark workspace for theme_color and background_color; every other field is unchanged
- The new test fails if a --bg token changes without the chrome changing with it
- No #2b6cb0 remains in a served resource; existing PWA tests pass untouched

**File targets:** `templates/base.html`, `static/offline.html`, `static/manifest.webmanifest`, `internal/server/branding_test.go`

### v1.4-1.2 Icon mark: recolour the three PNGs, keep the geometry

**Depends on:** none

The three icons are a flat #2b6cb0 square with a white envelope, exactly two hard-edged colours, with no drawing source in the repo and no SVG rasteriser in the dev environment. The shipped geometry is recoloured rather than redesigned: surface #2d353b and envelope #d3c6aa, at the same sizes and mode, with the maskable safe zone untouched. scripts/recolour-icons.py records the one-shot mapping, and a pixel test pins the two colours (derived from app.css) and proves the maskable envelope stays inside the safe zone. Shipped: the three icons recoloured to the dark --surface/--text pair at their original sizes and RGB mode, maskable padding untouched, with scripts/recolour-icons.py recording the one-shot mapping (it refuses an unexpected colour) and a pixel test pinning both the palette and the safe circle.

**Acceptance criteria:**

- All three PNGs carry exactly the surface/text pair at their original dimensions and mode
- The maskable variant's envelope stays inside the safe zone, proven from the pixels
- The script reproduces the committed bytes from the pre-change images and refuses an unexpected colour
- The manifest icon declarations and TestManifestServedAndValid are unchanged

**File targets:** `static/icons/icon-192.png`, `static/icons/icon-512.png`, `static/icons/icon-maskable-512.png`, `scripts/recolour-icons.py`, `internal/server/icons_test.go`

### v1.4-1.3 Carried cleanups: sticky Save scroll clearance and the duplicate doc comment

**Depends on:** none

The two v1.3 findings that merged report-only. The settings fields, scoped as .settings .settings-field so the login panel keeps its default scroll behaviour, gain a scroll-margin-bottom larger than the Save's sticky offset, so a field that comes to rest at the viewport edge is scrolled clear of the sticky preferences Save; the Save keeps its edge and remains the section's only primary. The duplicated fakeIdentityStore doc comment is removed. No palette, token or non-settings rule changes. Shipped: .settings .settings-field carries a scroll-margin-bottom larger than the Save's sticky offset so a field cannot come to rest under the dock; the rule is scoped to settings so the login panel, which reuses the field class, is unchanged. The duplicated fakeIdentityStore comment is gone. Review follow-up made the stylesheet test fail on a missing or unparseable offset instead of silently skipping the comparison.

**Acceptance criteria:**

- The preferences Save is still sticky, still the only primary in its section, and identity Saves stay secondary
- A field focused near the viewport bottom clears the dock, pinned by the stylesheet test
- The fakeIdentityStore comment appears once and go vet stays quiet
- No palette or non-settings rule changed; the contrast gate and DESIGN.md drift check pass

**File targets:** `static/app.css`, `internal/server/settings_css_test.go`, `internal/server/identity_internal_test.go`

### v1.4-1.4 Close v1.4: blueprint, ADR correction, changelog, release notes, DESIGN

**Depends on:** v1.4-1.1, v1.4-1.2, v1.4-1.3

All branding tasks are marked shipped in the blueprint and BLUEPRINT.md is regenerated. ADR-0016 records the branding outcome beside its original deferral instead of replacing it. The changelog and release notes name the tab and PWA chrome, the splash, the icon palette and the settings focus clearance, and record that a manifest cannot follow the OS theme. DESIGN.md gains the chrome without touching the tokens the drift check reads. The stale v1.0-2.1 task moves to shipped because its issue file is resolved with every finding fixed or accepted; v1.0-1.3 stays unset with its outstanding external human review stated. Final gate runs on the merged branch; tagging remains the maintainer's call. Shipped: blueprint phase and statuses, the regenerated BLUEPRINT.md, the ADR-0016 resolution beside its original deferral, a chrome section in DESIGN.md, the v1.4 changelog entry and release notes, and the plan/spec statuses. v1.0-2.1 was corrected to shipped; v1.0-1.3 keeps no status because its part 3, the external human review, is still outstanding. Full gate green; tagging remains the maintainer's call.

**Acceptance criteria:**

- The v1.4-1.x tasks are shipped with descriptions matching the merged code; BLUEPRINT.md is generated and drift-free
- v1.0-2.1 is shipped and matches its resolved issue file; v1.0-1.3 states the outstanding human review and keeps no status
- ADR-0016 records the outcome beside the deferral, and DESIGN.md describes the chrome without touching drifting tokens
- Changelog and release notes cover the changes and the accepted limitation; no secret appears
- Full gate green on the merged branch

**File targets:** `docs/blueprint.json`, `docs/BLUEPRINT.md`, `docs/adr/0016-ui-design-direction.md`, `CHANGELOG.md`, `docs/release-notes-v1.4.md`, `DESIGN.md`

### Verification Gates

- Formatting, build and vet
  ```sh
  gofmt -l . && CGO_ENABLED=0 go build ./... && go vet ./...
  ```
- Full test suite, including the contrast gate and the accessibility tests
  ```sh
  go test ./...
  ```
- Independent reviewer pass per ticket, bounded to the commit and acceptance criteria

---

## Phase v1.5-1: Triage & attention: the v1.5 interaction layer

v1.4 finished the visual language and the browser chrome; the list was still a reader, not a triage tool. v1.5 adds the interaction layer the external survey identified as transferable to an IMAP client: a list header with a server-side quick filter, a density preference and an unread divider, checkbox selection with a contextual action bar, batch flag/delete, UID MOVE with a native destination picker, two auto-created attention folders, a dedicated cache-first search page, sender context, and a minimal online/offline footer. It is additive-only: delete stays expunge-with-confirm, threading is a separate follow-up, and there is no undo. The visual language is untouched; the client stays server-rendered htmx 4 with one small selection script and additions to keyboard.js and ui.js. The cut line is Core + Move first, then Attention, then Search.

### Tasks

### v1.5-1.1 List header and quick filter

**Depends on:** none

The mail header names the current folder and its total, and adds a quick filter scoped to that folder: one text input plus Unread/Flagged/Attachments chips. The filter runs server-side through a new EnvelopeStore.ListFiltered/CountFiltered pair (subject-or-from text, flag masks, attachment bit), resets the page to 1, writes q and the chips to the URL, and shows N matches while filtering. Both Postgres and SQLite implement the pair and share conformance cases. The existing advanced search form stays in the header until the dedicated search page lands. Shipped: the mail header names the folder and its total, and the quick filter — one text field plus Unread/Flagged/Attachments chips — swaps only #message-list on a debounced `input delay:250ms, search, change` trigger, resets the page to 1, writes q and the chips to the URL with hx-replace-url, and shows `N matches`. New EnvelopeStore.ListFiltered/CountFiltered pairs serve both backends and share conformance cases, and the Clear link rides in the swapped list fragment so it appears and disappears with the filter.

**Acceptance criteria:**

- Typing in the quick filter swaps only #message-list after a debounce; the count shows N matches; page resets to 1; the URL carries q and the chips
- Chips AND with the text, and the native GET fallback works with JavaScript off
- A no-match filter shows a specific empty state with a clear link; a truly empty folder keeps its own empty state
- Prev/next preserve the filter; changing folders drops it
- Both backends pass the same filtered-list conformance cases

**File targets:** `internal/cache/envelopes.go`, `internal/storage/sqlite/cache.go`, `internal/storage/conformance/conformance.go`, `internal/server/messages.go`, `internal/server/login.go`, `templates/partials/mail.html`, `templates/partials/message-list.html`, `static/app.css`

### v1.5-1.2 Density preference and the Earlier divider

**Depends on:** none

Add a server-side list_density preference (auto/compact/comfortable) to user_settings, with a migration for both backends, validation, and a Settings select. The list renders data-density on its root; auto keeps today's compact-wide/comfortable-narrow behaviour and the explicit values override at every width. Add an Earlier divider after the last unread row on page 1 only, in date order, hidden when there is no unread, on later pages, or while filtering. Shipped: `user_settings.list_density` (`auto`/`compact`/`comfortable`) arrives as an additive defaulted column in migrations/postgres/0008_user_density.sql and migrations/sqlite/0009_user_density.sql, is validated and saved in Settings, and renders as `data-density` on the list root, where the explicit values out-specify the viewport rule at every width. The Earlier divider is one labelled row after the last unread row on page 1 and is not drawn on later pages or while filtering. `webmail-migrate-store` migrates a pre-v1.5 SQLite source before copying, so the new column cannot break a v1.4 backup.

**Acceptance criteria:**

- auto reproduces the current table/card behaviour at 1440x900 and 390x844; compact and comfortable override at both widths
- The preference round-trips through user_settings on both backends and survives logout/login
- The divider appears exactly once at the unread/read boundary on page 1 and nowhere else
- The realtime list swap keeps the chosen density
- An unknown density is rejected with a clear message and is not saved

**File targets:** `migrations/postgres/0008_user_density.sql`, `migrations/sqlite/0009_user_density.sql`, `internal/store/settings.go`, `internal/storage/sqlite/cache.go`, `internal/server/settings.go`, `internal/server/login.go`, `internal/server/messages.go`, `templates/partials/settings.html`, `templates/partials/message-list.html`, `static/app.css`

### v1.5-1.3 Selection, action bar, and batch flag/delete

**Depends on:** none

Add a leading checkbox to the shared row partial and a contextual action bar that appears with a selection. Batch flag uses one UID STORE; batch delete uses the existing UIDPLUS/EXPUNGE path with one confirm that names the count and folder. Selection is keyed by folder+UID and preserved across a realtime OOB swap; a small static/selection.js owns the count, the bar's visibility, x/;/Esc integration, and the live-region announcement. The bar is sticky under the list header on desktop and fixed above the safe area on mobile. Shipped: every row gains a leading checkbox and the list a contextual action bar (sticky under the header, fixed above the safe area at 48rem and below) with Flag, Unflag, Delete and Clear. static/selection.js owns the selection: a Set keyed by folder + UID taken from the list root's `data-folder`, the checkbox sync, the count, the bar's visibility, the `#announce-polite` announcement, and its preservation across a realtime OOB swap. Batch flag is one UID STORE and updates the cached flags; batch delete renders a confirmation naming the count and folder before it expunges. The no-JS confirmation is a GET that carries the CSRF token in its URL, recorded as an accepted limitation because the route writes nothing.

**Acceptance criteria:**

- Checking rows shows the bar and the correct count; Clear empties it; x toggles the focused row; ; focuses the bar; Esc clears
- Batch flag sends one UID STORE and updates the cached flags; the list re-renders
- Batch delete confirms with count and folder, then expunges the set and re-renders
- A realtime OOB swap preserves checks for present UIDs and drops vanished ones; the count stays correct
- At 390x844 the bar is reachable, labelled, and does not cover the last row
- No new dependency, router, or client store

**File targets:** `internal/server/actions.go`, `internal/server/routes.go`, `internal/imap/flag.go`, `internal/imap/delete.go`, `templates/partials/message-list.html`, `templates/base.html`, `static/selection.js`, `static/ui.js`, `static/app.css`

### v1.5-1.4 Keyboard additions and the help dialog

**Depends on:** v1.5-1.1, v1.5-1.3

Extend keyboard.js with / (quick filter), x (selection), ; (action bar), and Esc (close the help dialog when it is open, otherwise clear the selection), and add a native dialog grouped Navigation/Reading/Actions/Bulk to the mail page. keyboardShortcuts gains a Group field and the new rows; /help and the dialog share the same table. The existing activate-a-real-control pattern and the observable webmail:shortcut event stay intact. Ctrl+K, l, and a are added by the tickets that own their features. Shipped: static/keyboard.js gains `/` (quick filter), `x` (selection), `;` (action bar), `Esc`, `l` (Reply Later), `a` (Set Aside) and `Ctrl+K` (search), and `?` opens a native `<dialog>` whose map is grouped Navigation/Reading/Actions/Bulk from the same `keyboardShortcuts` rows /help renders. An open dialog owns the keyboard — only `?` and `Esc` pass through — and `Esc` closes the dialog before it touches the selection, which supersedes the modal case of this ticket's acceptance wording. Corrected at v2.0: the `/help` surface and the app bar's Help destination were deleted by commit `cedfafc` (`layout: drop the Help destination and delete the /help surface`), so the native dialog is now the only rendering of `keyboardShortcuts` and the last acceptance criterion below has one side only; the rows and groups it shows are unchanged.

**Acceptance criteria:**

- ? opens a modal dialog; Esc, the close button, and the backdrop close it; focus returns to the trigger
- / focuses the quick filter; x toggles the focused row; ; focuses the action bar; Esc closes an open help dialog first, otherwise clears the selection
- Typing / in an input inserts a slash and does not steal focus
- The existing j k o/Enter r f d s bindings still pass
- /help and the dialog show the same rows and groups

**File targets:** `static/keyboard.js`, `internal/server/help.go`, `templates/partials/keyboard-shortcuts.html`, `templates/partials/mail.html`, `templates/partials/help.html`, `static/app.css`

### v1.5-1.5 Minimal online/offline footer

**Depends on:** none

Add a footer outside every htmx target with a role=status line that reads Online or Offline. A few lines in ui.js read navigator.onLine and listen for the online/offline events; there is no polling and no endpoint. The footer uses existing tokens and normal flow so it does not compete with the mobile action bar. Shipped: one `<footer class="app-footer">` outside #main and every htmx target carries a `role="status"` line that static/ui.js mirrors from `navigator.onLine` at load and on the browser's online/offline events. There is no polling, no request and no endpoint, the words carry the state rather than a colour, and the in-flow footer reserves the docked action bar's height while a selection is on screen.

**Acceptance criteria:**

- Every page renders exactly one footer after #main with the current connectivity text
- Toggling offline updates the text without a reload and announces each transition once
- The footer uses tokens, is readable in both themes, and does not overlap the mobile action bar
- No new network request is made

**File targets:** `templates/base.html`, `static/ui.js`, `static/app.css`

### v1.5-1.6 IMAP MOVE client and capability detection

**Depends on:** none

Add internal/imap/move.go with a Mover seam, UID MOVE, and ErrMoveUnsupported. The Mover selects the source once, sends one UID MOVE, removes the source cache rows, and invalidates the destination mailbox index so the next open cold-syncs. A MoveAvailable probe exposes the capability to the server; the fake tier advertises CapMove and covers single and batch moves plus the unsupported path. There is no COPY+DELETE fallback. Shipped: internal/imap/move.go adds the Mover seam, one RFC 6851 UID MOVE and ErrMoveUnsupported. The capability answer is asked once per pooled connection and cleared in `Pool.revive`; `Conn.Move` refuses without a prior successful probe, which is what keeps go-imap's silent COPY+STORE+EXPUNGE fallback unreachable. Source cache rows are deleted under the just-selected UIDVALIDITY, the destination mailbox index is invalidated, and a cleanup failure returns the move result together with the error.

**Acceptance criteria:**

- Single and batch moves succeed against the fake tier; source rows are gone and the destination shows the messages after a sync
- Without CapMove the probe reports unavailable and Move returns ErrMoveUnsupported without sending a command
- The destination mailbox_index row is invalidated after a successful move
- A cache-cleanup failure is logged and does not report the IMAP move as failed
- No fallback path exists in the code

**File targets:** `internal/imap/move.go`, `internal/imap/pool.go`, `internal/cache/index.go`, `internal/storage/sqlite/cache.go`, `internal/server/messages.go`, `internal/server/login.go`, `tests/faketier/fakeimap_test.go`

### v1.5-1.7 Batch move UI and destination picker

**Depends on:** v1.5-1.3, v1.5-1.6

When MoveAvailable, the action bar renders a native, indented folder select and a Move button. POST /mail/bulk/move validates the destination against the current tree, rejects the source folder, the empty set, and an oversized set, calls the Mover, re-renders the list preserving the quick filter/page, and announces Moved N to X. Without MOVE the control is absent. Batch move is immediate; only batch delete confirms. Shipped: the action bar renders an indented native folder select and a Move button only when the server advertises MOVE, and POST /mail/bulk/move validates the destination against the current tree before any command, keeps the quick filter, page and selection, and reports `Moved N to X` — with a warning rather than a failure when the destination index could not be invalidated. A full /mail render pays one extra folder LIST for the destination options, and only when MOVE is available.

**Acceptance criteria:**

- Selecting rows and a destination moves them in one command; the rows disappear and the status names the count and destination
- The select lists the folder tree indented, omits the current folder, and is keyboard-operable
- Without MOVE the control is absent and the rest of the bar still works
- Invalid destination or empty selection is rejected with a clear message and no IMAP command
- The quick filter, page, and chip state survive the re-render
- At 390x844 the select and button fit without horizontal overflow

**File targets:** `internal/server/actions.go`, `internal/server/routes.go`, `templates/partials/message-list.html`, `static/app.css`

### v1.5-1.8 Reply Later and Set Aside folders

**Depends on:** v1.5-1.4, v1.5-1.6

Add IMAP CREATE and an EnsureAttentionFolder helper. Reply Later and Set Aside are top-level folders created idempotently on first use, pinned after INBOX, and reached from the message actions and l/a. POST /mail/attention ensures the folder and moves the set with the Mover. When MOVE is unavailable the actions are hidden; existing folders remain ordinary folders. There is no focus page and no keyword model. Shipped: POST /mail/attention?which=reply-later|set-aside ensures the top-level folder with a LIST-first, idempotent IMAP CREATE and then sends one UID MOVE for the set; the two folders are pinned after INBOX in the sidebar and reached from the message actions and from `l`/`a`. Without MOVE neither the actions nor the shortcuts render, a CREATE failure leaves the message in place and reports the error, and there is no focus page and no keyword model.

**Acceptance criteria:**

- First use creates the folder if absent and moves the message; the folder appears in the sidebar with the message and its unread state
- A second use reuses the folder without a CREATE error
- Without MOVE neither the actions nor the shortcuts are offered; existing folders remain readable
- A CREATE failure shows an error and leaves the message in its source folder
- The tree pins the two folders after INBOX without disturbing the rest
- The chosen behaviour for a multi-selection is explicit and tested

**File targets:** `internal/imap/folders.go`, `internal/server/folders.go`, `internal/server/actions.go`, `internal/server/routes.go`, `templates/partials/message.html`, `templates/partials/folder-list.html`, `static/keyboard.js`, `internal/server/help.go`

### v1.5-1.9 Dedicated search page

**Depends on:** v1.5-1.1

Turn /mail/search into a dedicated page (full page on a normal request, fragment on htmx) and remove the seven-field form from the mail header. Add SearchAll to the envelope cache for cross-mailbox subject/from/to/date/flag queries, with results carrying their folder. A body term requires This folder and renders a clear scope error otherwise; there is no IMAP fan-out. Active criteria render as removable chips, paging preserves them, the last scope is remembered in a SameSite cookie, and Ctrl+K opens the page while / remains the quick filter. Shipped: GET /mail/search rendered a full page for a plain request and the results fragment for htmx from one shared result partial. Corrected at v2.0: that entry-path split is gone — commit `ed4dedf` (`search: the results page is the mailbox page`) answers a plain GET, an htmx region swap and a history restore with the mailbox document alike, and the swap names `#mail-pane` in `hx-select` so the region is taken out of the one document rather than served as a second kind of page (`internal/server/composition_internal_test.go`). SearchAll answers subject/from/to/date/flag queries across mailboxes from the envelope cache and carries each row's folder, a body term is refused unless `This folder` is chosen, active criteria render as removable chips that re-run from page 1, and the last scope is remembered in a SameSite cookie. The advanced form left the mail header, which keeps the quick filter; `/` and Ctrl+K split as decided.

**Acceptance criteria:**

- Ctrl+K opens the search page; / still focuses the quick filter
- A header-only search with All folders returns results from more than one folder, each labelled and linked correctly
- A body term with All folders shows the scope error; with This folder it uses the existing IMAP fallback
- Criteria are removable chips; removing one re-runs from page 1; paging preserves criteria and scope
- The mail header no longer contains the advanced form; the quick filter remains
- Both backends pass the cross-mailbox search conformance cases

**File targets:** `internal/cache/envelopes.go`, `internal/storage/sqlite/cache.go`, `internal/storage/conformance/conformance.go`, `internal/server/search.go`, `internal/server/routes.go`, `templates/partials/search.html`, `templates/partials/search-page.html`, `templates/partials/mail.html`, `static/keyboard.js`, `internal/server/help.go`

### v1.5-1.10 Sender context in the message header

**Depends on:** v1.5-1.9

Add FromAddress and a From this sender link to MessageView, opening the search page filtered by the exact address across all folders. Add an Add to contacts action only when the address is absent from the CardDAV address book and the book is available; it opens the contacts form prefilled. No dedicated sender page and no automatic contact creation. Shipped: MessageView carries FromAddress and a `From this sender` link that opens the search page filtered by the exact sender across all folders, plus `Add to contacts` only when CardDAV is available and lacks the address, prefilling the contacts form. Both are plain links on the From line, so they work with JavaScript off; the header row, the recipient disclosure and the 72ch measure are untouched.

**Acceptance criteria:**

- From this sender opens the search page filtered by the exact sender across all folders
- The link works with JavaScript off and via htmx when enabled
- Add to contacts appears only when the address is absent and CardDAV is available; saving creates the contact
- An existing contact shows no add link; an unavailable address book shows neither a dead link nor an error
- The message header keeps its current line, disclosure, and 72ch measure

**File targets:** `internal/server/message.go`, `templates/partials/message.html`, `internal/server/contacts.go`, `templates/partials/contacts.html`

### v1.5-1.11 Close v1.5: blueprint, ADR, compatibility, changelog, release notes, DESIGN

**Depends on:** v1.5-1.1, v1.5-1.2, v1.5-1.3, v1.5-1.4, v1.5-1.5, v1.5-1.6, v1.5-1.7, v1.5-1.8, v1.5-1.9, v1.5-1.10

Mark every v1.5-1.x task shipped whose ticket is resolved and reviewed, regenerate BLUEPRINT.md, and close the spec and map. DESIGN.md documents the new components without touching the colour contract; frontend.md records the selection script and the htmx boundary; compatibility.md lists the additive routes and column and states that delete semantics are unchanged. ADR-0017 records implementation corrections beside the original decision. CHANGELOG and release notes name every change and the accepted limitations (MOVE-only, no undo, auto-created folders, body search needs a folder). The full gate runs on the merged branch; tagging remains the maintainer's call. Shipped: every v1.5-1.x task carries `status: "shipped"` with a description matching the merged code, and docs/BLUEPRINT.md is regenerated by scripts/render-blueprint.py. The spec and map are closed; DESIGN.md documents the new components without touching the colour contract; docs/frontend.md records the selection script and the htmx boundary; docs/compatibility.md lists the additive routes and column and the unchanged delete semantics; ADR-0017 gains a Corrections from implementation section; CHANGELOG.md and docs/release-notes-v1.5.md name every user-visible change and accepted limitation. The full gate is green on the merged branch; tagging remains the maintainer's call.

**Acceptance criteria:**

- Every v1.5-1.x status matches its ticket and review; BLUEPRINT.md is generated and drift-free
- DESIGN.md documents the new components without changing the colour contract; the drift check passes
- compatibility.md lists every additive route/column and states delete semantics are unchanged
- ADR-0017 records implementation corrections, if any
- CHANGELOG and release notes cover every user-visible change and accepted limitation; no secret appears
- Full gate green on the merged branch

**File targets:** `docs/blueprint.json`, `docs/BLUEPRINT.md`, `docs/adr/0017-v1.5-interaction-model.md`, `DESIGN.md`, `docs/compatibility.md`, `docs/frontend.md`, `CHANGELOG.md`, `docs/release-notes-v1.5.md`, `.scratch/webmail-v1.5/spec.md`

### Verification Gates

- Formatting, build and vet
  ```sh
  gofmt -l . && CGO_ENABLED=0 go build ./... && go vet ./...
  ```
- Full test suite, including the fake tier, the contrast gate, the accessibility tests, and the DESIGN.md drift check
  ```sh
  go test ./...
  ```
- Browser smoke at 1440x900 and 390x844 for the list header, quick filter, selection bar, move, help dialog, search page, sender link, and footer
- Independent reviewer pass per ticket, bounded to the commit and acceptance criteria

---

## Phase v1.6-1: UX continuity and recovery

Resolve the rendered v1.5 UX review through focus and history continuity, compose recovery, accessible keyboard navigation, consistent destructive confirmations, and mobile/calendar polish.

### Tasks

### v1.6-1.1 Focus, history, and search return

**Depends on:** none

Restore focus after self-replacing swaps, add deliberate message history, and preserve search origin when reading results. Shipped: message open, prev/next and Back push real history entries (hx-push-url); the message, calendar and search surfaces carry data-focus-after-swap with an explicit data-focus-target for the list, and the originating full page travels as a same-origin-validated `back` parameter on message links so a search-opened message renders `Back to results` with every criterion and scope. web.IsHTMX now excludes htmx's HX-History-Restore-Request, so a restored history entry renders the full page.

**Acceptance criteria:**

- Core swaps retain useful focus
- Browser Back/Forward restores message and list states
- Search-opened messages return to their criteria and results

**File targets:** `internal/server/message.go`, `internal/server/search.go`, `templates/partials/message.html`, `templates/partials/message-list.html`, `templates/partials/calendar.html`, `static/ui.js`

### v1.6-1.2 Compose completion and draft recovery

**Depends on:** none

Add a sent completion view and discoverable resume/discard flow for the existing saved draft. Shipped: a successful send replaces the editable form with a compose-sent view (summary, \Sent filing warning, next actions) and retargets #mail-pane for htmx, so the form cannot be resent; the saved draft is named in compose, resumed into the form (recipients, subject, body/format, identity, threading headers, attachments), and discarded behind a server-rendered confirmation that leaves the typed form untouched. Resumed attachments travel as hidden kept_attachment fields under a base64-aware transport budget that leaves the message and attachment caps unchanged.

**Acceptance criteria:**

- Sent compose cannot be accidentally resent
- Saved drafts resume with supported content
- Discard is explicit and confirmed

**File targets:** `internal/server/compose.go`, `internal/server/send.go`, `internal/server/routes.go`, `templates/partials/compose.html`

### v1.6-1.3 Accessible keyboard row navigation

**Depends on:** none

Move DOM focus with j/k and remove unsupported row-selection ARIA while preserving selection and shortcuts. Shipped: j/k paint the .selected row and move DOM focus to its .message-link (clamped at both ends), ordinary table rows no longer carry aria-selected, Enter activates the focused link natively, and x/o/modal/input gating is preserved; the nested browser-smoke KEYBOARD check drives the cursor, selection, modal and input gates in Chrome and absorbs realtime OOB list refreshes.

**Acceptance criteria:**

- j/k focuses each message link
- Enter and x act on the focused row
- Inputs and dialogs retain their keyboard behavior

**File targets:** `static/keyboard.js`, `templates/partials/message-list.html`, `tools/browser-smoke/`

### v1.6-1.4 Filter and calendar delete confirmations

**Depends on:** none

Add no-JS-capable server-rendered confirmations for Sieve scripts and calendar events. Shipped: GET /filters/delete/confirm names the script and whether it is active; GET /calendar/delete/confirm names the event and its time, states the permanent effect and attendee cancellation, and re-asks occurrence-or-series for recurring events; both carry CSRF, submit to the unchanged delete POSTs, restore the origin on Cancel, and render as a full page without JavaScript.

**Acceptance criteria:**

- Delete names the object and permanent effect
- Cancel preserves the object and origin
- Recurring scope and CSRF behavior are preserved

**File targets:** `internal/server/filters.go`, `internal/server/calendar.go`, `internal/server/routes.go`, `templates/partials/filters.html`, `templates/partials/calendar.html`

### v1.6-1.5 Mobile action and calendar polish

**Depends on:** v1.6-1.1, v1.6-1.4

Group secondary mobile message actions, improve touch targets, remove duplicate period labels, and tokenise calendar colours. Shipped: at phone width Reply stays primary and Reply all/Forward/Flag/Delete fold into a native `<details class="message-actions-more">` disclosure that flattens with `display: contents` above `48rem` (desktop unchanged) and works with JavaScript off; touch targets grow to `2.75rem`; the calendar period label renders exactly once (grid caption for month/week/day, a visible label for agenda); and the reminder strip's raw amber colours are replaced with `--surface-muted`/`--border` tokens.

**Acceptance criteria:**

- All actions remain available at 390px without overflow
- Calendar period appears once visually
- Both themes pass contrast and design checks

**File targets:** `static/app.css`, `templates/partials/message.html`, `templates/partials/calendar.html`, `DESIGN.md`

### v1.6-1.6 Integration and close

**Depends on:** v1.6-1.1, v1.6-1.2, v1.6-1.3, v1.6-1.4, v1.6-1.5

Integrate reviewed lanes, update documentation and generated blueprint, and run the complete verification gate. Shipped: tickets 01-05 are resolved with review evidence, the six additive routes and the `back` parameter are recorded in docs/compatibility.md, docs/frontend.md gains the v1.6 focus/history/recovery boundary, CHANGELOG.md and docs/release-notes-v1.6.md are written, and the blueprint tasks are marked shipped with docs/BLUEPRINT.md regenerated. The final integrated gate (tag, push, full browser smoke) is run by the maintainer, not by this documentation close-out.

**Acceptance criteria:**

- Independent reviews are resolved
- Build, vet, and full tests pass
- Targeted browser checks pass at desktop and phone widths

**File targets:** `DESIGN.md`, `docs/frontend.md`, `docs/blueprint.json`, `docs/BLUEPRINT.md`

### Verification Gates

- Formatting, build and vet
  ```sh
  gofmt -l . && CGO_ENABLED=0 go build ./... && go vet ./...
  ```
- Full test suite
  ```sh
  go test ./...
  ```
- Independent reviewer pass per ticket and integrated change

---

## Phase v1.7-1: Visual density and layout

Resolve the post-v1.6 rendered review — oversized boxes, uncapped widths, stacked-block placements — with a layout-only pass: a codified layout grammar (content measure, control scale, spacing rhythm, desktop pane proportions) applied to every surface. Comfortable density is preserved and capped, not compacted; the interaction model, palette, and both themes are untouched.

### Tasks

### v1.7-1.1 Layout grammar

**Depends on:** none

Define the grammar — content measures and max widths, control sizing scale, spacing rhythm, desktop pane proportions — land it as shared CSS custom properties/rules, codify it in DESIGN.md, and extend the baseline-ui skill to enforce it. Shipped: the grammar is a :root custom-property block in static/app.css — --shell-measure (84rem), --measure-prose (72ch), --measure-form (30rem), --measure-dialog (34rem), the --control-height scale with a 2.75rem phone step, the --space-1..--space-4 quarter-rem ladder, and the pane tokens (--pane-sidebar-min 12rem, --pane-sidebar-width 16rem, --pane-list-min 24rem, --pane-gap) — with #main capped at the shell measure and centred, documented in DESIGN.md "## Layout" and the spacing frontmatter, and enforced by the baseline-ui skill plus five focused tests in internal/server/layout_grammar_css_test.go. Geometry is theme-independent, so the dark palette block deliberately does not restate it.

**Acceptance criteria:**

- Grammar lives in static/app.css as shared custom properties
- DESIGN.md documents the grammar
- baseline-ui checks measure, control scale, and pane proportions
- No behavior or route changes; both themes render without overflow

**File targets:** `static/app.css`, `DESIGN.md`, `.pi/skills/design/baseline-ui/SKILL.md`

### v1.7-1.2 Mail surfaces

**Depends on:** v1.7-1.1

Apply the grammar to folder sidebar, message list, message view, and search: composed desktop panes, capped widths, corrected placements, with v1.6 focus/history/search-return behavior unchanged. Shipped: CSS-only. .mail-body is the pane grid (sidebar minmax, flexible column floored at --pane-list-min) that an opened message occupies in place of the list, the app bar puts its actions leading and the session controls trailing, the pager closes the list as a row and the search page shares it; the search page is a shrinkable form-measure column (minmax(0, var(--measure-form))) beside results floored at the list minimum, so the 769-899px band no longer overflows, and the retired 42rem literal is gone; the message body, notices, attachments and pager hold the prose measure and the result table is a fixed three-column grid. Nine seam tests in internal/server/mail_layout_css_test.go; existing v1.6 focus/history/search-return tests are green unmodified. A first review pass failed on the fixed form track and a stale DESIGN measure; both were fixed and re-verified.

**Acceptance criteria:**

- Desktop mail renders as composed panes per the grammar
- No oversized or uncapped boxes remain
- v1.6 focus/history/search tests pass unmodified

**File targets:** `static/app.css`, `templates/partials/mail.html`, `templates/partials/message-list.html`, `templates/partials/message.html`, `templates/partials/search-page.html`, `templates/partials/folder-list.html`

### v1.7-1.3 Compose and login

**Depends on:** v1.7-1.1

Apply the grammar to the compose form and sent-completion view and cap and center the login panel; compose lifecycle behavior unchanged. Shipped: CSS-only. .compose is capped at --measure-form with the address rows on the 7rem label column and the wide rows taking the measure, the draft notice, form, status line and sent completion share that one column, and a whole-page compose centres in the shell; the login panel keeps its min(26rem, 100% - 2rem) centred cap and now spaces from the ladder. Five seam tests in internal/server/compose_login_grammar_css_test.go; compose/send/draft tests green unmodified. The sent-completion and in-pane compose views were captured as review evidence with the new tools/browser-smoke/cmd/shots tool.

**Acceptance criteria:**

- Compose fields sit within the documented measure
- Login panel is capped and composed
- Existing compose/send/draft tests pass unmodified

**File targets:** `static/app.css`, `templates/partials/compose.html`, `templates/partials/login.html`

### v1.7-1.4 Calendar surface

**Depends on:** v1.7-1.1

Apply the grammar to the calendar grid, hour grid, agenda, event forms, and delete confirmation; single period label and semantic colors unchanged. Shipped: the event form is capped at --measure-form with a 7rem label column collapsing below 48rem; the day view's hour grid and the agenda take the prose measure while the week grid keeps the pane width; /calendar takes the page inset and the in-pane calendar keeps its v1.6 placement; the delete confirmation stays a panel at --measure-dialog. templates/partials/calendar.html changed structure only — explicit label/for pairs and a data-single-day marker emitted only when the grid really is one day — with every handler-read field name unchanged. Six seam tests across calendar_grammar_css_test.go and calendar_grammar_internal_test.go; existing calendar tests green unmodified.

**Acceptance criteria:**

- Calendar surfaces sit within the measure and pane composition
- Calendar unit and browser tests pass unmodified

**File targets:** `static/app.css`, `templates/partials/calendar.html`

### v1.7-1.5 Settings, contacts, and filters

**Depends on:** v1.7-1.1

Apply the grammar to settings, contacts, and filters including delete confirmations; no handler, CSRF, or confirmation behavior changes. Shipped: a shared .page column (calc(var(--measure-form) * 2 + var(--pane-gap)), centred in the shell) carries all three — settings as two form-measure columns with the reminders band across the foot, contacts as the address book beside the editing form with the search strip inside the form measure, and filters as a column of panels with wrapping sub-panels; the identity, contact and filter delete confirmations are panels at --measure-dialog, centred with the page's inset. Only the three root class lists changed in the templates. Eight seam tests across account_pages_css_test.go and account_pages_templates_internal_test.go; existing route tests green unmodified. The filter delete confirmation is unverified visually because ManageSieve is unreachable on the reference dev server; it is pinned structurally instead.

**Acceptance criteria:**

- All three surfaces sit within the measure and control scale
- Existing route tests pass unmodified

**File targets:** `static/app.css`, `templates/partials/settings.html`, `templates/partials/contacts.html`, `templates/partials/filters.html`

### v1.7-1.6 Integration and close

**Depends on:** v1.7-1.1, v1.7-1.2, v1.7-1.3, v1.7-1.4, v1.7-1.5

Integrate reviewed lanes, refresh DESIGN.md and docs/frontend.md, write the changelog and release notes, update the blueprint, and run the full gate; the maintainer performs final visual acceptance and the tag/push. Shipped: tickets 01-05 are resolved with screenshot review evidence, DESIGN.md's prose-measure enumeration and delete-confirmation placement were corrected to match the merged stylesheet, docs/frontend.md gained the v1.7 layout boundary, CHANGELOG.md and docs/release-notes-v1.7.md are written (including the filters-confirm ManageSieve limitation), and the blueprint tasks are marked shipped with docs/BLUEPRINT.md regenerated. The final integrated gate — tag, push and the maintainer's eyeball — is not part of this documentation close-out.

**Acceptance criteria:**

- Tickets 01-05 resolved with review evidence
- Full gate passes
- Documentation drift-free; maintainer accepts the rendered result

**File targets:** `DESIGN.md`, `docs/frontend.md`, `CHANGELOG.md`, `docs/blueprint.json`, `docs/BLUEPRINT.md`

### Verification Gates

- Formatting, build and vet
  ```sh
  gofmt -l . && CGO_ENABLED=0 go build ./... && go vet ./...
  ```
- Full test suite
  ```sh
  go test ./...
  ```
- Independent reviewer pass per ticket with screenshots

---

## Phase v1.8-1: Post-v1.7 screenshot review fixes

Resolve the three product defects found by the independent rendered-UI review of the v1.7-final screenshots: the calendar month/week grid unreadable on narrow widths, no consistent way back to mail on the calendar/settings/contacts/filters pages, and the empty search query rendering as a red alert instead of a neutral empty state. Desktop density/branding and the filters dev-environment availability finding are out of scope. Template/CSS/server-render fixes only; the v1.7 layout grammar and both palettes are untouched.

### Tasks

### v1.8-1.1 Calendar narrow-width grid

**Depends on:** none

Make the month/week grid readable at phone widths (time + legible title per event, no clipping) and stop event-heavy desktop cells overflowing mid-word; document the chosen presentation in DESIGN.md. Ticket .scratch/webmail-v1.8/issues/01.

**Acceptance criteria:**

- Phone-width month grid shows event time and title without clipping
- Desktop event-heavy cells wrap or truncate cleanly within the cell
- Table semantics and existing data-*/aria hooks preserved
- Agenda/day views and routes unchanged; tests pin the new presentation

**File targets:** `static/app.css`, `templates/partials/calendar.html`, `DESIGN.md`

### v1.8-1.2 Section back navigation

**Depends on:** none

Give the calendar, settings, contacts and filters surfaces a consistent labelled back-to-mail link that works as a full page and inside the pane swap. Ticket .scratch/webmail-v1.8/issues/02.

**Acceptance criteria:**

- All four surfaces carry the same back-to-mail markup pattern
- Works in full-page and htmx pane contexts
- Explicit accessible name; keyboard reachable; template/CSS only
- Existing route tests pass; new test pins presence and href

**File targets:** `templates/partials/calendar.html`, `templates/partials/settings.html`, `templates/partials/contacts.html`, `templates/partials/filters.html`, `static/app.css`

### v1.8-1.3 Neutral empty search state

**Depends on:** none

Render an empty search query as a neutral role=status hint state instead of the red role=alert 'Enter a search term.' error; genuine search failures keep the alert presentation. Ticket .scratch/webmail-v1.8/issues/03.

**Acceptance criteria:**

- Empty query renders neutral guidance (role=status, non-error styling)
- Real failures still render the role=alert error
- Both render paths share the fragment; both branches pinned by tests

**File targets:** `internal/server/search.go`, `templates/partials/search.html`

### Verification Gates

- Formatting, build and vet
  ```sh
  gofmt -l . && CGO_ENABLED=0 go build ./... && go vet ./...
  ```
- Full test suite
  ```sh
  go test ./...
  ```
- Independent reviewer pass per ticket

---

## Phase v1.9-1: Port parcel's UI lessons to webmail

Raise the perceived quality of the UI by porting parcel's information design and interaction affordances — not its pixels — onto a server-rendered htmx app with one stylesheet: the fixed-origin list row with reserved state-glyph slots, the snippet as the subject's second half, quote-depth encoding in the reader, the always-present mode hint bar, and accent-inked search matches. Recorded here after the fact: .scratch/webmail-v1.9/ was implemented, reviewed and closed (its spec's phase outcome) but no phase described it, so the blueprint stopped at v1.8-1. ADR-0018 carries the design-language decision.

### Tasks

### v1.9-1.1 ADR-0018: evolve the design language

**Depends on:** none

Record the design-language decision the phase's other tickets execute: the fixed-origin list row, the reserved state-glyph slot and the attention role (the second chroma, spent on starred/flagged state only), the quote-depth ramp, the mode bar and the yield of the fixed glyph reservation below 48rem. Ticket .scratch/webmail-v1.9/issues/01.

**Acceptance criteria:**

- ADR-0018 records the decisions and their measurements, superseding nothing in ADR-0016/0017 it does not name
- New colour roles are theme-paired in both palettes
- Tests pin that the new tokens exist and are paired

**File targets:** `docs/adr/0018-design-language-evolution.md`, `DESIGN.md`, `static/app.css`, `internal/server/`

### v1.9-1.2 List row anatomy: inline flow with fixed origins

**Depends on:** v1.9-1.1

Replace the message-list table (From/Subject/Date columns, the words "Flagged"/"Attachment") with one grid row of fixed-origin tracks: the unread dot's slot, a sender lane, two reserved state-glyph slots holding masked SVG glyphs in the attention ink, the subject, and the time. Ticket .scratch/webmail-v1.9/issues/02.

**Acceptance criteria:**

- Every row cell names its track; a row that omits a cell does not move the others
- Flag and attachment are masked glyphs in reserved 1.25rem slots, never words
- Unread is two signals: an accent dot and a 700 sender in the primary ink
- Table markup and its styling are gone; tests pin the grid and the glyph ink

**File targets:** `templates/partials/message-list.html`, `static/app.css`, `internal/server/messages.go`, `static/icons/`

### v1.9-1.3 Snippet column: a preview line on every row

**Depends on:** v1.9-1.2

Carry a message preview into the envelope cache and render it as the second half of the subject line: subject in the row's ink, snippet after it in muted ink, the pair ellipsising as the one line the cell already clamps. Ticket .scratch/webmail-v1.9/issues/03.

**Acceptance criteria:**

- The snippet is stored through a migration in both dialects and served from the envelope cache
- A row renders "Subject  snippet" as one flow with a fixed margin, not a space character
- A message with no body fetched yet renders subject-only, and nothing shifts

**File targets:** `migrations/sqlite/`, `migrations/postgres/`, `internal/store/migrate.go`, `internal/server/cache_messages.go`, `internal/server/messages.go`, `templates/partials/message-list.html`

### v1.9-1.4 Reader: quote-depth encoding and an interpunct meta line

**Depends on:** v1.9-1.1

Encode quote depth in the message reader as indent plus a 4px quote-N-bar, a faint tint of the same hue and square corners, three levels then the deepest band repeats; and join the message's From value and date into one interpunct-separated line. The rules live in the frame's own sheet (internal/sanitize/message.css), the one context app.css cannot reach. Ticket .scratch/webmail-v1.9/issues/04.

**Acceptance criteria:**

- Depth classes reach the frame's stylesheet from the sanitizer, and three levels then repeat
- The meta line is one line with a decorative interpunct and a labelled, visually hidden date
- No new colour token; the ramp reuses the quote-N-bar trio

**File targets:** `static/app.css`, `internal/sanitize/message.css`, `templates/partials/message.html`, `templates/partials/message-body.html`

### v1.9-1.5 Mode hint bar: draw the keyboard

**Depends on:** v1.9-1.1

A permanent bar in the footer that shows each mode's keys as accent monospace glyphs with muted labels, keeps exactly one mode on screen, and makes each pair a real button so a press acts. Defined by tone alone: no top border, no layer, no shadow, and hidden below 48rem. Ticket .scratch/webmail-v1.9/issues/05.

**Acceptance criteria:**

- Exactly one mode group is visible, and a hint press performs its key
- The bar's ink pairs clear the contrast gate on its own surface
- The bar costs no space at phone width and takes no z-index

**File targets:** `templates/base.html`, `static/app.css`, `static/keyboard.js`, `static/icons/`

### v1.9-1.6 Search: colour the matches

**Depends on:** v1.9-1.2, v1.9-1.3

Mark the matched substring in accent ink inside both subject and snippet of a search result, with no background highlight, by building the match spans server-side. Ticket .scratch/webmail-v1.9/issues/06.

**Acceptance criteria:**

- Matches are marked in subject and snippet by the server, not by client script
- No highlight fill and no new colour token
- A query with no match and a store failure keep their existing presentations

**File targets:** `internal/server/search.go`, `templates/partials/search.html`, `templates/partials/message-list.html`, `static/app.css`

### v1.9-1.7 Phase-2 fixes from the browser-smoke visual pass

**Depends on:** v1.9-1.5

The defects the phase-2 visual pass found in the new markup: the phone row starving its subject (the sender lane's growth limit was paid for out of the subject, so the lane became minmax(0, 4.5rem)), the reader meta line's unseparated sender actions, and smoke-probe drift. The intermittent HISTORY failure proved to be the probe, not the product: a row link's visually-hidden prefix is its first content quad, so a content-quad click misses the link. Ticket .scratch/webmail-v1.9/issues/07.

**Acceptance criteria:**

- cmd/smoke exits 0 on the current tree and cmd/diag reports no FAIL
- A phone capture shows the subject lane dominant with no dead-space truncation
- The reader meta line reads as one separated line
- Existing tests stay green; new tests pin the phone row and the probe checks

**File targets:** `internal/server/messages_row_phone_css_test.go`, `static/app.css`, `templates/partials/message.html`, `cmd/smoke/`

### Verification Gates

- Formatting, build and vet
  ```sh
  gofmt -l . && CGO_ENABLED=0 go build ./... && go vet ./...
  ```
- Full test suite
  ```sh
  go test ./...
  ```
- Independent reviewer pass per ticket

---

## Phase v1.10-1: Page-shell grammar and the field primitive

Stop every surface inventing its own page anatomy: define one page-shell grammar (title step, back-nav placement, panel chrome, the account-page column, a footer pinned to the viewport bottom) and one .field primitive, apply them to every route, then close what the missing primitives had hidden — state styling, phone density, message-row legibility, filters' contradictory branches, calendar desktop cells — and pin the result with a positive structural gate. Colour, elevation and the layout grammar's token values are untouched; the phase adds no route, handler or htmx behaviour beyond the one field the filters state ticket needs.

### Tasks

### v1.10-1.1 Page shell grammar

**Depends on:** none

Give the sheet one page anatomy instead of eight local decisions: the title step --text-title (1.1rem) consumed by every page and surface heading, the back-nav anchor above every heading, the .panel chrome declared once, the .page column (two form measures and a --pane-gap) for the account pages, and content measures taken from the grammar rather than restated. Ticket .scratch/webmail-v1.10/issues/01.

**Acceptance criteria:**

- TestAppCSSTitlesShareOneStep: every page and surface heading consumes var(--text-title), declared once on :root
- TestAppCSSPhoneKeepsTheTitleStep: the phone query restates no heading size
- TestAppCSSPanelIsOneRule: .panel carries the four token declarations and five surfaces stop restating a paint block
- Each of the eight routes renders its form panel with a panel class (login exempt with its reason), and the back link precedes its heading

**File targets:** `static/app.css`, `templates/base.html`, `templates/partials/search-page.html`, `templates/partials/calendar.html`, `templates/partials/compose.html`, `templates/partials/settings.html`, `templates/partials/contacts.html`, `templates/partials/filters.html`, `templates/partials/login.html`, `templates/partials/mail.html`, `internal/server/page_shell_css_test.go`, `internal/server/calendar_grammar_css_test.go`, `internal/server/settings_css_test.go`, `internal/server/account_pages_css_test.go`

### v1.10-1.2 The .field primitive

**Depends on:** v1.10-1.1

One field row for every form: a label above its control, the ladder's smallest rung between them, the middle rung below, capped at --measure-form, with .field--wide releasing the cap for a control that is the panel's own content. Seven per-surface field classes and both 7rem label columns are deleted. Ticket .scratch/webmail-v1.10/issues/02.

**Acceptance criteria:**

- TestAppCSSFieldIsOnePrimitive: .field and .field label carry the pinned declarations and no retired field class survives (selector-boundary aware, .settings-field-error kept)
- TestAppCSSComposeHasNoLabelColumn: compose states no 7rem and no .compose-field
- Every template names the primitive; TestTemplateFieldClassesAreThePrimitive (ticket 10) proves the scan both ways
- The co-edited tests that pinned the deleted rules land in the same change

**File targets:** `static/app.css`, `templates/partials/compose.html`, `templates/partials/calendar.html`, `templates/partials/settings.html`, `templates/partials/contacts.html`, `templates/partials/filters.html`, `templates/partials/search.html`, `templates/partials/search-page.html`, `templates/partials/login.html`, `internal/server/page_shell_css_test.go`

### v1.10-1.3 Pinned footer

**Depends on:** v1.10-1.1

End short pages on the status footer instead of in a 388-552px void: body becomes a viewport-height flex column, #main its stretching row, and .app-footer position: sticky; bottom: 0 — still in flow, still no layer. Ticket .scratch/webmail-v1.10/issues/03.

**Acceptance criteria:**

- TestAppCSSPinsTheFooterToTheViewportBottom: sticky and bottom: 0 required, the z-index/box-shadow/inset bans kept
- TestAppCSSShellFillsTheViewportAboveTheFooter: body and #main state the two declarations that lift the footer
- TestAppCSSDocumentsStackingOrder still counts exactly four z-index values
- Rendered: contacts, search and login captures end on the footer within 1px of the viewport bottom

**File targets:** `templates/base.html`, `static/app.css`, `templates/partials/mode-bar.html`, `internal/server/assets_test.go`

### v1.10-1.4 Phone density

**Depends on:** v1.10-1.1, v1.10-1.2

Spend a phone's first screen on mail rather than chrome: the duplicate quick-filter label goes, the toolbar takes the touch control height, the quota folds into the folder chip strip, and the filter criteria collapse behind one native disclosure that renders open and is closed by nav.js. Ticket .scratch/webmail-v1.10/issues/04.

**Acceptance criteria:**

- TestAppCSSPhoneCompressesTheChrome and the quota-fold and duplicate-label tests pin the three rules
- TestAppCSSAutoDensityDeclaresNothing and TestAppCSSDensityAdjustsOnlyThePitch pass unchanged
- Rendered: at 390x844 the first row's ink is at y <= 220 and rows inside the fold are >= 14
- The filter block is at most one 44px chip row, and the disclosure is a real details element

**File targets:** `static/app.css`, `templates/partials/mail.html`, `templates/partials/message-list.html`, `templates/partials/search-page.html`, `internal/server/mail_density_css_test.go`

### v1.10-1.5 Message-row legibility at 390px

**Depends on:** v1.10-1.4

Make the phone row readable: the sender lane becomes minmax(0, 5.5rem), the two reserved glyph slots collapse into one auto cell holding both glyphs, the time keeps 4.5rem, adjacent rows take a hairline separator, and the subject is the widest lane. ADR-0018's fixed-origin reservation yields below the breakpoint and is recorded as such. Ticket .scratch/webmail-v1.10/issues/05.

**Acceptance criteria:**

- TestAppCSSPhoneRowGivesTheSubjectTheWidestLane: all three row selectors carry the new arithmetic and the subject floors
- TestAppCSSPhoneRowsAreSeparated: the phone rule draws the hairline and the base rule still draws none
- TestAppCSSGlyphsAreAttentionInkInReservedSlots and TestAppCSSUnreadIsTwoSignals pass unchanged
- A row with flag and attachment renders both glyphs inside the one cell

**File targets:** `static/app.css`, `templates/partials/message-list.html`, `internal/server/messages_row_phone_css_test.go`

### v1.10-1.6 State primitive

**Depends on:** v1.10-1.1, v1.10-1.2

Give the sheet one idiom per state instead of one per surface: a single .empty-state box, one grouped :disabled rule, two pointer idioms (row fill, boxed-control edge, link underline) plus the calendar's inset ring, one global a[aria-current="page"] rule, and an htmx indicator that reserves its line. Ticket .scratch/webmail-v1.10/issues/06.

**Acceptance criteria:**

- TestAppCSSEmptyStateIsOneRule: .empty-state carries the three declarations and no per-surface empty class survives
- TestAppCSSDisabledControlsHaveOneIdiom: the grouped rule states three non-colour signals and no opacity
- TestAppCSSHoverIsTwoIdioms and TestAppCSSHoverReachesTheUnderlineLessAnchors: no surface duplicates the shared hovers
- TestAppCSSStylesAriaCurrentOnce and TestAppCSSIndicatorReservesItsLine pass

**File targets:** `static/app.css`, `templates/partials/message-list.html`, `templates/partials/compose.html`, `templates/partials/folder-list.html`, `templates/partials/search.html`, `templates/partials/contacts.html`, `internal/server/state_css_test.go`

### v1.10-1.7 Compose surface completion

**Depends on:** v1.10-1.1, v1.10-1.2

Finish compose as a page surface: the shared back link above the heading, the title step on #compose-title, a wrapped file control that keeps the control box at both scales, and a reserved status track so the sent/uploading line does not move the form. Ticket .scratch/webmail-v1.10/issues/07.

**Acceptance criteria:**

- The compose define block renders class="section-back" before its heading, in both entry points
- TestAppCSSComposeFileControlIsAControl holds the control box at both scales
- TestAppCSSComposeSitsOnTheFormMeasure still finds exactly one measure in the section
- TestAppCSSComposeReservesTheStatusTrack: #compose-status keeps its line while empty

**File targets:** `templates/partials/compose.html`, `static/app.css`, `internal/server/compose_css_test.go`, `internal/server/compose_internal_test.go`

### v1.10-1.8 Filters coherence

**Depends on:** v1.10-1.1, v1.10-1.2, v1.10-1.6

Replace filters' four simultaneous contradictory states with one branch keyed on a new filtersPage.Loaded: unavailable notice, error plus a boxed Retry, or the editor. A write re-renders through the same view, so a rejected save keeps the user's text and a failed reload collapses to the error branch. The Scripts panel becomes one row and the editor's fields share the panel's ink edges. Ticket .scratch/webmail-v1.10/issues/08.

**Acceptance criteria:**

- TestFiltersRendersOneState: no branch renders a control belonging to another
- The Revert anchor is a boxed secondary control, and each rule row wraps its controls in one container
- TestAppCSSFiltersFieldsFillTheirPanels and TestAppCSSFiltersRowsShareOneControlColumn pin the geometry
- Rendered: the 390px Then-select aligns to its row's control column and no placeholder is clipped

**File targets:** `templates/partials/filters.html`, `static/app.css`, `internal/server/filters_internal_test.go`, `internal/server/account_pages_css_test.go`, `internal/server/filters.go`

### v1.10-1.9 Calendar desktop cells

**Depends on:** v1.10-1.1, v1.10-1.2

Bound a busy desktop month cell with one rule and say what it hides: the first event row shows, the rest are hidden by the sheet, and .cell-more counts them as a plain anchor to the day view. Titles ellipsise inside their column and consecutive events take the row separator; the phone's stacked cell gives every row back and drops the count. Ticket .scratch/webmail-v1.10/issues/09.

**Acceptance criteria:**

- TestAppCSSCalendarCellTitlesStayInsideTheirColumn: the wide title ellipsises, the stacked one wraps
- TestAppCSSCalendarCellEventsAreSeparated: the separator rule exists and the events list is bounded
- The stacked-cell tests pass: height auto, overflow visible, every event row back, no count
- Rendered: no title on THU 19 renders on more than one line and none leaves its column

**File targets:** `static/app.css`, `templates/partials/calendar.html`, `internal/server/calendar_narrow_css_test.go`, `internal/server/calendar_grammar_css_test.go`

### v1.10-1.10 Positive structural gate

**Depends on:** v1.10-1.1, v1.10-1.2, v1.10-1.3, v1.10-1.6

Add the missing half of the CSS gate: positive assertions that a route renders the shell primitives (panel, field, the title-token heading), that no template invents a field class, that the sheet's raw lengths are allowlisted with reasons, and that :root's declarations are inventoried. The gate is deliberately hand-maintained and reads structure, not pixels. Ticket .scratch/webmail-v1.10/issues/10.

**Acceptance criteria:**

- TestEveryRouteRendersTheShellPrimitives covers all eight routes and asserts login's exemption and its reason
- TestTemplateFieldClassesAreThePrimitive and TestAppCSSRawLengthsAreAllowlisted each carry a table test proving both the pass and the fail path
- Every allowlist entry has a non-empty reason
- No existing negative assertion is weakened; the z-index count is unchanged

**File targets:** `internal/server/page_shell_css_test.go`, `internal/server/page_shell_templates_internal_test.go`, `internal/server/compose_css_test.go`

### v1.10-1.11 Documentation, blueprint and CI bookkeeping

**Depends on:** v1.10-1.1, v1.10-1.2, v1.10-1.3, v1.10-1.4, v1.10-1.5, v1.10-1.6, v1.10-1.7, v1.10-1.8, v1.10-1.9

Make the phase survive without being re-derived: bring DESIGN.md's Components and Typography sections back in line with the sheet (the row's track list and snippet, the mode bar, the focus-ring overrides, the second radius, the type scale, the token claim), document the phase's additions (.panel, .field, .empty-state, the page column, the pinned footer, the hover/disabled/aria-current idioms, the month-cell cap, the filters state machine), backfill the missing v1.9-1 phase and add v1.10-1 to docs/blueprint.json and regenerate docs/BLUEPRINT.md, narrow the CI path filter so DESIGN.md is no longer ignored, and record the phase's operational traps and its deliberately open backlog. Ticket .scratch/webmail-v1.10/issues/11.

**Acceptance criteria:**

- TestDesignMDMatchesAppCSS passes and the DESIGN.md diff contains no hunk inside the Colours section
- Each class and value DESIGN.md names exists in static/app.css
- python3 scripts/render-blueprint.py exits 0 and a second run leaves docs/BLUEPRINT.md byte-identical
- docs/blueprint.json parses and contains v1.9-1 and v1.10-1 with twelve v1.10 tasks whose dependencies mirror their Blocked-by lines
- A DESIGN.md-only commit runs the test job while a .scratch/-only commit still skips it

**File targets:** `DESIGN.md`, `docs/blueprint.json`, `docs/BLUEPRINT.md`, `.gitea/workflows/ci.yaml`, `docs/dev-environment.md`, `docs/frontend.md`, `docs/coverage.md`

### v1.10-1.12 Reader baseline tooling

**Depends on:** none

Restore the reader view to the screenshot baseline: cmd/shots aborts the whole run when one page fails to capture, so the message frame, action row and thread view had no images at all. The capture is fixed and the run per-page fault-tolerant, with the band-viewport decision recorded in both docs. Ticket .scratch/webmail-v1.10/issues/12.

**Acceptance criteria:**

- cmd/shots -pages compose-reply exits 0 and writes a non-empty image, three runs in a row
- One failing page no longer aborts the rest; the summary lists what was attempted
- The band-viewport decision is recorded in docs/dev-environment.md and tools/browser-smoke/README.md and matches the tool
- The root module gains no browser dependency (go.mod and go.sum unchanged)

**File targets:** `tools/browser-smoke/cmd/shots/`, `docs/dev-environment.md`, `tools/browser-smoke/README.md`

### v1.10-1.13 Blueprint render guard

**Depends on:** v1.10-1.11

Backlog item 4, landed after the phase closed: docs/blueprint.json is the plan of record and docs/BLUEPRINT.md is generated from it, but nothing checked the render. TestBlueprintMDMatchesJSON re-runs scripts/render-blueprint.py against a temp copy of the two files and fails when the committed markdown differs, so a stale render fails go test ./... with the remedy in the message. The CI path filter was already narrowed to .scratch/** so a blueprint-only commit runs the suite that guards it. Commit e5e6d37; record .scratch/webmail-v1.10/blueprint-render-guard.md.

**Acceptance criteria:**

- TestBlueprintMDMatchesJSON re-renders docs/blueprint.json and fails on a diff, printing a bounded excerpt and the remedy
- The tracked docs/BLUEPRINT.md is never written by the test
- python3 is required and named in the failure when it is absent
- A blueprint-only commit is not skipped by .gitea/workflows/ci.yaml paths-ignore

**File targets:** `internal/server/blueprint_test.go`, `docs/blueprint.json`, `docs/BLUEPRINT.md`

### v1.10-1.14 Integration fixture folder isolation

**Depends on:** none

Backlog item 1, landed after the phase closed: go test ./... ran tests/integration, whose fixture test expunged test1's INBOX, so the mandated gate emptied the capture fixture and any screenshot taken after it reported a fake defect. The fixture now seeds and resets its own FixtureCorpus folder (created and removed by the test); seed-mail.sh and reset-mail.sh take an optional mailbox defaulting to INBOX, and two tests guard the trap from both sides — TestFixtureCorpusResetLeavesInboxCorpus proves the suite leaves INBOX unchanged, TestFixtureResetDefaultInboxKeepsNonCorpusMail keeps the marker-filtered INBOX reset under test. Docs corrected with dated supersession notes rather than silent rewrites. Commits 2c24e57 and a01f290; records .scratch/webmail-v1.10/fixture-folder-isolation.md and fixture-isolation-followup.md.

**Acceptance criteria:**

- tests/integration seeds and resets test1's FixtureCorpus folder, never INBOX, and removes the folder on cleanup
- TestFixtureCorpusResetLeavesInboxCorpus fails when the suite's reset moves the INBOX count
- TestFixtureResetDefaultInboxKeepsNonCorpusMail exercises the default INBOX reset against an account without the corpus
- scripts/seed-mail.sh test1 still loads the 50-message capture fixture into INBOX
- docs/dev-environment.md and docs/frontend.md lead with the isolation and keep the old protocol only as a dated correction

**File targets:** `tests/integration/fixtures_test.go`, `scripts/seed-mail.sh`, `scripts/reset-mail.sh`, `docs/dev-environment.md`, `docs/frontend.md`, `tools/browser-smoke/README.md`

### v1.10-1.15 Rendered-geometry drift guard

**Depends on:** none

Backlog item 6, landed after the phase closed: every rendered number in v1.10 was checked by hand, and the CSS tests assert declarations rather than the geometry they produce. tools/browser-smoke/cmd/geometry measures chrome heights, row pitches, lane widths, alignment edges and horizontal overflow in a real Blink engine and compares them with a committed baseline of 110 metrics (5 whole-page routes x 3 viewports x 2 colour schemes, less the metrics a viewport does not have), each with a tolerance. -base is mandatory with no default, so a guard cannot pass against another tree; -check fails on drift and -update regenerates the baseline as a reviewed act. It stays in the nested module and outside CI. Commits c287cef, 42a2a74 and fd437e3; records .scratch/webmail-v1.10/geometry-lane.md and geometry-lane-followup.md.

**Acceptance criteria:**

- cmd/geometry exits 0 green, 1 on drift, 2 when it cannot measure, and requires an explicit -base (else WEBMAIL_SMOKE_BASE)
- tools/browser-smoke/geometry-baseline.json is committed and carries per-metric provenance and tolerance
- -update rewrites the baseline deliberately; a failure is never silenced by regenerating
- The summary prints the base measured and warns when it differs from the baseline's provenance
- The root module gains no browser dependency (go.mod and go.sum unchanged)

**File targets:** `tools/browser-smoke/cmd/geometry/`, `tools/browser-smoke/geometry-baseline.json`, `tools/browser-smoke/README.md`, `docs/dev-environment.md`

### v1.10-1.16 Design gate tightening and token paydown

**Depends on:** none

The design document is now the single source of its rules and the tests read it that way: TestAppCSSFontSizesUseTheDocumentedScale fails any font-size the Typography section does not name, and TestDesignMDMatchesAppCSS was extended from colours alone to spacing, the base radius and the two font stacks, in both directions. The mailbox's three panes compose .panel and override only their inset, with a reason TestAppCSSPanelIsOneRule checks, and the spacing ladder is tokenised so the sheet's gaps and paddings consume --space-1..--space-4 instead of literals. The rules themselves moved into committed DESIGN.md under ac94c2d, leaving .pi/skills/design/baseline-ui as a pointer. The screenshot review of the re-captured set then closed what only a render shows: #main states the shell's own bottom inset, so the last panel stops meeting the sticky footer's rule flush; cmd/shots grows the emulated viewport to the document's height — pinning the vh-sized boxes at the nominal size first, so the shot cannot feed itself — and restores it afterwards, so a full-page capture photographs the footer at the page's foot instead of stuck across the middle at the window's height; #compose-sent, /filters' one-state .filters-problem notice and /settings' Calendar reminders become .panel boxes instead of lines on the page ground, and the settings heading-groups' h2 takes the shared title step it had been missing; at 820px the sender lane's ceiling becomes min(14rem, 25%) of the row, so a growth limit stops being spent before the flexible subject lane grows and subjects are no longer clipped, while the toolbar keeps its compact inset so its title and actions stay aligned with the panes below; and below 48rem an unavailable quota segment (#folder-quota.folder-quota--unavailable) yields the chip strip's row, so every folder chip fits one row instead of the fourth clipping mid-pill and the fifth leaving the screen.

**Acceptance criteria:**

- TestAppCSSFontSizesUseTheDocumentedScale fails a font-size DESIGN.md's Typography section does not list
- TestDesignMDMatchesAppCSS checks colours against the dark :root and spacing, radius and typography against the light one, in both directions
- TestAppCSSPanelIsOneRule accepts .mail-toolbar, .folder-pane and .mail-pane only with a stated reason for the inset override
- No gap or padding states a literal where a --space-N rung exists
- DESIGN.md is versioned and carries each rule with its enforcing test; the baseline-ui skill only points at it

**File targets:** `DESIGN.md`, `static/app.css`, `internal/server/assets_test.go`, `internal/server/page_shell_css_test.go`, `templates/partials/compose.html`, `templates/partials/filters.html`, `templates/partials/settings.html`, `templates/partials/mail.html`, `internal/server/mail_density_css_test.go`, `internal/server/mail_layout_css_test.go`, `internal/server/messages_row_css_test.go`, `internal/server/quota_internal_test.go`, `tools/browser-smoke/cmd/shots/main.go`

### Verification Gates

- Formatting, build and vet
  ```sh
  gofmt -l . && CGO_ENABLED=0 go build ./... && go vet ./...
  ```
- Full test suite
  ```sh
  go test ./...
  ```
- Rendered capture at 1440x900, 3072x1728 and 390x844 in both themes via tools/browser-smoke/cmd/shots (not CI)
- Blueprint render guard: docs/BLUEPRINT.md must match a fresh render of docs/blueprint.json
  ```sh
  go test ./internal/server/ -run TestBlueprintMDMatchesJSON -count=1
  ```
- Design document and type scale stay in sync with static/app.css
  ```sh
  go test ./internal/server/ -run 'TestDesignMD|TestAppCSS' -count=1
  ```
- Rendered geometry drift check via tools/browser-smoke/cmd/geometry against the committed baseline (on demand, needs the app running; not CI)
  ```sh
  cd tools/browser-smoke && go build -o /tmp/geometry ./cmd/geometry && /tmp/geometry -base http://127.0.0.1:8081 -check
  ```
- Independent reviewer pass per ticket

---

## Phase v1.11-1: Ponytail audit: the eight must-fixes, then the lean sweep

Pay the twenty findings a whole-repo quality audit raised against HEAD `5598173`, in the audit's ranked order: the eight must-fix findings first, then the lean sweep. Grouped by the tickets' file ownership — C: 01, 06, 12, 13, 14; A: 02, 03, 04, 07, 11; B: 05, 08, 10, 16, 17; D: 09, 15, 18, 19, 20 — each lane built in its own worktree and reviewed independently before landing, merging onto `ponytail-audit` as `fdfb1ed` (C), `85fc007` (A), `1b96eab` (B) and `242ce57` (D). Twenty tickets, zero `wontfix`: the two measurement-first tickets closed on their numbers (12 cleared its ≥20 % threshold; 10 came in below its own, so no memoisation was added), and 08's stated defect did not reproduce, which its ticket records rather than passing over. Every accepted P2 and known limitation lives under its ticket's `## Resolution`. Recorded here after the fact: `.scratch/webmail-v1.11/` was implemented, reviewed and closed but no phase described it, so the blueprint stopped at v1.10-1 (as it had at v1.8-1 before v1.9-1). The work is merged into `main` at merge commit `76ba61a` (parents `e799e87` + `f1a8ab9`) and pushed to `origin/main`; the audit report itself is deliberately not carried on `main` — it lives only in local history — so each finding is restated in its ticket. The close-out is written in `.scratch/webmail-v1.11/spec.md`.

### Tasks

### v1.11-1.1 A text attachment with a filename is dropped

**Depends on:** none

A `text/plain` or `text/html` part with a filename counted as body text, so a named attachment vanished from the reader. One rule — `mailparse.Classify` — now answers for both open paths and for the folder list's paperclip, which drops its own `hasAttachmentPart` rule. Merged `fdfb1ed`, commits `dd2e11f` (the rule through the shared classifier) and `79e4886` (the fourth call site). Ticket .scratch/webmail-v1.11/issues/01.

**Acceptance criteria:**

- TestParseKeepsNamedTextPartsAsAttachments (internal/mailparse/mime_test.go): five rows, three red at HEAD
- TestAttachmentFlagAgreesWithReader (internal/imap/envelope_test.go) pins the paperclip half of the same rule
- The user-visible delta — HTML mail whose only attachment is an embedded image now shows a paperclip — is asserted, not discovered

**File targets:** `internal/mailparse/walk.go`, `internal/mailparse/mime_test.go`, `internal/imap/open.go`, `internal/imap/envelope.go`, `internal/imap/part_test.go`, `internal/imap/envelope_test.go`

### v1.11-1.2 Deleting or moving one message makes the next sync re-fetch the folder

**Depends on:** none

A local delete or move dropped the affected envelope rows without recording the expunge in the mailbox index, so the next sync fell through `chooseBranch` to a full rebuild. `chooseBranch` now returns the deciding rung and takes the append-only patch rung after a local expunge, through a `RecordExpunged` index method implemented in both dialects. External-expunge handling stays out of scope, as the ticket says. Merged `85fc007`, commits `29c0be0` (reproduction), `e96da5b` (fix). Ticket .scratch/webmail-v1.11/issues/02.

**Acceptance criteria:**

- TestSyncTakesPatchRungAfterLocalExpunge (internal/imap/incremental_test.go): two cases, a local DeleteMany and a Move, both red at HEAD on the cached count and on the branch
- The rung assertions (valid, wipe, syncing, fallthrough) and the fakeExpungeRecorder counts in tests/faketier pin the rest
- Conformance case mailbox_index_record_expunged_clamps_at_zero passes for both dialects

**File targets:** `internal/imap/incremental.go`, `internal/imap/sync.go`, `internal/imap/incremental_test.go`, `internal/imap/delete.go`, `internal/imap/move.go`, `internal/cache/index.go`, `internal/storage/sqlite/index.go`, `internal/storage/conformance/conformance.go`

### v1.11-1.3 The rebuild runs inside the request's budget, so big folders never finish

**Depends on:** v1.11-1.2

A folder with no index row — or one marked `syncing` — was rebuilt and wiped on the request's own context, so a big folder never finished and the page broke. The rebuild and its wipe are handed to the progressive path. Merged `85fc007`, commits `e295848` (reproduction, 120 messages, real `imap.Syncer`), `6c53d4c` (fix). Ticket .scratch/webmail-v1.11/issues/03.

**Acceptance criteria:**

- TestSyncFolderRebuildWithExpiredContextLeavesAReadablePage (internal/server/cache_messages_internal_test.go): red at HEAD with SyncFolder = context canceled, green after, with one DeleteMailbox, page 1's 50 rows cached and the index left syncing
- TestSyncFolderRebuildWipesOnceAcrossTwoRenders pins one wipe across two renders

**File targets:** `internal/server/cache_messages.go`, `internal/imap/sync.go`, `internal/server/messages.go`, `internal/server/cache_messages_internal_test.go`

### v1.11-1.4 The wipe is committed before the "syncing" mark

**Depends on:** none

`startColdSync` committed the wipe before marking the folder `syncing`, so a failure between the two left a folder no later sync could tell from an empty one. The mark now precedes the wipe. Merged `85fc007`, commits `2bf6235` (reproduction), `756a124` (fix). Ticket .scratch/webmail-v1.11/issues/04.

**Acceptance criteria:**

- TestStartColdSyncMarksSyncingBeforeWiping (internal/imap/sync_test.go): two cases over one shared callLog, so the order of the wipe and the mark is asserted, not just their presence; both red at HEAD
- The mark is asserted to stay set when the UID listing fails
- Not claimed: the report's unreproduced "permanently blank folder" crash window

**File targets:** `internal/imap/sync.go`, `internal/imap/sync_test.go`

### v1.11-1.5 The session cap can delete the session that just logged in

**Depends on:** none

`capUserSessions` chose its survivors by a `last_seen` tie-break, so the session it had just created could be the one deleted at the cap — a fresh login logged out on the same request. `SessionStore.CapSessionsPerUser` gained a `keepID` seam, implemented in both dialects. Merged `1b96eab`, commits `8ae7d7f` (reproduction), `97c9eb8` (fix). Ticket .scratch/webmail-v1.11/issues/05.

**Acceptance criteria:**

- TestCapSessionsPerUserKeepsTheNewSessionOnATie (internal/session/session_test.go), with the SQLite and internal/server variants and the keepID leg of the conformance case session_touch_and_cap for both dialects
- TestCapSessionsPerUserBreaksTiesByID still holds for the case where the kept session is not the new one

**File targets:** `internal/session/session.go`, `internal/session/session_test.go`, `internal/storage/sqlite/session.go`, `internal/storage/sqlite/session_test.go`, `internal/server/auth.go`, `internal/server/login.go`, `internal/server/login_internal_test.go`, `internal/storage/storage.go`, `internal/storage/conformance/conformance.go`

### v1.11-1.6 Editing a contact deletes every address but the first

**Depends on:** none

`writeAddress` built one address and replaced the card's set, so editing a contact with several addresses deleted all but the first. The model, the form and the write path now carry one row per address, with the per-position TEL types preserved and the rows numbered from one. Merged `fdfb1ed`, commits `ba84847` (model, form, template, write path), `26bf556` (rows numbered from one). Ticket .scratch/webmail-v1.11/issues/06.

**Acceptance criteria:**

- TestContactRoundTripKeepsEveryAddress (internal/addressbook/addressbook_test.go): red at HEAD with Contact has no field Addresses
- TestEqualNumbersKeepTheirOwnPhoneTypes pins the per-position TEL types
- TestContactSaveStoresEveryAddressRow, TestContactAddressRowAddAndRemove and TestContactEditRendersOneRowGroupPerAddress pin the server half

**File targets:** `internal/addressbook/addressbook.go`, `internal/addressbook/addressbook_test.go`, `internal/server/contacts.go`, `internal/server/contacts_internal_test.go`, `templates/partials/contacts.html`

### v1.11-1.7 Stopping an IDLE watcher can block forever under the manager's lock

**Depends on:** none

`Watcher.Stop` cancelled the context and then waited for its goroutine with no bound, while the manager held its mutex, so one unresponsive server could wedge every watcher. The stop is bounded, and it runs outside the manager's lock. Merged `85fc007`, commits `d478c7d` (reproduction), `f08c918` (fix). Ticket .scratch/webmail-v1.11/issues/07.

**Acceptance criteria:**

- TestWatcherStopReturnsWhenTheServerNeverAcknowledges (internal/imap/watcher_test.go): a server that ignores DONE without closing the socket
- TestWatcherManagerStopDoesNotHoldTheMutex (internal/server/realtime_lifecycle_internal_test.go) reproduces a manager holding its mutex across Stop

**File targets:** `internal/imap/watcher.go`, `internal/imap/watcher_test.go`, `internal/server/realtime_lifecycle.go`, `internal/server/realtime_lifecycle_internal_test.go`

### v1.11-1.8 Raw internal error text reaches a page, and the gate cannot see this shape

**Depends on:** none

`invitationFailure`'s default branch rendered `err.Error()` on the banner, and the source gate forbade `Error()` only on the literal receiver `err`. The banner now renders a vouched-for sentence and the gate forbids `Error()` on any identifier. The ticket's stated defect did not reproduce — an unusable `ORGANIZER` does not fail the reply build at HEAD — so the change is defence-in-depth plus a widened gate, and the ticket records that rather than passing it over. Merged `1b96eab`, commits `d1d24a0` (reproduction), `76ca78c` (fix), `19f39bf` (gate widened). Ticket .scratch/webmail-v1.11/issues/08.

**Acceptance criteria:**

- TestInvitationFailureNeverRendersAnInternalError (internal/server/invitation_internal_test.go): red at HEAD with the unparsed address rendered on the banner
- TestServerSourceNeverRendersRawErrorText forbids Error() on any identifier, not the literal receiver err
- The corrected premise is recorded in the ticket's ## Resolution instead of being silently rewritten

**File targets:** `internal/server/invitation.go`, `internal/server/calendar_invite.go`, `internal/server/invitation_internal_test.go`, `internal/server/error_text_internal_test.go`

### v1.11-1.9 The Postgres date index does not match the ORDER BY every list and search uses

**Depends on:** v1.11-1.20

Every envelope read pages on `internaldate DESC NULLS LAST, uid DESC` and no index matched it, so the planner sorted. A migration pair — `migrations/postgres/0012_date_index.sql` and `migrations/sqlite/0013_date_index.sql` — adds the matching index, and carries 18's seven `DROP COLUMN` statements, the two being one change. Merged `242ce57`, commits `e5c2c40` (the migration pair and first pin), `a8c2564` (the P1's fix). Ticket .scratch/webmail-v1.11/issues/09.

**Acceptance criteria:**

- TestEnvelopeDateIndexMatchesTheListOrder (migrations/schema_test.go) compares the RAW CREATE INDEX text of both migration files, NULLS LAST included — the P1 lane D's review caught, since the normalized form strips it
- TestMigrationSetsInLockstep, TestMigrationSetIsTheV1GoldenSet and TestSchemaParserReadsKnownSchema pin the rest of the pair
- EXPLAIN (ANALYZE, BUFFERS) before and after against the dev cluster, with the seeded folder size that made the planner choose

**File targets:** `migrations/postgres/0012_date_index.sql`, `migrations/sqlite/0013_date_index.sql`, `migrations/schema_test.go`, `docs/deployment.md`

### v1.11-1.10 Every authenticated request does four database round trips, one a write

**Depends on:** none

`requireAuth` ran a session SELECT, a session UPDATE (the touch), a user SELECT and a settings SELECT on every authenticated request. The touch is now throttled to once a minute and the dead expiry branch deleted; the settings read measured at exactly one per request, below the ticket's threshold, so no memoisation was added. Merged `1b96eab`, commits `e632791` (trace), `71bd858` (fix). Ticket .scratch/webmail-v1.11/issues/10.

**Acceptance criteria:**

- TestRequireAuthSkipsTheTouchWhenRecentlySeen (internal/server/auth_internal_test.go): two cases, red at HEAD with 2 touches for 2 re-arms inside a minute
- TestMailRejectsExpiredAbsoluteSession and TestMailRejectsIdleSession pin the expiry paths the deleted branch used to cover
- Closed on the measurement: log_statement = 'all' on the dev cluster, statement counts per request shape recorded, the toggle reset afterwards

**File targets:** `internal/server/auth.go`, `internal/server/auth_internal_test.go`, `internal/server/login.go`

### v1.11-1.11 Two mail tabs on different folders keep tearing down each other's IDLE connection

**Depends on:** none

At most two folders per user are watched, INBOX pinned, and acquiring a new folder evicted the least recently used non-INBOX watcher — so two tabs on different folders churned each other's IDLE connection on every poll. The eviction is gone: a folder past the cap stays unwatched and reconciles by polling. Merged `85fc007`, commits `10b9e8b` (reproduction), `0ea8597` (fix), `7b8b266` (the reviewer's fix). Ticket .scratch/webmail-v1.11/issues/11.

**Acceptance criteria:**

- TestWatcherManagerDoesNotChurnWatchersAcrossAlternatingAcquires (internal/server/realtime_lifecycle_internal_test.go): 21 creations across 20 polls at HEAD, at most the cap after
- TestWatcherManagerLeavesAFolderPastTheCapUnwatched, TestAcquireFreshReportsStartedOnlyForNewWatchers, TestAcquireFreshReportsWatchingWhenTheWatcherIsCreated and TestRealtimeReconcilesAFolderTheWatcherCapLeftUnwatched pin the boundary

**File targets:** `internal/server/realtime_lifecycle.go`, `internal/server/realtime_lifecycle_internal_test.go`, `internal/server/realtime.go`

### v1.11-1.12 Every message open re-does work the render cache does not cover

**Depends on:** none

The dark-styling scan and the frame document were rebuilt on every message open, outside the render cache. Both are cached against the same key: measured 98.02 ms → 21.08 ms at the part cap (−78.5 %), clearing the ticket's ≥20 % threshold independently re-measured; the cache-miss path is unchanged within noise. Merged `fdfb1ed`, commit `dca4a6b`. Ticket .scratch/webmail-v1.11/issues/12.

**Acceptance criteria:**

- TestRenderCacheScansForDarkStylingOnce (internal/server) proves the scan is a cache hit, through a counter on the seam rather than a cache-hit proxy
- BenchmarkMessageOpen at the part cap with -count=5 -benchmem, before and after, medians recorded in the ticket

**File targets:** `internal/server/message.go`, `internal/server/bench_internal_test.go`, `internal/sanitize/cache.go`, `internal/sanitize/render.go`, `internal/sanitize/selfdark.go`, `docs/benchmarks.md`

### v1.11-1.13 Two copies of "is this part an attachment" already disagree

**Depends on:** none

`internal/mailparse/walk.go` and `internal/imap/open.go` each decided what counts as the body, what counts as an attachment and which HTML part to render, and they already disagreed on the same message. One classifier — `mailparse.Classify` — now serves both open paths. Merged `fdfb1ed`, commit `8bc963d`. Ticket .scratch/webmail-v1.11/issues/13.

**Acceptance criteria:**

- TestClassifyAgreesAcrossBothOpenPaths (internal/mailparse/mime_test.go) drives both paths over the same messages
- The co-edited TestHasAttachment row carries the reason the expectation moved rather than being silently deleted

**File targets:** `internal/mailparse/walk.go`, `internal/mailparse/mime_test.go`, `internal/imap/open.go`, `internal/imap/part_test.go`

### v1.11-1.14 A Sieve script name reaches a protocol line with an embedded line break

**Depends on:** none

`quote` escaped only backslash and double quote, so a script name containing a line break reached a protocol line and desynchronised the ManageSieve connection. `checkScriptName` rejects an embedded break before any byte is written. Merged `fdfb1ed`, commit `89c90a1`. Ticket .scratch/webmail-v1.11/issues/14.

**Acceptance criteria:**

- TestScriptNameWithAnEmbeddedLineBreakIsRejected (internal/managesieve/client_test.go): the four break shapes through PutScript, SetActive and DeleteScript, then a save on the same connection that must still work — which is what proves the framing survived
- TestFilterSaveRejectsAnEmbeddedLineBreakInTheName pins the handler half

**File targets:** `internal/managesieve/client.go`, `internal/managesieve/client_test.go`, `internal/server/filters.go`, `internal/server/filters_internal_test.go`

### v1.11-1.15 Toggling one calendar's visibility can lose another tab's toggle

**Depends on:** none

`mergeCalendarPref` read every preference and replaced the set, so a write from one tab could drop a toggle made in another. It is now a single-row upsert on the primary key `calendar_prefs` already declared — no migration, no new constraint. Merged `242ce57`, commits `1206238` (reproduction), `13e83a8` (fix). Ticket .scratch/webmail-v1.11/issues/15.

**Acceptance criteria:**

- TestTwoCalendarTogglesDoNotLoseEachOther (internal/server/calendar_prefs_internal_test.go): red at HEAD with the later write replacing the set
- Conformance case calendar_pref_upsert_is_a_single_row pins the seam for both dialects

**File targets:** `internal/store/settings.go`, `internal/storage/sqlite/store.go`, `internal/storage/storage.go`, `internal/storage/conformance/conformance.go`, `internal/server/calendar.go`, `internal/server/calendar_prefs_internal_test.go`

### v1.11-1.16 Nothing fails if the CSRF guard is deleted from seven mutating routes

**Depends on:** none

Seven mutating routes had no CSRF refusal test and nothing failed when a guard was deleted. One table-driven test drives the real router, and completeness is runtime introspection rather than a source scan: `registerRoutes` is driven into a recording `routeRegistrar` and the registered POST patterns are compared with the table both ways plus a count equality (27 rows against 27 patterns, computed). Merged `1b96eab`, commits `d2c4e64` (seam), `6006651` (test), `53cbd32` (widened probe coverage). Ticket .scratch/webmail-v1.11/issues/16.

**Acceptance criteria:**

- TestMutatingRoutesRefuseAWrongCSRFToken (internal/server/csrf_routes_internal_test.go): each row drives the handler with a wrong token and then a valid one
- Completeness is the count equality against the router's registered POST patterns, so a mutating route added without a row fails the test
- The deletion experiment is the reproduction: removing one guard fails its row with status 200, want 403

**File targets:** `internal/server/csrf_routes_internal_test.go`, `internal/server/routes.go`

### v1.11-1.17 One calendar save or delete renders the whole agenda twice

**Depends on:** none

`handleCalendarSave` built the full page before validating and again after the write, so one save or delete loaded the event window twice. It builds once. Merged `1b96eab`, commits `cff7dcb` (reproduction), `8a5890e` (fix). Ticket .scratch/webmail-v1.11/issues/17.

**Acceptance criteria:**

- TestCalendarWriteBuildsOnePage (internal/server/calendar_internal_test.go): four sub-cases over a fake DAV client counting window loads — 2/2/1/1 at HEAD, 1/1/1/1 after
- renderCalendar stays outside the ticket's bounds, so 15's mergeCalendarPref hunk is not overlapped
- Two accepted P2s — the prose-vs-reproduction contradiction and the fragment-based rendered-output assertion — are recorded under the ticket, not dropped

**File targets:** `internal/server/calendar.go`, `internal/server/calendar_internal_test.go`

### v1.11-1.18 Seven schema columns nothing reads — three of them hold a wrong value

**Depends on:** v1.11-1.9, v1.11-1.20

`decode_state`, `decode_error` and `decode_attempts` and four more columns had no reader, three of them holding a wrong value. The columns are dropped by 09's migration, and the decode bookkeeping, both adapters, the conformance cases, the copy tool's column list and the docs paragraph go with them; no file under `migrations/` is this ticket's. Merged `242ce57`, commit `e5c2c40`. Ticket .scratch/webmail-v1.11/issues/18.

**Acceptance criteria:**

- TestSchemaParserReadsKnownSchema (migrations/schema_test.go): the column and nullability pins describe the schema the database now has
- TestSchemaDriftChecksCatchDrift guards the parser's new ALTER TABLE … DROP COLUMN arm, and TestMigrationSetsInLockstep proves both dialects agree
- The 09→18 bisect hazard is recorded on the ticket rather than resolved silently

**File targets:** `internal/cache/envelopes.go`, `internal/storage/sqlite/cache.go`, `internal/server/cache_messages.go`, `internal/imap/envelope.go`, `internal/imap/sync.go`, `internal/cache/index.go`, `internal/storage/migratestore/tables.go`, `internal/storage/conformance/conformance.go`, `docs/deployment.md`

### v1.11-1.19 Dead exports with no caller

**Depends on:** none

`deadcode -test ./...` plus grep found five exported symbols with no caller: `Duration.MarshalText`, `Duration.String`, `loadMigrations`, `RebuildSearchIndex` and `store.Open`. All five are deleted; the two `loadMigrations` call sites move to `loadMigrationsFrom`. The report's premise that `store.Open` skipped the pool sizing was false, and the ticket records the correction. Merged `242ce57`, commit `e9606ff`. Ticket .scratch/webmail-v1.11/issues/19.

**Acceptance criteria:**

- A PRE-CHANGE `deadcode -test ./...` capture naming all five, quoted in lane D's report — a deletion is not pinned by an assertion, and a green suite after the symbols are gone would prove nothing
- TestDurationUnmarshalText (the one surviving, co-edited test) proves the kept unmarshal path
- go build ./... stays green with no dangling reference

**File targets:** `internal/config/config.go`, `internal/config/config_test.go`, `internal/storage/sqlite/cache.go`, `internal/storage/sqlite/cache_test.go`, `internal/store/migrate.go`, `internal/store/migrate_test.go`, `internal/store/store.go`, `internal/store/store_test.go`, `internal/storage/storage.go`

### v1.11-1.20 Postgres writes its filter predicates four times where SQLite factored them once

**Depends on:** none

The same JSON text predicate, flag masks and ordering appeared inline four times in the Postgres backend where SQLite factored them once. Two helpers carry them now, with `CountFiltered` still sending no ORDER BY. Merged `242ce57`, commits `c8d55b5` (the capture, compiling and passing at HEAD), `122cd57` (extraction). Ticket .scratch/webmail-v1.11/issues/20.

**Acceptance criteria:**

- Golden SQL strings captured at HEAD, before the extraction, and asserted byte-identical after
- TestEnvelopesListAndCountShareOnePredicate (internal/cache/envelopes_test.go) pins the four call sites through a pgx.QueryTracer rather than by reading source, and TestEnvelopePredicateHelpersMatchTheCapturedSQL pins the two helpers
- CountFiltered sends no ORDER BY, pinned separately; the unasserted SQLite golden pairs and the +24 source lines are recorded as accepted, not dropped

**File targets:** `internal/cache/envelopes.go`, `internal/cache/search.go`, `internal/cache/envelopes_test.go`

### Verification Gates

- Formatting, build and vet
  ```sh
  gofmt -l . && CGO_ENABLED=0 go build ./... && go vet ./...
  ```
- Full test suite against the dev Postgres cluster (the schema and cache tickets need it)
  ```sh
  go test ./...
  ```
- Race detector on the two packages the sync and auth tickets touch
  ```sh
  go test ./internal/imap/ ./internal/server/ -race -count=1
  ```
- Flakiness: the full suite twice, uncached and serially (the live-DB suites share one cluster, so a concurrent run fails on its own)
  ```sh
  go test ./... -count=1 && go test ./... -count=1
  ```
- Migrations apply to a fresh schema and both dialects stay in lockstep
  ```sh
  go test ./migrations/ ./internal/store/ -run 'TestMigration|TestSchema|TestMigrateCreatesSchema|TestMigrateIsIdempotent' -count=1
  ```
- Blueprint render guard: docs/BLUEPRINT.md must match a fresh render of docs/blueprint.json
  ```sh
  go test ./internal/server/ -run TestBlueprintMDMatchesJSON -count=1
  ```
- Independent reviewer pass per lane, a different model with fresh context

---

## Phase v2.0-1: v2.0: one composition — every surface is a page

The one-composition invariant: every surface renders as one full document — exactly one `main#main`, one `header.app-bar` and one `footer.app-footer` (and one app bar on authenticated pages), no duplicated ids — on a plain GET, on an htmx region swap and on an htmx history restore alike. A swap is an optimisation over that one composition, never a different document. The twelve routes that broke it at `16c40fc` — `/mail/messages`, `/contacts/list`, `/mail/search`, the two mail delete confirms and the seven compose routes — are at zero: `internal/server/composition_internal_test.go` states the definition once (`oneComposition`, `documentProblems`), walks the 29 GET routes that render HTML across 8 document skeletons, and fails in both directions — a surface that breaks the invariant, and a divergence record whose fix has landed and is still recorded. The browser half is the smoke suite's `COMPOSITION` check. The design pass followed the composition work: eleven operator rulings on eleven surfaces, recorded in `.scratch/webmail-v2.0/design-triage-2026-12-02.md` under `## Decisions` (committed at `cb7f5b3`), all eleven landed, plus the app bar's 44px phone hit box the triage listed as still outstanding (`20299d9`); geometry was re-baselined once for the batch (`392fb5a`) and the phone's control row pinned in the smoke suite (`5a97c0e`). Nothing here is tagged: the newest tag is still `v1.11`, and this phase records work merged into `main` at `5a97c0e`, not a release.

### Tasks

### v2.0-1.1 State the one-composition invariant once, in Go

**Depends on:** none

`internal/server/composition_internal_test.go` (new) holds the invariant in one place: `oneComposition` and its single-document clause `documentProblems`, which later work calls rather than restates. `compositionSurfaces` inventories the 29 GET routes that render HTML across 8 document skeletons, recording per route the region its own swaps land in, the chrome the layout owes it and what an htmx swap is answered with; `TestEverySurfaceRendersOneComposition` renders each route on three entry paths (plain GET, `HX-Request`, `HX-Request` + `HX-History-Restore-Request`) through the real handler and templates; `TestEveryHTMLRouteDeclaresItsSurface` drives `registerRoutes` so a GET route added without a surface row, or a declared non-surface with no reason, fails the build; `TestTheInvariantRejectsAWholeDocumentInARegion` is the trap proof — a page's own `<body>` children inserted into its `#main` must report two mains, two bars, two footers and the repeated ids — and `TestTheHTMLParserStaysInItsDeclaredPackages` guards the dependency. Commit `16c40fc`; ticket .scratch/webmail-v2.0/issues/01-composition-invariant.md.

**Acceptance criteria:**

- The invariant is defined once (`oneComposition`, `documentProblems`) and no later test restates it
- The twelve divergences are asserted, not skipped: the test fails when a recorded divergence is fixed and the record is left behind, and when an unrecorded surface breaks the invariant
- A GET route registered without a surface row, or a non-surface declared without a reason, fails TestEveryHTMLRouteDeclaresItsSurface

**File targets:** `internal/server/composition_internal_test.go`

### v2.0-1.2 What the bundled htmx does with a whole-document swap, measured

**Depends on:** none

A spike, because the plan rested on `static/htmx.min.js` read as minified source and two earlier incidents came from a test passing while the browser did something else. `tools/browser-smoke/cmd/composition-diag` drove 24 attribute combinations and a keystroke table in a real headless Chrome against a fixture server. Measured: `hx-select` inserts the selected node itself, not its children, so the only clean shapes name the same element in `hx-select` and `hx-target` with `outerHTML`; without `hx-select` every swap style leaves two `main#main`, two bars, two footers, 13–14 duplicated ids and a nested document; a selector that matches nothing deletes the target, so the server must always render the region, error paths included; and `HX-Request-Type` is computed at request-build time, before `HX-Retarget` can act, so `full` cannot distinguish a region swap from a body swap. Commit `f9ea8c3`; ticket .scratch/webmail-v2.0/issues/02-swap-mechanism.md.

**Acceptance criteria:**

- The swap contract every converted route follows is a measured result, not a reading of minified source
- The `outerHTML` + self-naming `hx-select` shape is the one the routes adopt; `innerHTML` is measured to duplicate the region
- The failure modes the tests must catch (duplicate chrome, duplicated ids, a nested document, a missing target) are recorded with the case that produced each

**File targets:** `tools/browser-smoke/cmd/composition-diag/main.go`

### v2.0-1.3 The twelve divergent routes become one document each

**Depends on:** none

`internal/web/render.go` gains one shell model, with the fragment path kept only as the transition seam the swap mechanism needs (`d52430a`). The mailbox list route becomes the mailbox page (`c8bf5ab`), the two delete confirms become mailbox pages (`7d7dc63`), the contacts list route becomes the contacts page (`1b4c803`), search stops rendering a page of its own and answers with the mailbox document on every entry path (`ed4dedf`), and the seven compose routes get one home (`de545d6`). The regression that made the gap visible — the message Back link lacked `hx-select`, so Esc inserted a whole document into `#mail-pane` — is fixed and pinned at `0df7bd6`, with `internal/server/swap_select_internal_test.go` asserting that every swap site's `hx-select` names the element its `hx-target` does.

**Acceptance criteria:**

- Zero divergence records remain in `compositionSurfaces`: every route renders the same one composition on a plain GET, an htmx swap and a history restore
- Every swap site names its own target element in `hx-select` with `outerHTML`, so a document response lands only at the region
- The replacement page for a converted route is the page the route is, never a second rendering of it

**File targets:** `internal/web/render.go`, `internal/server/swap_select_internal_test.go`, `templates/base.html`, `templates/partials/mail.html`, `templates/partials/search.html`, `templates/partials/compose.html`, `templates/partials/contacts.html`

### v2.0-1.4 One navigation bar, and the surface it replaces

**Depends on:** none

Authenticated surfaces keep their chrome when they are loaded by URL rather than by a press inside the app (`b875a0d`); the layout draws one navigation bar, with the mailbox keeping the session controls (`1cc524d`, `c4d2d40`), and the phone gets a compact session menu so the bar stays one row at 390px (`671ef36`). The Help destination and the `/help` surface it pointed at are deleted (`cedfafc`), the keyboard map it duplicated living in the footer's `?` button and the dialog it opens. The bar keeps five destinations — Mail, Calendar, Contacts, Settings, Filters — because it lists places and not documentation (`internal/web/render.go`, `barLinks`).

**Acceptance criteria:**

- Every authenticated surface carries exactly one `header.app-bar`, on all three entry paths
- The bar is one row at 390×844 and at 1440×900, and its phone controls meet the 44px target
- `/help` is gone from the router and the bar, and the `?` dialog is the only rendering of the keyboard map

**File targets:** `templates/base.html`, `templates/partials/mail.html`, `static/session-menu.js`, `static/app.css`

### v2.0-1.5 The browser proof: three entry paths and the message round trip

**Depends on:** none

The Go tests pin composition in the renderer; the smoke suite pins it with real input and real history. `COMPOSITION` drives seven surfaces (`/mail`, `/calendar`, `/contacts`, `/settings`, `/filters`, `/mail/search`, `/compose`) by a hit-tested click, by the browser's own Back (`chromedp.NavigateBack`) and by a full page load, and requires one identical signature across all three: the counts of `main#main`, `header.app-bar` and `footer.app-footer`, the bar's ordered `href`s with `aria-current` marked, the content bands above the surface's own content, and every repeated id with its count — each reading independently one document, not merely equal to the others. `MESSAGE-ROUNDTRIP` covers the open-and-return cycle that the duplicated-surface defect came from. Commit `53efe29`; ticket .scratch/webmail-v2.0/issues/11-three-entry-path-check.md.

**Acceptance criteria:**

- All three entry paths produce an identical composition signature on every one of the seven surfaces
- Each reading is asserted to be one document on its own, so three copies of a broken page cannot pass on equality
- The band count above a surface's own content is asserted absolutely as well as for equality
- Each check is shown red against the defect it covers before it is accepted

**File targets:** `tools/browser-smoke/cmd/smoke/main.go`, `tools/browser-smoke/README.md`

### v2.0-1.6 Retire the assertions the composition change made obsolete

**Depends on:** none

The dual-path assertions that pinned page-vs-fragment duality as a contract were retired rather than left to pass for the wrong reason, and every behaviour the composition table does not cover kept its test. Commit `3d0a79d`; the enumeration and what replaced each retired assertion is in ticket .scratch/webmail-v2.0/issues/10-retire-dual-path-tests.md, which records the scoping pass's "23 dual-path tests" as a stale hypothesis rather than a target.

**Acceptance criteria:**

- No test asserts that a route renders differently by entry path
- Every retired assertion names the behaviour that replaced it, and no behaviour outside composition lost its guard

**File targets:** `internal/server/message_internal_test.go`, `internal/server/folders_internal_test.go`, `internal/server/surface_chrome_internal_test.go`

### v2.0-1.7 The mailbox band: merged, then removed

**Depends on:** none

The mailbox drew two top bars — the layout's and a row of its own. The first answer merged them into one band above `.mail-body` (`7eef172`); the operator rejected that, because the band spanned a sidebar it had nothing to do with and duplicated the filter row. The correction deleted the band outright: the sidebar carries the folder `h1`, the list column carries one control row inside `#mail-pane`, and Compose and Search join the filter row as 44px glyph buttons (`24cd524`), with the band's geometry metric dropped (`45f373d`). Tickets .scratch/webmail-v2.0/issues/08c-merge-mailbox-toolbar.md (superseded) and 08d-band-removed-control-row.md.

**Acceptance criteria:**

- No band of any kind is drawn above `.mail-body`
- The loaded folder's name is the page's only `h1`, and it is where the folder is already marked
- The list column's one control row stays inside `#mail-pane`, so a filter swap does not touch the field it was typed into

**File targets:** `templates/partials/mail.html`, `static/app.css`, `internal/server/testdata/golden/mail.html`

### v2.0-1.8 The design pass: eleven operator rulings, all landed

**Depends on:** none

The operator read a screenshot triage of every surface and ruled on eleven of its findings; the rulings, each with the alternative rejected, are the specification and are recorded in `.scratch/webmail-v2.0/design-triage-2026-12-02.md` under `## Decisions` (`cb7f5b3`). Landed: the mailbox's one control language, where the pills become one control each (`85a3333`); the list's top edge and the disappearing quota line (`3a47ab3`); the calendar's chrome cut from five rows to two, with `Show calendar` moved into Settings (`1eef0b8`, `b4fcb8c`); search's heading centred on the form's axis (`f209416`); contacts stacked as one column (`b399666`); compose on one measure with Send, Save draft and Discard at the top (`7ed434d`); the message action row tiered with Delete outside the disclosure, and the body frame sized to its content (rulings 7 and 11, `279110a`, with the two body rendering paths pinned at `db31475`); the phone's masked, snapping folder strip with its filter row (rulings 8 and 9, `b748079`); and the settings column's panel border (`4d2d593`). The three fixes the triage listed as already landed or outstanding also shipped: the mailbox heading visually hidden rather than painted (`8cac10a`), the duplicate `.section-back` link removed from six surfaces (`acc6726`), and every app-bar destination given a 44px hit box on a phone without wrapping the bar (`20299d9`).

**Acceptance criteria:**

- Each of the eleven rulings is visible on its surface, and the rejection recorded beside it was not the shape that shipped
- The `Show calendar` preference lives in Settings and the calendar chrome is two rows, with the grid's measured top edge re-baselined
- The app-bar destinations are 44px at 390px wide while the bar stays one row at its stated height
- `ROW-FILTER` pins the phone's two-row control row

**File targets:** `.scratch/webmail-v2.0/design-triage-2026-12-02.md`, `templates/partials/mail.html`, `templates/partials/calendar.html`, `templates/partials/search.html`, `templates/partials/contacts.html`, `templates/partials/compose.html`, `templates/partials/message.html`, `templates/partials/settings.html`, `static/app.css`, `tools/browser-smoke/geometry-baseline.json`

### v2.0-1.9 The calendar event block is one anchor: pointer drag and resize removed

**Depends on:** none

The hour grid's event block was a `div` whose title alone was the link, with a pointer-capture drag handler owning the rest of the box; that handler is what swallowed a press on the title and caused the `fdbcb6f` click regression, and it had been patched by deferring the capture past a move threshold — managing a bug class instead of removing it. Commit `1524c82` makes the block one anchor over its whole box, so a press anywhere opens the editor and Tab, Enter and Space reach it natively, and deletes the drag and resize machinery with it: the document pointer listeners, the move threshold, the capture, the suppress-click flag, the resize handle, the arrow-key delta handlers, the post-swap focus restoration they needed, and the hidden save form they submitted through. `static/calendar-grid.js` is gone and the grid loads no script at all. This supersedes the drag, resize and keyboard-move half of task v0.8-1.5.

**Acceptance criteria:**

- A press anywhere on an event block opens the editor, and Tab plus Enter/Space reach the same block (the CALENDAR-GRID smoke check)
- `static/calendar-grid.js`, the pointer capture, the resize handle and the keyboard move/resize handlers are gone, and the grid loads no script
- The hour grid's time axis and DST-exact placement are unchanged, and the form and cell-click paths still work without JavaScript

**File targets:** `templates/partials/calendar.html`, `static/app.css`, `internal/server/calendar_grid_internal_test.go`, `tools/browser-smoke/cmd/smoke/main.go`

### Verification Gates

- Formatting, build and vet
  ```sh
  gofmt -l . && CGO_ENABLED=0 go build ./... && go vet ./...
  ```
- The one-composition invariant across every surface and all three entry paths, plus the swap contract at every swap site
  ```sh
  go test ./internal/server/ -run 'TestEverySurfaceRendersOneComposition|TestEveryHTMLRouteDeclaresItsSurface|TestTheInvariantRejectsAWholeDocumentInARegion|TestTheDeleteConfirmsAreMailboxPages|TestSwap|TestHTMLParserStaysInItsDeclaredPackages' -count=1
  ```
- Browser proof in the nested smoke module (not wired into go test or CI): COMPOSITION, MESSAGE-ROUNDTRIP, ROW-FILTER, CALENDAR-GRID
  ```sh
  cd tools/browser-smoke && go run ./cmd/smoke
  ```
- Rendered-geometry drift guard on the design batch's re-baselined metrics
  ```sh
  cd tools/browser-smoke && go build -o /tmp/geometry ./cmd/geometry && /tmp/geometry -check
  ```
- Blueprint render guard: docs/BLUEPRINT.md must match a fresh render of docs/blueprint.json
  ```sh
  go test ./internal/server/ -run TestBlueprintMDMatchesJSON -count=1
  ```

---

## Phase v2.0-2: v2.0 hardening: the audit's findings, and the server that was not doing what it said

The arc that landed under the v2.0 banner after v2.0-1 closed: the security audit's L1/L2/M1 findings, the availability and CI items of the same reviews, and the configuration keys the ops set had no way to reach. None of it was planned when the 2.0 line was drawn — it is recorded as a phase because it shipped into `main` under the same untagged banner, and a reader of the plan of record would otherwise take `v2.0-1` for the whole of it. The defects were shipped-not-fixed in 1.x, so several are deploy-for changes rather than schedule-for ones: `[server.tls]` was parsed, validated and documented while the listener served cleartext, and SIGTERM killed the process outright. Nothing here is tagged; the newest tag is still `v1.11`. The operator-facing words are the `[v2.0]` section of `CHANGELOG.md`, and the upgrade steps are `docs/release-notes-v2.0.md`.

### Tasks

### v2.0-2.1 Security: request paths, held credentials, and command framing

**Depends on:** none

Four audit findings, each closed at the seam every caller shares rather than at the handler that was reported. **M1** (`3325dba`): CardDAV and CalDAV resource paths taken from the request went straight to go-webdav, which resolves a leading-slash path against the configured host, so an authenticated user could reach another principal's cards and events; `dav.ValidateResourcePath` refuses empty, relative, traversing (including repeatedly percent-decoded `%2e%2e`/`%2f`) and collection-less paths, the address book validates against its discovered collection and the calendar against the paths `ListCalendars` reports, and `df28675` re-proves the guard against go-webdav v0.8.0. **L1** (`6526735`): `pushUndoMove` stored `user.Password` in the entry for up to 30 s × 50 entries; the entry now holds no credential and the closure reads the session user from the request context, failing with `errUndoSessionGone` when there is none. **L2** (`4cde8c4`): compose read every upload into RAM, so a request's peak attachment bytes equalled the whole upload set; each upload is spooled to an `os.CreateTemp` file and the MIME writer streams it through a 64 KiB buffer, with `Message.Cleanup` on both the success and the failure path. **Finding 18** (`97ada14`): a root `config.toml` may hold the key that decrypts every stored password, so it is gitignored and `Load` warns with the path, the mode and the `chmod` when group or world access is granted. Finding 26's remainder (`f173cc2`) closes with them: `GetScript` quoted the caller's name straight onto the wire, so a name carrying CR/LF split the command and ran a second one against the pooled account.

**Acceptance criteria:**

- A DAV request naming a path outside the user's own collection is refused at the client seam, so every caller inherits the check, and the check bounds what the rendered agenda shows
- No undo entry holds a credential; an undo with no live session renders the standard expired text and moves nothing
- Compose's peak attachment memory does not scale with the upload set, and spool files are removed on both the success and the failure path
- A ManageSieve script name carrying CR, LF or NUL cannot split the command, and a name still reaches the wire unchanged

**File targets:** `internal/dav/resource.go`, `internal/addressbook/addressbook.go`, `internal/calendar/calendar.go`, `internal/server/undo.go`, `internal/compose/message.go`, `internal/managesieve/client.go`, `internal/config/config.go`

### v2.0-2.2 Login: an address ceiling, a refunded slot, and an audit line that cannot enumerate users

**Depends on:** none

The limiter keyed only on (client IP, username), which is right — keying on the address alone would let an attacker lock a victim out — but a spray that spends one guess per username met no ceiling at all. `6fa1887` adds a coarse counter on the client address alone (50 failures per 15 minutes across all usernames, against the keyed counter's 5). `41de3b6` fixes what that introduced: the coarse slot was reserved before the credentials were read and never paid back, so the fifty-first correct sign-in from one address answered 429 before the password was read — a shared egress, a browser harness or a CI sweep reaches fifty logins in minutes, and this was hit in practice and misread as a broken harness; a success now releases the slot it reserved, one per success rather than the whole budget, so the anti-spray property holds. `715d765` degrades to an in-process limiter when the shared store fails instead of refusing logins. `cd4c2d3` makes every login outcome one `info` line — success, invalid credentials, locked out — carrying the resolved client address and the request id, and a nonexistent account logs exactly what a wrong password logs, so the log is not a user-enumeration oracle (`TestLoginAuditDoesNotEnumerateUsers`). `dc9190a` and `4639ede` make the lockout message quote the wait the retry needs, not the window length. The policy is ADR-0022.

**Acceptance criteria:**

- A correct password from an address that has spent its coarse budget is not refused by the coarse counter
- The coarse counter still bounds a spray, and the keyed limiter still caps attempts per (address, username)
- Success, invalid credentials and lockout are distinguishable in the log, which carries no password, password-derived value or session id
- A failed login for a nonexistent account logs exactly what a wrong password logs

**File targets:** `internal/server/auth.go`, `internal/server/login.go`

### v2.0-2.3 The browser-facing surface: cookie binding, CSP, the frame's title, the service worker

**Depends on:** none

`cookieName()` now always returns `__Host-<configured name>` (`7d4b38f`), so `session.cookie_name` names the cookie without being able to strip the origin binding: a sibling subdomain can no longer donate its own session or shadow the real cookie, which `SameSite=Lax` does not prevent. The app CSP names `form-action 'self'`, `base-uri 'self'` and `object-src 'none'` (`527715c`) — none of the three inherits from `default-src`, so a sanitizer bypass could previously repoint a form off-origin or inject a `<base>` that retargets every relative URL — and the threat model records the additions and that htmx's script-evaluating forms are blocked by design. The sandboxed message frame's title names the sender and the subject instead of a generic "Message body", where a screen reader announces the frame out of context (`c866ca7`); its opaque origin, token list and frame CSP are unchanged. The service worker stops caching rendered pages altogether (`7ce57ac`): it caches the public shell only, so a second user of the same browser profile cannot be served the first user's mail after a server-side session end, which the old 12-hour network-first window bounded but did not remove.

**Acceptance criteria:**

- The session cookie is always written with the `__Host-` prefix and cannot be configured without it
- The app CSP names `form-action`, `base-uri` and `object-src`, and the sandboxed frame keeps its own stricter policy
- The service worker stores no authenticated navigation and no page carrying a CSRF token
- The frame's accessible title names the message, falling back only when the render carries neither sender nor subject

**File targets:** `internal/server/login.go`, `internal/server/middleware.go`, `static/sw.js`, `templates/partials/message-body.html`

### v2.0-2.4 The listener does what its configuration says, and stops without cutting a send

**Depends on:** none

**TLS was never applied** (`7fbec63`): `[server.tls]` was parsed, validated and documented in `docs/deployment.md`, and the listener was a bare `ListenAndServe`, so an operator who enabled it served plaintext HTTP on that port with a `Secure` session cookie the browser drops. The listener is now `newHTTPServer`/`serveHTTP`/`serve`, so it is testable, sets TLS 1.2 minimum and fails the start on unusable key material rather than degrading. **SIGTERM killed the process** (`36bd8fb`): `main`'s body is `run(ctx)` under `signal.NotifyContext`, ending in `Shutdown` bounded by a 15 s grace window with keep-alives disabled, so in-flight sends finish and the storage, IMAP, IDLE and ManageSieve defers run — every startup error path used to call `os.Exit` and skip them. **The listener had one bound out of four** (`d3ef46b`): `ReadTimeout` (5 min), `IdleTimeout` (2 min) and `MaxHeaderBytes` (32 KiB) join `ReadHeaderTimeout`, all of which net/http leaves unbounded at their zero value. **Writes** (`9522388`): each long-lived path states its own deadline through `http.ResponseController` — `/mail/updates` re-arms its wait plus slack, attachment and part streaming arms a fresh 10 s per 32 KiB chunk, `/static/` one absolute 30 s — over a 2 min server backstop, because a client that read one byte and stopped could pin a goroutine and its pooled IMAP connection indefinitely. **The shipped unit could not write its own database** (`ebac0af`): `ProtectSystem=strict` with no writable path, so the documented SQLite deployment could not create the database at all, and no `UMask=` meant the `-wal`/`-shm` sidecars carrying encrypted vault pages were created 0644; the unit gains `StateDirectory=webmail`, `StateDirectoryMode=0700` and `UMask=0077`, mirrored in the runbook's self-contained snippet, and three tests read the unit and the doc and fail if either regresses.

**Acceptance criteria:**

- A `[server.tls]` deployment serves TLS and refuses to start on unusable certificate or key material instead of falling back to cleartext
- SIGTERM finishes in-flight requests within the grace window and closes storage, IMAP, IDLE and ManageSieve in dependency order
- A client that stops reading is released with a deadline error on every long-lived path, and a poll that waits its full timeout is not cut
- The shipped unit can create and write the SQLite database with 0077 modes, and the runbook's copy matches the shipped unit

**File targets:** `cmd/webmail/main.go`, `internal/server/server.go`, `internal/server/deadline_internal_test.go`, `systemd/webmail.service`, `docs/deployment.md`

### v2.0-2.5 IMAP: the request's end reaches the socket, and a background panic stops taking the process down

**Depends on:** none

Every pooled command ran under `boundedWait(context.Background(), ...)`, so a request context that ended — a closed tab, a timed-out page — never reached IMAP and the command held a pooled connection for the full 30 s command timeout (`2e512ed`). Thirteen command entry points now thread the request's context through their interfaces. The harder half: an IMAP reply cannot be cancelled, so the reply a departed caller was waiting for is still in the socket's reader and the next command would read it as its own answer — a command abandoned mid-flight therefore marks its client broken, and `Pool.release` closes the connection and frees the slot instead of returning it to the idle list. `ae31f6a` covers the four long-lived goroutines (the pool's command goroutine, the watcher's run loop, its IDLE wait, and the cold-sync fill) with one recover and a stated decision for each, where before only the HTTP middleware recovered and a single background panic took every session in the process down.

**Acceptance criteria:**

- A cancelled request stops its IMAP work at the caller's deadline instead of at the command timeout
- A connection abandoned mid-flight is closed, not returned to the idle list, so no later command reads another command's reply
- Each covered goroutine states what happens after its recover, and a panicking background goroutine does not end the process

**File targets:** `internal/imap/client.go`, `internal/imap/pool.go`, `internal/imap/watcher.go`, `internal/server/syncflight.go`

### v2.0-2.6 The fan-out is measured before it is cut

**Depends on:** none

The review's fan-out claim could not be measured, because every existing benchmark fakes the socket. `843c9c4` adds the instrument — `imap.TrafficCounter` tallies commands and pool acquires for whoever attaches one to the request context, logged at `debug` — and the before numbers from the in-process go-imap server in `tests/faketier`. The cuts followed the numbers: opening a message stopped building a whole `MessagePage` for the neighbour rows and one capability answer, 8 commands/3 acquires to 6/2 (`74e0a86`); the open probes MOVE once instead of twice (`0e4eb03`) and the folder tree, quota and MOVE answer are memoised per invocation (`32e23d6`); the pool's liveness NOOP stays, with the reason written down (`3808900`). `e656a18` halves a filtered render by reading the page and its total in one statement (`count(*) OVER ()` read from the first row and discarded, with a fallback count for an empty page): 21.3 ms list plus 25.5 ms count became 20.8 ms, one scan, on a 10k-row corpus.

**Acceptance criteria:**

- The commands and acquires one request costs are observable without a benchmark that fakes the socket
- Each cut is justified by a before-and-after count, and the one rejection (the pool's liveness NOOP) records why it stays
- A filtered page reports its true total from one statement, including past the end and with no matches

**File targets:** `internal/imap/pool.go`, `internal/server/message.go`, `internal/server/requestmemo.go`, `internal/cache/envelopes.go`, `tests/faketier/traffic_test.go`

### v2.0-2.7 Both caches get a bound, and the persisted one gets a lifecycle

**Depends on:** none

The in-memory render cache was bounded by 256 entries alone while a body is capped only by the 1 MiB MIME part cap and the frame document is stored as a second entry, so 256 entries could hold roughly a quarter of a gigabyte of RSS; `RenderCache` now carries a 64 MiB byte bound beside the entry bound and evicts least-recently-used entries until both hold, always keeping the entry just inserted (`e1c3cae`). The persisted `message_render` had no lifecycle at all: no deletion on expunge, on a mailbox wipe or on a UIDVALIDITY change, and no age bound, so every opened message could leave up to a mebibyte behind for good. `005159a` hooks deletion into the two seams every envelope delete already funnels through (`EnvelopeRepository.Delete`, `DeleteMailbox`) and adds `PurgeOlderThan` to the maintenance sweep with a 30-day retention; the index pair is additive per dialect (`0013_render_cache_lifecycle` in Postgres, `0014_` in SQLite), so a rollback to the previous binary still reads and writes the table.

**Acceptance criteria:**

- The L1 cache is bounded in bytes as well as entries, and an entry is never evicted before it is read
- A message's cached render is deleted with its envelope, and a UIDVALIDITY wipe deletes the folder's rows UIDVALIDITY-blind
- A render older than the retention window is purged in bounded batches by the sweep
- The migration pair is additive: no column and no row changes, so the previous binary still works after it runs

**File targets:** `internal/sanitize/cache.go`, `internal/cache/rendercache.go`, `migrations/postgres/0013_render_cache_lifecycle.sql`, `migrations/sqlite/0014_render_cache_lifecycle.sql`

### v2.0-2.8 Dependencies move on evidence, and the automation gap stays recorded as open

**Depends on:** none

go-imap/v2 to `beta.9` (`007a7b3`), go-managesieve v0.1.7 to v1.1.0 (`2548d85`), `modernc.org/sqlite` v1.60.1 to v1.64.0 (`cf098b5`), go-webdav v0.7.0 to v0.8.0 (`691a7b1`), the root module's safe transitive set to its latest patch/minor (`0f15184`) and the browser-smoke module's chromedp and cdproto (`798b3f9`). Each carried the evidence its risk asked for rather than a green build: the betas were diffed from the module cache for the behaviours this tree depends on, with the procedure written down in ADR-0023 (`81e42a3`); the SQLite bump was checked over 19 search queries for byte-identical results, because the FTS5 trigram index behind full-text search comes from that module; and the DAV traversal guard was re-proven against the new client (`df28675`). `eaf30a9` records that the dependency-update automation gap is open, with what was checked and why no Renovate or Dependabot config was added, so the next reader does not re-litigate it.

**Acceptance criteria:**

- Each bump states the behaviours at risk and the evidence that they still hold
- The beta upgrade procedure is written down once, in ADR-0023, and a beta bump follows it
- The dependency-update gap is recorded as open rather than closed by an ADR that only describes it

**File targets:** `go.mod`, `go.sum`, `tools/browser-smoke/go.mod`, `docs/adr/0023-beta-dependency-upgrades.md`

### v2.0-2.9 CI and release: pinned, reproducible, checksummed, and no committed binaries

**Depends on:** none

govulncheck was absent from the workflow and unpinned (`@latest`) in `scripts/ci.sh`, where an unpinned scanner can flip a verdict on a commit that did not change; `95f7199` pins it to v1.10.0 in both places as a two-tier gate and SHA-pins the checkout, which the release workflow's own action already was. `54062ef` puts `-trimpath` and `-ldflags "-s -w"` on the release build, so two machines building the same tag produce the same paths in a traceback and no symbol or DWARF table ships, generates a sha256 beside the artifact and `test -s`s it, because the publish action silently skips a file it cannot find. The two committed ELF probe binaries are untracked (`77181a7`). `/static/` first gained a content-hash ETag and gzip (`b3ba2f9`), then content-addressed URLs (`528d862`): the layout emits `/static/<hash>/<asset>` answering `max-age=31536000, immutable`, while the versionless path keeps serving with `no-cache` because `static/sw.js` precaches those names by hand and a 404 there would take offline mode with it; a stale hash redirects to the current one rather than 404ing.

**Acceptance criteria:**

- The vulnerability scanner is pinned and gates both the workflow and `scripts/ci.sh`
- A release publishes a checksum with the artifact, and a missing checksum fails the step instead of publishing the binary alone
- A hashed asset URL is immutable, the versionless path still serves, and a stale hash redirects rather than 404s
- No built binary is tracked in the repository

**File targets:** `.gitea/workflows/ci.yaml`, `.gitea/workflows/release.yaml`, `scripts/ci.sh`, `internal/server/routes.go`

### v2.0-2.10 Configuration and behaviour the ops set had no way to reach

**Depends on:** none

The logger was `slog.Default()` everywhere with no level, so every `slog.Debug` in the process was dead in production — including `store.LogPoolStats`, the record added to make an exhausted connection pool observable instead of inferred; `[log] level` (`WEBMAIL_LOG_LEVEL`) now selects `debug`, `info`, `warn` or `error`, defaults to `info` per the written policy and rejects anything else at startup (`a81383e`). The undo capacity was one stack for the whole process while the documentation said per account, so one account's destructive action could push another's entry out of the 50-entry window; the stack is keyed by account (`670a9f0`). A message may carry at most 1000 MIME parts, spent across the whole tree and reported as the existing parse warning, where thousands of tiny parts previously cost thousands of classifications (`5c16fb7`). The hygiene sweep deletes the dead `internal/deps` pin package, three hooks nothing dispatches and the slice `omitempty` tags (`11f78f9`), and the IMAP result types map onto a mailbox vocabulary so the server names one concept one way (`fe5d63d`).

**Acceptance criteria:**

- `[log] level` is documented, defaults to `info`, rejects an unknown value at startup, and makes the pool-health record visible at `debug`
- Undo capacity and eviction are per account, and an undo cannot resolve an entry another account created
- A message past the part cap records one parse error and stops reading its remaining siblings
- The unexported-but-unused pin package, the undispatchable hooks and the restated slice tags are gone with `go mod tidy -diff` clean

**File targets:** `internal/config/config.go`, `internal/undo/undo.go`, `internal/mailparse/walk.go`, `cmd/webmail/main.go`

### Verification Gates

- Formatting, build and vet
  ```sh
  gofmt -l . && CGO_ENABLED=0 go build ./... && go vet ./...
  ```
- The security and server suites the arc changed: DAV path authorization, the login limiter and its audit line, undo without a credential, attachment spooling, the listener's TLS and drain and per-path deadlines
  ```sh
  go test ./internal/dav/ ./internal/addressbook/ ./internal/calendar/ ./internal/server/ ./cmd/webmail/ -count=1
  ```
- The IMAP request lifecycle and the traffic instrument, against the in-process mail server
  ```sh
  go test ./internal/imap/ ./tests/faketier/ -run 'TestTraffic|TestPool|TestWatcher|Cancelled|Abandoned' -count=1
  ```
- Blueprint render guard: docs/BLUEPRINT.md must match a fresh render of docs/blueprint.json
  ```sh
  go test ./internal/server/ -run TestBlueprintMDMatchesJSON -count=1
  ```

---
