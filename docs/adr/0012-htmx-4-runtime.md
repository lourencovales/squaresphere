# htmx 4 runtime (upgraded from htmx 2.0.4)

The UI keeps the server-rendered Go `html/template` + htmx design of
[ADR-0006](0006-htmx-server-rendered.md); v0.4 upgrades the vendored runtime
from htmx 2.0.4 to htmx **4.0.0** and adopts 4.0's explicit-inheritance and
swap-all response semantics. The runtime is still self-hosted: `static/htmx.min.js`
ships with the binary and no CDN is referenced at runtime.

## Context

htmx 4.0.0 was released 2026-08-28. It is deliberately not tagged `latest` on
npm (2.x stays `latest`, 4.x is `next` until early 2027) so that non-versioned
CDN URLs do not force-upgrade; htmx 2 is supported indefinitely. Because this
repo pins a vendored file rather than a version range, the npm dist-tag does not
affect us.

Three 4.0 behaviour changes matter here:

- **Attribute inheritance is explicit.** Attributes no longer hoist down the DOM
  unless suffixed `:inherited`. This repo relied on hoisting in exactly one
  place, `templates/partials/filters.html` (found by htmx's upgrade checker).
- **Events are renamed to `htmx:phase:action`** and carry a `ctx` object instead
  of the old flat detail fields.
- **Error responses swap.** 4.0 swaps every response except 204/304, where 2.x
  did not swap 4xx/5xx.

## Decision

- Vendor `htmx.org@4.0.0/dist/htmx.min.js` over `static/htmx.min.js`
  (sha256 + SRI recorded in `docs/frontend.md`), preserving ADR-0006's
  self-hosted, no-build, no-npm-dependency property.
- Apply the mechanical port: `hx-disabled-elt` → `hx-disable`; event listeners
  renamed to `htmx:config:request` / `htmx:before:request` /
  `htmx:after:request` / `htmx:after:swap`, with detail read from
  `evt.detail.ctx.*`; `filters.html`'s form carries `hx-target:inherited` /
  `hx-swap:inherited`.
- **Adopt swap-all** rather than reverting with `noSwap`: render fragments
  (`renderError` as the floor, section-specific fragments where clearer) on
  htmx-reachable error paths. Browser resource fetches (`part.go`) stay
  plain text; they are never htmx requests.
- Replace the removed `htmx:xhr:progress`-driven upload bar with an
  indeterminate `htmx-indicator` on the compose form (inherited by the Send
  button with `hx-indicator:inherited`). Granular upload progress is dropped.

## Consequences

- The upgrade checker (`npx htmx.org@4.0.0 upgrade-check`) is the practical
  guard for future 4.x edits; today only intentional (`hx-disable`) and
  confirmed-false-positive (`[inheritance]` on descendants that own their own
  target/swap) findings remain.
- Error responses are now UI content, so a new error path must render a
  fragment, not `http.Error` plain text, when an htmx request can reach it.
- `hx-status` is unnecessary today: no error path needs a target different from
  its success target.

## Considered Options

- **Stay on htmx 2.x** — supported indefinitely, but forgoes the 4.0 line and
  its tooling (`hx-partial`, morph swaps, the upgrade checker). Rejected: the
  port is small and contained.
- **`htmx-2-compat` extension on 4.0** — rejected as a resting place: it keeps
  dead 2.x event names alive instead of completing the migration.
- **A client-side rewrite (datastar/SPA)** — already rejected in ADR-0006, and
  this change does not touch that reasoning.
