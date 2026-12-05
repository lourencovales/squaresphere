# Offline support is a service worker caching rendered pages

**Status:** accepted (v0.6). Scope unchanged; the v0.9 pointer below records a
new decision dependency, it does not reopen this one.

## Context

v0.5 shipped the app as a server-rendered htmx application and left two accepted
limitations (the v0.5 release notes, now [in `CHANGELOG.md`](../../CHANGELOG.md#release-v0.5)): calendar
alarms fire only while a tab is open, and there is no offline use. The reference
CalDAV server exposes `sync-collection`/`sync-token`
([`docs/research/v0.5/radicale-calendar-capabilities.md`](../research/v0.5/radicale-calendar-capabilities.md)),
which makes incremental client-side caching *possible*, but the app has no
client data layer and no second renderer.

[ADR-0012](0012-htmx-4-runtime.md) and [ADR-0006](0006-htmx-server-rendered.md)
fix the architecture: HTML is rendered on the server and swapped by htmx. A
client-side store (IndexedDB) plus an offline renderer would duplicate every
view for the offline case alone.

## Decision

Offline support is a **service worker that caches rendered responses**, not a
client data model.

1. **Scope.** Offline data is "the whole pages you have visited", shown
   read-only with an offline banner. No IndexedDB, no client renderer, no queued
   actions.
2. **Request policy.** Precached shell/static assets are **cache-first**;
   same-origin navigations are **network-first with a cache fallback** (a
   webmail must not show stale mail while online); **htmx fragment requests and
   all non-`GET` requests are not intercepted at all**.
3. **Sensitivity.** The rendered-mail cache is separate from the public shell
   cache and is **purged when the session ends** — on a `session-ended` message
   from the client (logout and sign-in are htmx POSTs the worker never sees as a
   navigation), on a navigation that was redirected, and on a `/login` response.
   A redirected or sign-in response is never cached.
4. **Background alarms are best-effort.** The page posts its pending-alarm list
   to the worker, which schedules timers and raises the notification with no tab
   open; `periodicsync` and a fresh `activate` re-request the schedule. The
   browser may suspend the worker between events, so this is not a guarantee —
   the open-tab path remains as a fallback.
5. **Delivery.** The worker is served at `/sw.js` (scope `/`) with
   `Service-Worker-Allowed: /` and `Cache-Control: no-cache`; the CSP names
   `worker-src 'self'` and `manifest-src 'self'`.

## Consequences

- Offline is useful for reading the pages you already opened, and installability
  (manifest + icons) is separate from the cache policy.
- **Stale-while-revalidate on htmx fragments was rejected.** The first build
  used it; the browser smoke harness then dropped from 16 PASS to 8 FAIL —
  search, the calendar `Next`, and the login/CSRF error fragments all showed the
  *previous* response, because a fragment is an interactive answer, not a
  document. Only whole pages are cached. The harness (`SW-REGISTERED`,
  `OFFLINE-PAGE`) is what caught this, so it is the guard against reintroducing
  it.
- The alarm schedule lives only in the worker's memory, so it does not survive a
  suspend; a reminder can be missed if the tab is closed for a long time. Push
  (a server channel) and Notification Triggers are the future options; both are
  out of scope here.
- No `sync-collection`/`sync-token` client store is needed while offline data is
  page-shaped; adding one later would be a new ADR.

## Update (v0.9)

This decision is not reopened, but it is now explicitly load-bearing for a
**deferred** plan-of-record task. `v0.6-2.1` ("queued actions and client-side
calendar sync", status `deferred` in
[`docs/blueprint.json`](../blueprint.json)) cannot be implemented while this ADR
stands: point 1 rules out IndexedDB, a client renderer, and queued actions, and
the consequences above say a client store "would be a new ADR". So `v0.6-2.1`
stays deferred **until this decision is superseded** — an implementation cannot
be a small code change against point 1, it needs its own decision record first.
Recorded in [the v0.9 release notes](../../CHANGELOG.md#release-v0.9).

## Update (2026-10-13)

The page cache is now **aged as well as purged**. Point 3's purge is driven by
the client, so a session that ends **server-side** — the idle TTL, default 12h —
with no navigation the worker can observe would leave the previous user's pages
in the cache. A service worker cannot read the HttpOnly session cookie and
cannot verify a session offline, so this **bounds the window rather than closing
it**: each stored page is stamped with when it was cached (`X-Webmail-Cached-At`)
and the offline fallback refuses one older than `PAGE_CACHE_MAX_AGE_MS` (12h,
aligned to the default idle TTL and deliberately independent of server
configuration), dropping it and serving `static/offline.html` instead. The shell
cache is public and unaffected. The decision above is not reopened; this tightens
its point 3. Recorded in the threat model, boundary 6, and ticket 10.

**Update (2026-12-05).** The threat model was deleted once its review closed;
boundary 6's text is in git history with it, and `tests/integration` plus
`internal/server/pwa_test.go` are what hold this decision now.
