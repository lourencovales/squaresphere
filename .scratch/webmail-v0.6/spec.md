# webmail v0.6 — offline / PWA

**Status:** open
**Plan of record:** `docs/blueprint.json` (a `v0.6-*` phase is added when the
work is scoped)

## Why

v0.5 closed the calendar and invitation work but left two accepted limitations
(`docs/release-notes-v0.5.md`): **calendar alarms fire only while a tab is
open**, and there is **no offline use**. This effort makes the app installable
and useful on a flaky or absent network, and moves alarms to the service worker.

## Decisions (agreed with the operator)

1. **Offline is "app shell + read-only data" served from the HTTP cache.** The
   service worker precaches the shell and static assets and caches the rendered
   pages the user has visited, then serves them when offline. **No IndexedDB and
   no second renderer** — the app is server-rendered with htmx, and a parallel
   client data model would duplicate the view layer for little gain in v0.6.
   Offline data is therefore "the pages you have opened", shown with an offline
   banner, and it is explicitly **read-only**.
2. **Background alarms are best-effort at the service-worker level.** The page
   hands the worker its pending-alarm list; the worker schedules and shows the
   notifications while it is alive and re-syncs on activation and on
   `periodicsync`. Notification Triggers are not broadly available, so this is
   documented as best-effort rather than a guarantee.
3. **Request policy:** navigations are **network-first with a cache fallback**
   (a webmail must not show stale mail while online); precached shell/static
   assets are **cache-first**; **htmx fragments are not intercepted at all**.
   A fragment is an interactive response — a search, a calendar `Next`, a
   validation error — and serving one from a cache shows the previous result for
   every click; the browser smoke harness caught exactly that on the first
   build, so only whole pages are cached. **Mutations (`POST`) are never cached
   or replayed.**
4. **The service worker is served from `/sw.js`** so its scope is the whole
   origin, and the app-global CSP gains explicit `worker-src 'self'` and
   `manifest-src 'self'` (both currently fall back to `default-src 'self'`, so
   this is belt-and-braces).

## Non-goals

Queued actions / Background Sync of compose or flags; a client-side calendar
renderer kept fresh by `sync-collection`/`sync-token`; push (a server-push
channel); offline search. These stay deferred and are recorded in the v0.6
release notes.

## Tickets

| Ticket | Slice |
| --- | --- |
| `01` | Web app manifest, service-worker registration, installability |
| `02` | App-shell precache + read-only offline page cache + offline banner |
| `03` | Background calendar alarms via the service worker |
| `04` | Verification (browser-smoke offline checks), ADR, docs, release |
