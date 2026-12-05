# webmail-v0.6

Closed 2026-10-12: offline/PWA shipped — an installable manifest, an app-shell cache with read-only offline
reading, and background calendar alarms in the service worker.
Full ticket bodies are in git history under `.scratch/webmail-v0.6/`.

## Decisions

Dates are the phase's recorded dates; where a decision carries none of its own, the date is
the phase close recorded in `CHANGELOG.md`.

- 2026-10-12 — Offline is the app shell plus the rendered pages the user visited, served from the HTTP cache:
  no IndexedDB and no second renderer, and offline data is explicitly read-only.
- 2026-10-12 — Request policy: navigations network-first with a cache fallback, precached shell/static
  cache-first, htmx fragments not intercepted at all, and `POST` never cached or replayed.
- 2026-10-12 — The service worker is served from `/sw.js` so its scope is the whole origin, and the app-global
  CSP gains explicit `worker-src 'self'` and `manifest-src 'self'`.
- 2026-10-12 — Background alarms are best-effort: the page hands the worker its pending list and the worker
  re-syncs on activation and `periodicsync`, since Notification Triggers are not broadly available.
- 2026-10-12 — Queued actions, a client-side calendar store, server push and offline search stay out as
  non-goals, recorded in the release notes.

## Superseded

The v0.5 model in which alarms fire only while a tab is open, and the "no offline use" limitation both v0.5
release notes recorded.

## Tickets

One line per ticket, taken from its own title, `Status:` and `Type:`. Full ticket bodies, the phase's spec/map/plan and its review notes are in git history under `.scratch/webmail-v0.6/`.

### 01-manifest-and-registration

**Status:** resolved · **Type:** task — Shipped: web app manifest, service-worker registration, installability.

### 02-offline-shell-and-page-cache

**Status:** resolved · **Type:** task — Shipped: app-shell cache, read-only offline, offline banner.

### 03-background-alarms

**Status:** resolved · **Type:** task — Shipped: background calendar alarms.

### 04-verification-docs-release

**Status:** resolved · **Type:** task — Shipped: verification, ADR, docs, release.
