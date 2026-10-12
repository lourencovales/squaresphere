# 01: Web app manifest, service-worker registration, installability

**Type:** task
**Blocked by:** —
**Status:** resolved

Make the app an installable PWA on the server side: a manifest, icons, a
service worker served at the root scope, and the registration hook in the
layout. No caching behaviour yet — the worker is a passthrough in this ticket,
so the risky change (a worker intercepting every request) lands first and
separately from the cache policy.

## Work

- `static/manifest.webmanifest` — `name`, `short_name`, `start_url` (`/mail`),
  `scope` (`/`), `display` (`standalone`), `background_color`, `theme_color`,
  and 192/512 px icons plus a maskable icon.
- `static/icons/` — the icon set (PNG).
- `static/sw.js` — a minimal worker that installs, activates, and claims
  clients; no `fetch` handler yet.
- `static/pwa.js` — registers `/sw.js` on load (feature-detected, failures
  swallowed) and is inert in tests.
- Routes: `GET /sw.js`, `GET /manifest.webmanifest`, `GET /static/` already
  covers the icons. `/sw.js` and the manifest are **public** (not behind
  `requireAuth`) and are served with the right content types; `/sw.js` carries
  `Service-Worker-Allowed: /` and `Cache-Control: no-cache` so an update is
  picked up.
- `templates/base.html` — `<link rel="manifest">`, `<meta name="theme-color">`,
  the icon links, and `<script src="/static/pwa.js" defer>`.
- `internal/server/middleware.go` — add `worker-src 'self'` and
  `manifest-src 'self'` to the app-global CSP.

## Acceptance criteria

- `GET /sw.js` returns 200, `text/javascript`, `Service-Worker-Allowed: /`, and
  is reachable without a session.
- `GET /manifest.webmanifest` returns 200, `application/manifest+json`, and
  parses as JSON with the required keys and at least one 192 px and one 512 px
  icon that exists under `static/`.
- The base layout links the manifest and loads the registration script.
- The CSP contains `worker-src 'self'` and `manifest-src 'self'`.
- A browser smoke check sees `navigator.serviceWorker.controller` after load.

## Verification

- Handler tests for the two new routes (status, content type, headers, no auth).
- A manifest test that decodes the JSON and checks `start_url`/`scope`/icons.
- `gofmt`/`build`/`vet`/`test`; an independent `reviewer` pass.
