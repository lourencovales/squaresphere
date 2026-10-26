# Webmail v0.6 release notes

Sixth tagged release: **installable PWA, read-only offline, and background
calendar reminders** — plus the two invitation hardening items from v0.5
(ticket 09). No schema change and no new configuration key.

Deployment is documented in [`docs/deployment.md`](deployment.md); the plan of
record is [`docs/BLUEPRINT.md`](BLUEPRINT.md). The v0.5 baseline is
[`docs/release-notes-v0.5.md`](release-notes-v0.5.md). The offline decision is
[ADR-0014](adr/0014-offline-service-worker.md).

## What shipped

### Installable PWA

- A web app manifest (`/manifest.webmanifest`) with 192 px, 512 px, and a
  maskable icon, and a service worker served at `/sw.js` (scope `/`,
  `Service-Worker-Allowed: /`, `Cache-Control: no-cache`). Both routes are public
  — the browser fetches them before sign-in.
- The app-global CSP names `worker-src 'self'` and `manifest-src 'self'`.

### Read-only offline

- The worker precaches a versioned shell (styles, scripts, icons, the manifest,
  and an offline fallback document). Same-origin **navigations are
  network-first** and fall back to the cached page; **static assets are
  cache-first**. **htmx fragments and all mutations are never intercepted**, so
  an online interaction is never answered from a cache.
- An offline banner says when a page is served from the cache.
- The rendered-page cache is **purged when the session ends** (logout, a
  redirected navigation, or a `/login` response), so a second user on the same
  browser profile cannot be served the first user's mail.

### Background calendar reminders

- The calendar page hands its pending `VALARM` list to the worker, which
  schedules it and raises the notification **with no tab open**; `periodicsync`
  and a worker restart re-request the schedule, and clicking a reminder focuses
  the app (or opens `/calendar`). The open-tab timer path remains as the fallback
  when no worker controls the page.

### Invitation hardening (v0.5 ticket 09)

- An equal-`SEQUENCE` invitation revision now breaks the tie on `DTSTAMP`
  (RFC 5546 §2.1.5), applied **per attendee** on the organizer's REPLY path and
  on the CANCEL/REQUEST gates, so a delayed first reply from one attendee is not
  dropped because another attendee replied later. A stale `REQUEST` is ignored
  (and no REPLY is sent).

### Browser smoke harness

- `tools/browser-smoke/cmd/smoke` gains `SW-REGISTERED` and `OFFLINE-PAGE`; the
  run is **18 PASS / 1 SKIP** (the skip is the known opaque-origin frame case).
  The harness is what caught the fragment-staleness bug above, so it is now the
  guard against reintroducing it.

## Health and verification

- `gofmt -l .` clean; `go build ./...`, `go vet ./...`, `go test ./...` (unit +
  `tests/integration`) green.
- Browser harness: 18 PASS / 1 SKIP; `cmd/diag` all PASS.
- Each ticket was independently reviewed; the blocking findings raised (a
  cross-account page-cache leak, an SWR fragment staleness regression, a
  constant notification tag, and the per-attendee reply ledger) were fixed and
  re-verified.

## Known limitations

- **Offline is read-only and page-shaped.** You can read the pages you have
  opened; you cannot search, act, or queue a mutation offline. Calendar
  data is not kept fresh by `sync-collection`/`sync-token` — offline data is
  whatever was rendered.
- **Background reminders are best-effort.** The worker can be suspended between
  events, so a reminder can be missed if no tab is open for a long time. There is
  no push channel and no Notification Triggers.
- **A whole-event calendar edit resets the per-attendee reply ledger**
  (the edit rebuilds the `ATTENDEE` lines), so a later out-of-order reply is then
  applied rather than rejected — a benign last-applied-wins, never a
  wrong-direction drop. **Closed in v0.9** (the ledger now survives every
  rebuild) — see [`docs/release-notes-v0.9.md`](release-notes-v0.9.md).
- Unchanged from v0.5: invitations are unsigned (no S/MIME); calendar `CANCEL`
  is remove-only; no hour grid/drag-resize; no calendar sharing/ACLs.

## Upgrade notes

### Migrations

None. v0.6 has no schema change.

### Configuration

None. v0.6 adds no configuration key.

### Rollback

Reverting the release commits restores v0.5 behaviour. A browser that has the
worker registered keeps serving cached pages until the registration is removed
or the cache expires; unregistering the worker (or clearing site data) reverts
fully. There is no data migration to reverse.
