# 02: App-shell cache, read-only offline, offline banner

**Type:** task
**Blocked by:** 01
**Status:** resolved

Give the worker a cache policy so a visited page stays readable offline, and
tell the user when they are looking at cached data.

## Work

- Precache (versioned cache `webmail-shell-vN`): `/static/app.css`,
  `/static/htmx.min.js`, `/static/compose.js`, `/static/message-frame.js`,
  `/static/keyboard.js`, `/static/calendar-alarms.js`, `/static/pwa.js`, the
  icons, `/manifest.webmanifest`, and an offline fallback document.
- Fetch policy (per the spec):
  - `mode: navigate` → network-first, cache fallback, then the offline fallback.
  - `HX-Request: true` → stale-while-revalidate (serve cache, refresh in the
    background), network fallback.
  - same-origin `GET` under `/static/` → cache-first.
  - anything else, and every non-`GET` → network only, never cached.
- Old shell caches are deleted on activation by version prefix.
- `static/pwa.js` adds a `navigator.onLine` banner and toggles it on the
  `online`/`offline` events, so a cached page says so.
- The worker must not cache responses marked `Cache-Control: no-store` and must
  not cache a redirect to `/login` as if it were an offline page.

## Acceptance criteria

- After visiting `/mail`, going offline and reloading shows the cached page
  (not the browser error), with the offline banner visible.
- A `POST` is never served from cache and never cached.
- Bumping the cache version drops the previous shell cache on activate.
- A response with `Cache-Control: no-store` is not stored.
- The browser smoke harness covers "load online → go offline → reload shows the
  cached shell".

## Verification

- Worker logic that is unit-testable (URL/strategy selection) lives in a pure
  module the browser smoke test and a JS test can exercise; the rest is covered
  by the browser harness.
- `gofmt`/`build`/`vet`/`test`; an independent `reviewer` pass.

## Resolution

Shipped in `2e1a5c8`, `0ed639a`, `13e3b48`, `eef3b52`. Two review rounds fixed a
cross-account page-cache leak (a per-session purge) and its session-expiry gap;
the browser harness then showed that stale-while-revalidate on htmx fragments
served the previous answer for every interaction (search, calendar `Next`,
error fragments), so fragments are no longer intercepted at all (`eef3b52`, spec
decision 3, ADR-0014). Rejected alternatives, including the client data store,
are in ADR-0014.
