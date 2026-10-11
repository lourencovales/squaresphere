# Radicale calendar capabilities (v0.5 scoping)

Probed the reference CalDAV/CardDAV server (`dav.assilvestrar.club`, fronted by
`nginx/1.30.5` → Radicale) to decide which deferred v0.3 calendar items are
buildable. All probes were `OPTIONS` / `PROPFIND` with a `test1` credential; no
state was written.

## What the server advertises

- `OPTIONS /radicale/` → `Allow: DELETE, GET, HEAD, MKCALENDAR, MKCOL, MOVE,
  OPTIONS, POST, PROPFIND, PROPPATCH, PUT, REPORT`, and
  `DAV: 1, 2, 3, calendar-access, addressbook, extended-mkcol`.
- Principal `/radicale/<user>/` → `resourcetype: principal+collection`,
  `calendar-home-set` and `calendar-user-address-set` both point at the
  principal. Reports: `expand-property`, `principal-search-property-set`,
  `principal-property-search`.
- One calendar collection (`/radicale/<user>/calendar/`, `resourcetype:
  C:calendar`) and one address book (`/radicale/<user>/contacts/`).
- Collection reports: `sync-collection`, `calendar-multiget`, `calendar-query`,
  plus a `sync-token`, and `current-user-privilege-set` = read/all/write/
  write-properties/write-content for the owner.

## What the server does **not** advertise

- **No `access-control`** in the `DAV:` header → no RFC 3744 DAV ACL.
- **No `calendar-proxy-read-for` / calendar-proxy (RFC 6638-style delegation)** —
  the property returns `404`.
- **No `calendarserver-sharing` / calendar-proxy principal search** — no
  CalendarServer sharing extension.
- **No `schedule-inbox-URL` / `schedule-outbox-URL`** (`404`) → **no CalDAV
  server-side scheduling (RFC 6638)**; `calendar-auto-schedule` is absent too.

## Implications for the deferred items

| Deferred item | Verdict against this server |
| --- | --- |
| **Shared calendars / ACLs** | **Not buildable via DAV.** Radicale shares collections only through its server-side rights config; there is no DAV-exposed ACL or sharing API for a webmail to manage. The app can *display* whatever collections a user's rights already expose (it already lists multiple calendars), but cannot create/revoke shares. |
| **Invitations (iTIP/iMIP)** | **Buildable, but client-side (iMIP), not CalDAV scheduling.** With no schedule-outbox, invitations must be email: send `text/calendar; method=REQUEST` via the existing SMTP path, read `method=REPLY` from IMAP, and update `PARTSTAT`. Self-contained but a real effort (new MIME handling + a reply inbox). |
| **`VALARM` alarms** | **Buildable.** `VALARM` is stored in the `VEVENT`; parse it and fire browser `Notification`s. An open-tab timer is simple; reliable background delivery needs a service worker (PWA). |
| **Offline / PWA** | **Buildable.** The collection supports `sync-collection` + `sync-token`, so incremental caching is possible; the work is service-worker + client cache + sync. |

## Recommendation

- **Invitations and offline** are self-contained, server-agnostic efforts; each
  should be its own scoped effort with its own spec.
- **Alarms** are a small, useful increment (open-tab notifications) that can ride
  on the calendar work already in v0.5.
- **Sharing/ACLs**: drop from the roadmap for the reference deployment unless the
  server config changes; document it as an operator/config concern rather than a
  client feature.

Caveat: these are the reference server's capabilities. A different CalDAV server
(Davis, Baïkal with ACLs, Xandikos, or Radicale with a different rights setup)
could advertise `access-control` / schedule-outbox; the app should keep its DAV
layer capability-driven rather than assume this profile.
