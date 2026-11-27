# Email-HTML sanitization security review — webmail (committed HEAD)

**Reply (≤20 lines):**
The untrusted-HTML surface runs from `internal/mailparse` (MIME decode → `Message.Plain/HTML`, CRLF-sanitized metadata) through `internal/sanitize` (one shared immutable UGC-based bluemonday policy + property-allowlisted inline CSS + remote-image rewrite) into a `sandbox=""` opaque-origin srcdoc iframe carrying its own `default-src 'none'` CSP, with attachments served from a type-narrowed same-origin part endpoint — a defense-in-depth design that holds up well on the render path. Findings: **0×P0, 2×P1, 4×P2**. The single most important: **P1-1 — the reply/forward quoting path (`internal/compose/reply.go:202-219`) re-embeds the attacker's raw, unsanitized HTML into outgoing mail and drafts with no re-sanitization anywhere on the compose/send path (`internal/server/compose.go:304`)**; it is inert against this app (textarea is template-escaped; the user's own Sent view re-sanitizes) but launders attacker markup — tracking pixels, phishing layout — to third-party recipients under the user's identity.

---

## (a) Surface map

**Entry (decode, no security policy here — raw material only)**
- `internal/mailparse/parse.go:20` `Parse` (full-message walk) and `:36` `Open` (IMAP open-fetch path) — the two producers of the model.
- `internal/mailparse/parse.go:58-67` part selection: first `text/plain` wins (`ADR-0008`), first `text/html` set as `m.HTML`; per-part 1 MiB cap (`DefaultMaxPartBytes`, model.go:12).
- `internal/mailparse/model.go:21-24` — `Plain` decoded; `HTML` explicitly "decoded but unsanitized… sanitization happens in the render layer"; `:35` `InlineCID` map (bare Content-ID → IMAP section).
- `internal/mailparse/parse.go:90,108` + `headers.go:15` — attachment/cid metadata CRLF-sanitized (`sanitizeHeaderValue`) before entering the model; transfer/charset decode is lenient, errors collected per part.

**Sanitization (the policy layer)**
- `internal/sanitize/policy.go:24,32` — `emailPolicy` and `cidPolicy`, built once at package init from UGCPolicy; `Policy()` returns the shared read-only policy.
- `internal/sanitize/policy.go:50-96` `buildEmailPolicy`: UGC base + `html/head/body/title/center`; legacy font/bgcolor/table attrs behind regexes; **no iframes, no `<style>`, no AllowUnsafe, no srcset/ping/poster**; `:81-89` `RequireParseableURLs(true)`, `AllowRelativeURLs(false)`, schemes `http/https/mailto` (+`cid` on the render policy only), `RequireNoFollowOnLinks`, `RequireNoReferrerOnLinks`, `AddTargetBlankToFullyQualifiedLinks(true)`.
- `internal/sanitize/css.go:49-140` inline-style property allowlist (global, `AllowStyles(...).Globally()` via `:142`); `:21-45` forbidden token list (`url(`, `image-set(`, `image(`, `var(`, `env(`, `attr(`, `expression(`, `progid:`, `behavior:`, `@import`, `javascript:`, `vbscript:`, `data:`, `http:`, `https:`, backslash); `:150` `safeStyleValue` rejects control bytes and checks the whitespace-collapsed value; `:169` `safePositionValue` = static|relative only.
- `internal/sanitize/remote.go:61` `RenderBody` = sanitize → `:70` `resolveRemote` (re-parse with x/net/html, rewrite `<img>`); `:103` srcset always removed; `:102` cid→same-origin part URL or blocked placeholder; `:142` `stripCIDReference` on every non-`img` element; `:156,165` blocked placeholder + root-relative part-URL validation; `RemoteAsk/Allow/Never` with `ParseRemotePolicy` safe-default ask.
- `internal/sanitize/cache.go:101-113` LRU memo + `internal/cache/rendercache.go` persisted L2 — keyed by identity+policy+origin, stamped with `SanitizeVersion` (cache.go:15).
- `internal/server/message.go:535-565` `renderHTMLBody`: message.render plugin hook → render cache → `MessageDocument`; `:693-703` `requestOrigin` (X-Forwarded-Proto only from trusted proxy).

**Render (the boundary the ADRs make authoritative)**
- `internal/server/message.go:563-564` — `view.HTMLBody` (never rendered by any template) and `view.SRCDoc` = `MessageDocument(body, MessageScopeCSP(origin, allowRemote))`.
- `templates/partials/message-body.html:2` — `<iframe sandbox="" srcdoc="{{.SRCDoc}}">`; `SRCDoc` is a plain string so html/template escapes it as an attribute value (single correct round of escaping).
- `internal/sanitize/render.go:41` `MessageScopeCSP` = `default-src 'none'; img-src <origin> data: [http: https:]; style-src 'unsafe-inline'`; `:62` `MessageDocument` re-parses, marks external links (`:82`), injects frame CSS then CSP meta first in head (`:129`).
- `internal/server/middleware.go:178,193` app-scope CSP (`script-src 'self'`, `frame-ancestors 'none'`) + nosniff/DENY/no-referrer/Permissions-Policy/HSTS.
- `static/message-frame.js` — auto-fit + external-link confirm helper; inert under `sandbox=""` (documented, see P2-3).

**Plain-text path**
- `templates/partials/message-body.html:3` `<pre>{{.Body}}</pre>` (auto-escaped); `internal/server/message.go:505-514` `applyBody` prefers plain, else HTML through `renderHTMLBody` — the old ticket-19 "html2text raw-text fallback" is gone (message_internal_test.go:429-476 pins both the sanitized fallback and malformed-HTML cleanliness).

**Compose / reply-forward quoting**
- `internal/server/reply.go:92-108` `applyComposePrefill` → `compose.Reply/Forward`; `internal/server/reply.go:125-126` passes `m.Plain`/`m.HTML` raw as `ReplyTarget.Text/HTML`.
- `internal/compose/reply.go:202-219` `quotedBody`: plain quote from `Text` (or html2text of raw HTML); **HTML quote wraps `orig.HTML` verbatim in a `<blockquote>`**.
- `templates/partials/compose.html:58` `<textarea>{{.Body}}</textarea>` — escaped in-form.
- `internal/server/compose.go:231-308` `buildMessage` → `compose.go:304` `msg.HTML = page.Body` (no sanitization) → `internal/compose/message.go:220-221` written as `text/html`.

**Attachments / inline images**
- `internal/server/part.go:66` `partSectionShape` regex gate; `:71` `partURL` (root-relative, `url.Values`-escaped); `:82-101` handlers; `:158` inline only for `image/*`; `:176-199` `safePartContentType`/`isSVGMediaType` (SVG demoted to octet-stream); `:101-175` `servePart` + `setDownloadHeaders` (RFC 2231 via `mime.FormatMediaType`, nosniff, attachment disposition for everything else).
- `internal/server/message.go:441-457` `applyAttachments` (QueryEscaped same-origin URLs).

**Envelope / list / click paths**
- `templates/partials/message.html` — subject/from/to/cc via `{{.}}` auto-escape; `templates/partials/message-list.html:43-44` — `MarkMatches .From` etc.; `internal/server/matches.go:117,130` — `markText` returns `template.HTML` built **entirely** from `html.EscapeString` output.
- Links in the frame: mailto/http(s) survive the policy with `rel="nofollow noreferrer"` + `target="_blank"`; click behavior governed by `sandbox=""` (see P2-3).

## (b) Findings

### P1-1 — Reply/forward quoted HTML is re-emitted unsanitized
- **Where:** `internal/compose/reply.go:202-219` (`quotedBody` embeds `orig.HTML` verbatim), fed raw via `internal/server/reply.go:125-126`; sent raw via `internal/server/compose.go:304` (`msg.HTML = page.Body`) and written at `internal/compose/message.go:220-221`; drafts saved identically (`handleComposeSaveDraft` path uses the same `buildMessage`).
- **What/why:** The maintainer's question — "does quoted untrusted HTML get re-sanitized before being placed in the compose form or sent?" — the answer is **no, nowhere**. The in-app render is safe (the textarea is html/template-escaped, and the user's own Sent/Drafts view re-sanitizes through `RenderBody`), but the outgoing message carries the attacker's markup verbatim under the user's identity.
- **Attack sketch:** Attacker sends HTML mail with `<img src="https://evil.example/pixel.png">` and a fake "your account" panel in the quoted body. The user replies-all from this webmail; every correspondent's mail client renders the attacker's pixels and layout inside a message the *user* appears to have authored — a tracking/phishing laundering primitive the webmail itself deliberately blocks in its own reader (RemoteAsk), defeated by round-tripping through the compose quote. Bonus: quoted `cid:` images point at parts the reply doesn't attach.
- **Fix (small):** In `quotedBody`, run `orig.HTML` through `sanitize.Policy()` (the public policy already strips `cid:`, which is right for quoting) before wrapping in `<blockquote>` — e.g. `"<blockquote>\n" + sanitize.Policy().Sanitize(orig.HTML) + "\n</blockquote>\n"`. This covers prefill *and* the unchanged-then-sent path in one place.

### P1-2 — `golang.org/x/net v0.26.0` is stale on the untrusted-HTML parse path
- **Where:** `go.mod:19`; the vulnerable package `x/net/html` is the parser under every seam here: bluemonday's tokenizer, `internal/sanitize/remote.go:70` (`html.Parse`), `internal/sanitize/render.go:62`, and `jaytaylor/html2text` (`internal/compose/reply.go:213`).
- **Why it matters:** v0.26.0 predates the v0.33.0 fix for CVE-2024-45338 / GO-2024-3333 (x/net/html improper handling of malformed/foreign-content HTML; fix also covered the earlier non-linear-parsing/stack-exhaustion DoS line). Every opened message runs attacker bytes through that parser.
- **Attack sketch:** A crafted HTML body (deeply nested/foreign-content shapes) aimed at the parser flaw — request-thread CPU or panic on the message-open hot path. The 1 MiB per-part cap bounds, but does not remove, the surface.
- **Fix:** `go get golang.org/x/net@latest` (≥ v0.33.0) and make `govulncheck` part of the release ritual. Caveat: I have no network advisory tool in this VM, so the exact fixed-version number is from knowledge, not a live advisory lookup — verify with `govulncheck ./...` (must be run by a supervisor).

### P2-1 — Frame CSP allows `data:` images the policy never emits
- **Where:** `internal/sanitize/render.go:41-52` (`img-src <origin> data:`); policy strips all `data:` URLs (`internal/sanitize/policy_test.go:103-105` pins `data:image/png` removed).
- **Why:** Harmless today (unreachable allowance), but it is a defense-in-depth inversion: the CSP is *looser* than the sanitizer, so a future policy loosening (e.g. allowing data-URI images for offline mail) would be pre-approved by the CSP with no deliberate decision. Also inconsistent with `docs/adr`-style single-source-of-truth.
- **Fix:** Drop the `data:` token (or add a one-line comment naming the reason it is kept as spare capacity).

### P2-2 — `HTMLBody template.HTML` retained on `MessageView`
- **Where:** `internal/server/message.go:139` and `:563`. No template renders it (verified: no `.HTMLBody` in `templates/`; the threat model documents it at `docs/security/threat-model.md:567`).
- **Why:** It is a pre-authorized `template.HTML` of untrusted-derived bytes sitting on a view struct — one careless `{{.HTMLBody}}` in a future template puts sanitized-but-frameless mail HTML into the outer document (outer CSP has `script-src 'self'`, so no script exec, but style/img exfil to the real origin would be possible where the frame's `default-src 'none'` blocks it).
- **Fix:** Delete the field (tests can assert on the private render cache / `SRCDoc` instead), or at minimum rename to `htmlBodyTestOnly` so any template use fails review. Already known to the threat model — report-only.

### P2-3 — External-link confirm and auto-fit are dead code under `sandbox=""`; link clicks are silently inert
- **Where:** `static/message-frame.js:11-40` — `frameDocument()` returns `null` for the opaque-origin frame, so `bindFrame` returns before `doc.addEventListener("click", confirmExternal)`; `fitFrame` likewise no-ops (app.css sizes the frame, per the comment).
- **Why:** Two sides of one fact: (1) the documented "warn before the user leaves" feature never runs — its security value is currently claimed but unrealized; (2) because the policy adds `target="_blank"` (policy.go:89) and the sandbox has no `allow-popups`/`allow-top-navigation`, **clicking an http(s) link in a message does nothing at all** — no navigation, no dialog. That is the safe outcome (no in-pane phishing navigation, since sandbox self-navigation is moot for `_blank` targets), but anyone later "fixing" the dead links by adding `allow-popups` or `allow-top-navigation` must simultaneously revive the confirm path (e.g. rewrite links in `MessageDocument` to a same-origin redirector endpoint that shows the leave warning), or the pane becomes a one-click phish.
- **Fix:** Either remove the inert confirm/fit code with an honest comment ("links are inert by design under the sandbox"), or implement the redirector-endpoint pattern now and make links work *with* the warning. Report-only; no current exposure.

### P2-4 — `requestOrigin` trusts the Host header verbatim
- **Where:** `internal/server/message.go:703` (`scheme + "://" + r.Host`).
- **Why:** A client that talks to the server directly with `Host: evil.example` gets a frame CSP naming `http://evil.example`. Impact is self-inflicted only: the frame's root-relative part URLs resolve against the *real* page origin, so the mismatched CSP blocks that requester's own inline images; it cannot widen another user's policy, and the cache key includes origin so no cross-user cache confusion (message.go:436-439). The comment already treats this as a feature (a trusted proxy can't retarget the policy host).
- **Fix:** Optional hardening: validate `r.Host` against a configured list in production, or accept as documented behavior. Report-only.

## (c) Verified safe (checked, with evidence)

1. **Policy construction is textbook:** UGCPolicy base (policy.go:52) with no `AllowUnsafe`, no `AllowIFrames`, no `<style>` element; **immutable global policies** built once (policy.go:24,32) and `Policy()` documented read-only — no mutable shared state across requests.
2. **URL filtering:** `RequireParseableURLs(true)` + `AllowRelativeURLs(false)` + scheme allowlist http/https/mailto (policy.go:81-85) — no relative-URL CSRF/tracking, no `data:`, no `javascript:`/`vbscript:` (entity/tab-obfuscated forms caught by bluemonday's URL parser; `internal/sanitize/probe_test.go:233-236` pins `jav&#x09;ascript:`).
3. **Inline CSS:** property allowlist (css.go:49-140) with `url()/image()/image-set()/var()/env()/attr()/expression()/@import/behavior:/progid:` plus backslash and control bytes refused (css.go:21-45,150-167); whitespace collapsed before the token check so `url (` and `java\tscript:` can't slip through; `position` limited to `static|relative` (css.go:169-171) so no overlay-phishing primitives. Probes pin cursor/list-style-image/mask-image/border-image-source/`u\72l` escapes all dropped (probe_test.go:241-277).
4. **Mutation-XSS corpus passes:** svg `foreignObject`, math `annotation-xml`, `<base href>`, comments, `iframe srcdoc` all stripped (probe_test.go:224-281, 305-359); the documented bluemonday gap (allowed `<img>` surviving inside a stripped `<svg>` wrapper) is closed at the render layer by `RenderBody`'s image rewrite (probe_test.go:341-357).
5. **Attribute smuggling:** no `srcset`/`ping`/`poster`/`formaction`/event handlers anywhere — only the explicit allowlist survives; `srcset` is additionally force-removed post-sanitize (remote.go:103).
6. **Sandbox escape surface:** `sandbox=""` — no `allow-scripts`, `allow-same-origin`, `allow-forms`, `allow-top-navigation`, `allow-popups`; pinned by `internal/server/message_frame_internal_test.go:12-39`. The frame is scriptless and opaque-origin, so even a policy failure cannot execute script.
7. **srcdoc double-escaping:** `SRCDoc` is a plain `string` (message.go:163-166 comment) rendered as `{{.SRCDoc}}` — exactly one html/template attribute-escaping round, decoded by the browser; the frame open tag + escaped srcdoc are pinned by test (message_frame_internal_test.go).
8. **Frame CSP:** `default-src 'none'` with the message-scope meta inserted first in head ahead of the injected stylesheet (render.go:59-64,129; frame_css_test.go:26-27); a message cannot smuggle its own `<meta>`/`<style>` — neither is in the allowlist; remote widening only under explicit RemoteAllow and only `http: https:` named (never a wildcard) (render.go:36-49, pinned by render_test.go:26-50).
9. **cid:/inline images:** cid allowed only at the URL-scheme layer of the render policy and then stripped from every non-`<img>` element (remote.go:142-153); part URLs are validated root-relative and same-origin (remote.go:165-175); unresolvable cids become the blocked placeholder; Content-IDs are CRLF-sanitized at parse (parse.go:108-119).
10. **Part/attachment serving:** section gated by `^[0-9]+(\.[0-9]+)*$` (part.go:66); inline serving restricted to non-SVG `image/*` — SVG, HTML, JS all demoted to `application/octet-stream` + `Content-Disposition attachment` (part.go:158-199); `X-Content-Type-Options: nosniff` set; filenames via `mime.FormatMediaType` (no header injection); attachment list URLs QueryEscaped (message.go:441-457).
11. **Plain-text fallback:** `<pre>{{.Body}}</pre>` auto-escaped; ticket-19's raw-HTML-as-text fallback is gone — HTML-only and malformed-HTML messages render through the sanitizer (message_internal_test.go:429-476).
12. **Envelope/list surfaces:** every untrusted field (subject, from, to, cc, snippet, filenames) renders through `{{.}}` auto-escaping or through `markText`, whose every byte is `html.EscapeString` output (matches.go:117-130). Only three `template.HTML` sites exist repo-wide — `web/render.go:92,107` (own template output only), `matches.go:117,130` (escaped output), `message.go:563` (never rendered; P2-2). No `noescape`, no bypassing named-template calls found.
13. **App-scope headers:** CSP `script-src 'self'` with no inline script anywhere in templates (base.html loads external files only), `frame-ancestors 'none'`, X-Frame-Options DENY, nosniff, no-referrer, HSTS (middleware.go:178-205).
14. **Render caches:** keyed by user/folder/uid/UIDVALIDITY/policy/origin with `SanitizeVersion` stamping (cache.go:15,110,140; message.go:436-455) — no stale-policy or cross-user/cross-origin serving; persisted L2 folded with the same guarantees.
15. **Header/metadata injection:** `sanitizeHeaderValue` strips CR/LF/NUL from BODYSTRUCTURE-derived metadata and compose header values (parse.go:90-119; headers.go:15; compose/sanitize_internal_test.go).
16. **Click-to-load:** POST + CSRF-guarded, refuses when standing policy is Never (message.go:312-339).
17. **`requestOrigin` proxy handling:** X-Forwarded-Proto honored only from configured trusted peers, scheme restricted to http/https (message.go:693-701) — see P2-4 for the Host caveat.

## (d) Open questions / unknowns

1. **bluemonday v1.0.27 advisories:** I could not verify against a live advisory feed (no network search tool in this VM). To my knowledge there are no open CVEs against recent 1.0.x and v1.0.27 appears to be the current line — but the maintainer should run `govulncheck ./...` (it will also confirm/refresh P1-2) before release.
2. **x/net exact fixed version:** CVE-2024-45338 fix version (v0.33.0) is stated from memory; confirm via `govulncheck`. If the deploy proxy pins x/net, re-check html2text's transitive pin too (it parses raw attacker HTML in the reply-plain path).
3. **Host-header validation** in production (P2-4): is the app deployed behind a proxy that fixes Host? If the app is directly reachable, consider validating Host against config.
4. **Adjacent surfaces not reviewed (out of scope, flagging for completeness):** the iMIP/calendar render path (`templates/partials/calendar.html`, `message-invite.html` — data is Go-parsed VCALENDAR, templates escape, but I did not audit the calendar field plumbing), the DAV module, and the persisted render cache's storage layer (`internal/cache/rendercache.go`) beyond keying.
5. **Other workers' uncommitted changes** (calendar CSS, mode-switch routes) were present in the working tree; this review read around them — all cited line numbers are from the current files, which for the reviewed packages matched the described HEAD state. If either worker touched `internal/sanitize`, `internal/compose`, or `internal/server/message.go`, re-verify those line numbers after their commits land.