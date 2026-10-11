# 01: htmx 4.0 upgrade — impact, breaking changes, and effort

**Type:** research
**Blocked by:** none
**Status:** resolved

## Question

What does upgrading the vendored frontend runtime from htmx 2.0.4 to htmx 4.0.0
cost this repo, and what decisions does it force?

Specifically, against primary sources (`four.htmx.org` for 4.x, the vendored
`static/htmx.min.js` for 2.0.4):

- What are the breaking changes from 2.x to 4.x, and which of them does this
  repo actually touch? Inventory its htmx attributes, JS event listeners,
  request/response headers, config, extensions, and CSP interaction.
- For each touched item: is it a mechanical rename, a behaviour change, or a
  missing capability that needs a design decision?
- What are the open engineering items (things with no drop-in 4.0 equivalent)?
- Is 4.0 production-ready enough to vendor, given it is not npm `latest`?

Feeds the v0.4 implementation tickets. Brief:
`docs/research/v0.4/htmx-4-upgrade.md`.

## Answer (2026-10-11)

htmx 4.0.0 was released **2026-08-28**; it is npm `next` (not `latest`) until
early 2027, which does not affect a vendored pinned file. This repo's htmx
surface is **core-only and small**, so the upgrade is contained.

**No-ops here** (the three headline 4.0 changes two of them miss us entirely):
explicit attribute inheritance (repo does no hoisting; `base.html` has no htmx
attributes), history/`localStorage` removal (no history attributes used),
`fetch()` internals, config renames/removals, `hx-ext`, `hx-delete`,
`hx-trigger` `queue`/quoting, and `hx-swap` scroll/morph styles.

**Mechanical changes:**

- `hx-disabled-elt` → `hx-disable` (2 uses in `templates/partials/compose.html`;
  values `find button` / `this` remain valid). No suppression-role `hx-disable`
  exists to rename to `hx-ignore`.
- Event renames + detail rewire (`htmx:phase:action`, `evt.detail.ctx.*`):
  `htmx:configRequest → htmx:config:request` (header read moves to
  `ctx.request.headers`), `htmx:beforeRequest → htmx:before:request` (URL at
  `ctx.request.action`), `htmx:afterRequest → htmx:after:request` (×2; URL at
  `ctx.request.action`, success from `ctx.response.status`), and
  `htmx:afterSwap → htmx:after:swap`. Files: `static/compose.js`,
  `static/message-frame.js`. `static/keyboard.js` is unaffected.
- Rename in `internal/server/compose_internal_test.go` (asserts
  `hx-disabled-elt`); other HTML assertions use unchanged names.

**Open engineering items (need a decision, not a rename):**

1. **Upload progress.** `compose.js` drives `<progress id="upload-progress">`
   from `htmx:xhr:progress`, which the fetch port **removes**. 4.0 exposes no
   drop-in progress event. Decide: drop granular progress, or drive the
   attachment upload outside htmx (direct XHR/fetch), or an `hx-pending`-style
   UX.
2. **Error responses now swap** (4.0 swaps everything except 204/304). The repo's
   login errors render the login fragment with a 4xx status, which htmx 2.0.4's
   default `responseHandling` would *not* swap — so 4.0 likely **fixes** the
   login-error path, but plain-text `http.Error(403/500)` paths (CSRF,
   internal error) would now be swapped as text. Recommend adopting 4.0 swap-all
   and rendering `templates/partials/error.html` fragments, using `hx-status`
   per code, rather than blanket `noSwap`. Confirm intent.

**Low-risk verifications:** OOB now runs after the main swap (realtime's OOB
targets are independent of the `#realtime` main swap); `defaultSettleDelay`
20 ms→1 ms may touch CSS transitions; `defaultTimeout` 60 s still exceeds the
25 s long poll; `script-src 'self'` CSP keeps working (no `eval` features used,
indicator CSS now uses constructable stylesheets).

**Tooling available:** `npx htmx.org@4.0.0 upgrade-check -- ./templates` and the
official `htmx-upgrade-from-htmx2` agent skill. `htmx-2-compat` exists as a
fallback but is not recommended as a resting place.

**Recommendation:** a mechanical upgrade (vendor 4.0.0, rename the attribute and
events, decide the two open items, update docs/tests, run the checker + the
`go build/vet/test` gate and the manual smoke checks) sized at roughly
2–4 focused tickets.
