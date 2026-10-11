# htmx 4.0 upgrade: impact on this repo

Primary-source research for the v0.4 effort. Sources are the htmx 4
documentation at `four.htmx.org` (the 4.x site) plus the vendored htmx 2.0.4
bundle already in the tree. Every claim below is checked against those, not
against secondary write-ups.

## Headline

**htmx 4.0.0 was released 2026-08-28**, about six weeks before this brief
(2026-10-11). It is deliberately *not* tagged `latest` on npm: the 2.x line
stays `latest` and 4.x is `next` "until some point in early 2027" so that
non-versioned CDN URLs do not force-upgrade. The website documents 4.0. htmx 2
"will continue to be supported indefinitely".
(Sources: <https://four.htmx.org/announcements/2026-08-28-htmx-4.0.0-is-released>,
<https://four.htmx.org/docs/whats-new-in-htmx-4>.)

**This repo's htmx surface is small and core-only**, so the upgrade is a
contained change rather than a rewrite. The one genuinely open engineering
problem is upload progress (an XHR-only feature removed by the fetch port).

## Correction log

- **2026-10-11 (post-ticket-02):** the headline claim below that the repo does
  not rely on attribute hoisting was **wrong**. The htmx 4 upgrade checker found
  one real case: `templates/partials/filters.html` — the `.filters-form`
  declares `hx-target="#filters" hx-swap="outerHTML"` and its descendant submit
  buttons (`hx-post="/filters/build"` ×2, `hx-post="/filters/check"`) carried no
  own target/swap, relying on 2.x implicit inheritance. Fixed in ticket 02 by
  adding `:inherited` to the form's `hx-target`/`hx-swap`. The remaining
  checker `[inheritance]` findings are false positives (each flagged descendant
  carries its own `hx-target`/`hx-swap`). The inheritance section below is
  corrected inline; the rest of this brief is the research-time record.

## What this repo actually uses

Audited across `templates/`, `static/compose.js`, `static/keyboard.js`,
`static/message-frame.js`, and `internal/` (excluding the vendored bundle):

**Attributes** (templates only):

| Attribute | Count | htmx 4 status |
| --- | --- | --- |
| `hx-swap` | 44 | unchanged (new aliases/morph styles added, old names kept) |
| `hx-target` | 43 | unchanged |
| `hx-get` | 25 | unchanged |
| `hx-post` | 22 | unchanged |
| `hx-trigger` | 5 | `load` unchanged; `queue` modifier removed (not used here) |
| `hx-swap-oob` | 3 | unchanged (ordering changed, see below) |
| `hx-disabled-elt` | 2 | **renamed → `hx-disable`** |
| `hx-indicator` | 1 | unchanged |
| `hx-confirm` | 1 | unchanged |

Not used at all (so the corresponding 4.0 changes are no-ops here):
`hx-boost`, `hx-history*`, `hx-ext`, `hx-on`, `hx-vals`/`hx-vars`,
`hx-headers`, `hx-include`, `hx-params`, `hx-prompt`, `hx-select`/`hx-select-oob`,
`hx-sync`, `hx-preserve`, `hx-encoding`, `hx-validate`, `hx-request`,
`hx-inherit`/`hx-disinherit`, `hx-disable` (suppression role), `hx-push-url`,
`hx-replace-url`, `hx-history-elt`. `templates/base.html` carries **zero** htmx
attributes — there is no hoisted `hx-headers`/`hx-boost` ancestor.

**JS event listeners** (app scripts, not the bundle):

- `static/compose.js`: `htmx:xhr:progress`, `htmx:configRequest`,
  `htmx:beforeRequest`, `htmx:afterRequest` (×2).
- `static/message-frame.js`: `htmx:afterSwap`.
- `static/keyboard.js`: none (it synthesises clicks on htmx controls and fires
  a `webmail:shortcut` CustomEvent).

**Server side**:

- Reads `HX-Request` (`internal/web/render.go`) to choose fragment vs full page.
- Sets `HX-Redirect` (`internal/server/login.go`, two places).
- Emits OOB swaps from `templates/partials/realtime.html`.
- No `HX-Trigger`/`HX-Trigger-After-*` response headers.

**Extensions / config / CSP**: no htmx extensions are vendored; there is no
`<meta name="htmx-config">`; the app CSP is
`script-src 'self'` (no `unsafe-eval`, no `unsafe-inline`) in
`internal/server/middleware.go`.

## The three headline 4.0 behavior changes, applied here

### 1. Attribute inheritance is explicit (`:inherited`)

In htmx 2 attributes hoist down the tree implicitly; in 4.0 they do not unless
suffixed `:inherited` (`:append` to merge). This is the upgrade item htmx calls
the largest. The repo relies on hoisting in exactly one place —
`templates/partials/filters.html`, where `.filters-form` declares the
target/swap and its descendant submit buttons do not (fixed in ticket 02 with
`:inherited`); everywhere else each `hx-get`/`hx-post` carries its own
`hx-target`/`hx-swap`. Keep `htmx.config.implicitInheritance = false` (the
default) and do not add a config override.
(<https://four.htmx.org/docs/whats-new-in-htmx-4>.)

### 2. Events are renamed to `htmx:phase:action`

4.0 standardises event names; the old camelCase names are gone (unless the
`htmx-2-compat` extension is loaded). The 2.x→4.x renames that touch this repo:

| htmx 2 (used here) | htmx 4 | File |
| --- | --- | --- |
| `htmx:configRequest` | `htmx:config:request` | `compose.js` |
| `htmx:beforeRequest` | `htmx:before:request` | `compose.js` |
| `htmx:afterRequest` | `htmx:after:request` | `compose.js` (×2) |
| `htmx:afterSwap` | `htmx:after:swap` | `message-frame.js` |
| `htmx:xhr:progress` | **removed** (fetch port) | `compose.js` |

The event detail shape also changed. 4.0 gives every event a `ctx` object:

- request URL is `evt.detail.ctx.request.action` (2.x: `detail.pathInfo.requestPath`)
- headers are `evt.detail.ctx.request.headers` (2.x: `detail.headers`)
- response status is `evt.detail.ctx.response.status` (2.x: `detail.successful`)

The three HTTP error events collapse into `htmx:response:error` (`ctx.response.status`,
`ctx.text`) and `htmx:error`. `htmx:validation:*` and all `htmx:xhr:*` events
are removed.
(Sources: <https://four.htmx.org/reference/events>,
<https://four.htmx.org/reference/events/htmx-before-request>,
<https://four.htmx.org/reference/events/htmx-after-request>,
<https://four.htmx.org/reference/events/htmx-config-request>.)

### 3. History no longer uses `localStorage`

4.0 re-fetches the URL and swaps it into `<body>` (or `[hx-history-elt]`).
**This repo uses no history attributes**, so this is a no-op. The
`hx-history-cache` extension can restore 2.x behavior if ever wanted.
(<https://four.htmx.org/docs/whats-new-in-htmx-4>.)

## Other 4.0 changes that matter, ranked

1. **Error responses now swap.** 4.0 swaps every response except 204/304; 2.x
   did not swap 4xx/5xx. Revert globally with
   `htmx.config.noSwap = [204, 304, '4xx', '5xx']`, or adopt `hx-status:NNN="..."`.
   *This repo has a latent behavior here* (see Findings below).
2. **`hx-disable` / `hx-disabled-elt` swap roles.** 2.x `hx-disable` meant
   "skip processing"; 4.0 that is `hx-ignore`, and `hx-disable` now disables
   elements during a request (what `hx-disabled-elt` did). The repo uses only
   `hx-disabled-elt`, so it must be renamed to `hx-disable`; there is no
   suppression-role `hx-disable` to rename to `hx-ignore`. htmx ships an
   upgrade checker that flags exactly this.
3. **OOB swaps happen after the main swap** (2.x: before), in document order.
   The realtime response's main content is the re-armed `#realtime` poller and
   its OOB targets are `#folder-list`/`#message-list` — independent, so no
   ordering dependency. Low risk to verify.
4. **Default 60 s timeout** (2.x: none) and **settle delay 1 ms** (2.x: 20 ms).
   The realtime long poll is 25 s (`internal/server/realtime.go`), under the
   new timeout. The settle-delay change can subtly alter CSS transition timing;
   check `static/app.css`.
5. **`fetch()` replaces `XMLHttpRequest`.** Transparent for attributes, but it
   is what removes `htmx:xhr:*` (item 2 above).
6. **`hx-ext` removed** — extensions are loaded by script tag. Not used here.
7. **Config renames** (`defaultSwapStyle→defaultSwap`, `historyEnabled→history`,
   `includeIndicatorStyles→includeIndicatorCSS`, `timeout→defaultTimeout`) and
   removals (`allowEval`, `allowScriptTags`, `selfRequestsOnly`, …). The repo
   sets none of them.
8. **CSP improves.** Indicator CSS now uses constructable stylesheets instead
   of injected `<style>`; `hx-on`/`js:`/trigger-filters (the only `eval` users)
   are not used, so `script-src 'self'` continues to work and no `unsafe-eval`
   is needed. The `hx-csp` extension exists if that changes.
   (<https://four.htmx.org/docs/whats-new-in-htmx-4#csp--inline-styles>.)
9. **htmx ships an official upgrade agent skill and `npx` checker:**
   `npx htmx.org@4.0.0 upgrade-check -- ./templates` plus
   `dist/skills/htmx-upgrade-from-htmx2.md`.
   (<https://four.htmx.org/announcements/2026-08-28-htmx-4.0.0-is-released>.)

## Findings specific to this repo

- **Upload progress is the one real gap.** `compose.js` listens for
  `htmx:xhr:progress` to drive `<progress id="upload-progress">` for compose
  attachments. That event is removed by the fetch port, and 4.0's event list has
  no drop-in progress event (fetch has no upload-progress event in browsers
  either). Options: (a) drop granular progress and rely on `hx-indicator`;
  (b) drive progress with the `hx-config` `timeout`/`hx:pending` UX; (c) issue
  the attachment upload with a small direct `XMLHttpRequest`/`fetch` shim in
  `compose.js` rather than through htmx. This needs a small design decision, not
  a mechanical rename.
- **Error-swap semantics are a latent bug being changed.** Login failures render
  the login fragment with a 4xx status via `loginError` →
  `Renderer.RenderStatus` (`internal/server/login.go`). Under **htmx 2.0.4's
  default `responseHandling`** (`[45]..` ⇒ `swap:false`), that fragment is
  *not swapped* — the htmx login form's error would be discarded. Under htmx 4's
  swap-all it *would* swap, i.e. 4.0 likely **fixes** the login-error path. But
  the plain-text `http.Error(..., 403/500)` paths (CSRF failures, internal
  errors) would now be swapped as text into the target, which would corrupt the
  pane. The clean resolution is to adopt swap-all, render the existing
  `templates/partials/error.html` fragment for those errors, and use `hx-status`
  where a specific code needs different targeting — rather than blanket-reverting
  with `noSwap`. Confirm intent before implementing.
- **`hx-disabled-elt="find button"` / `"this"`** are both valid `hx-disable`
  values in 4.0 (`find`/`this`/`closest`/commas; `:merge` also available).
  Mechanical rename.
- **Tests assert attribute strings**, so they move with the templates:
  `internal/server/compose_internal_test.go` asserts `hx-disabled-elt` (must
  change); the realtime/messages/search/actions tests assert only attributes
  whose names are unchanged. No test asserts on htmx event names (the JS is not
  under test), so the event renames are covered only by a manual/smoke check
  unless a small JS harness is added.
- **Docs carry the version:** `docs/frontend.md` says "htmx 2.0.4";
  `docs/adr/0006-htmx-server-rendered.md` describes the htmx decision without a
  version. Both need a touch-up, and the `docs/frontend.md` datastar rationale
  ("stable 2.x line") should be reconsidered or annotated.

## Recommended shape

A mechanical upgrade, not a feature migration:

1. Vendor `htmx.org@4.0.0/dist/htmx.min.js` over `static/htmx.min.js`
   (keep the offline/no-CDN property of ADR-0006).
2. Rename `hx-disabled-elt` → `hx-disable` (compose template + its test).
3. Rename the five htmx event listeners and rewire their `detail` reads to
   `ctx` (`compose.js`, `message-frame.js`).
4. Decide and implement the error-response strategy (recommend: swap-all +
   render `error.html` fragments + `hx-status` where needed), and the upload
   progress strategy.
5. Update docs (`frontend.md`, CHANGELOG, an ADR note recording htmx 4).
6. Run `npx htmx.org@4.0.0 upgrade-check` as a guard, plus the existing
   `go build/vet/test` gate and the manual smoke items (message frames, compose
   upload, realtime OOB, login error). No new npm dependency enters the build.

**Timing risk:** 4.x is npm `next`, not `latest`, until early 2027. That does
not block a vendored upgrade (the repo pins a file, not a range), but it does
mean fewer battle-tested third-party reports. The change is small enough that
this is acceptable; the fallback is the `htmx-2-compat` extension, which is
*not* recommended as a resting place (it keeps dead 2.x event names).

## Sources

- <https://four.htmx.org/docs> — tutorial, behaviour reference
- <https://four.htmx.org/docs/whats-new-in-htmx-4> — breaking changes, renames, removals
- <https://four.htmx.org/reference/events> — event list
- <https://four.htmx.org/reference/events/htmx-before-request> · `htmx-after-request` · `htmx-config-request` · `htmx-response-error` — `ctx` detail shape
- <https://four.htmx.org/reference/attributes/hx-disable> — selector values
- <https://four.htmx.org/extensions/htmx-2-compat> — compatibility fallback
- <https://four.htmx.org/announcements/2026-08-28-htmx-4.0.0-is-released> — release date, npm `next`, upgrade tooling
- Repo-local: `static/htmx.min.js` (version + `responseHandling` defaults), `templates/`, `static/*.js`, `internal/web/render.go`, `internal/server/login.go`, `internal/server/compose.go`.
