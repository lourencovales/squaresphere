# 05: Calendar discovery, creation, and multiplicity (design)

**Type:** grilling
**Blocked by:** 02
**Status:** resolved

## Question

How does the app find and manage calendars on Radicale?

- Reuse the address book's RFC 6764 `.well-known/caldav` + principal discovery (ticket 25), and create a default calendar via Extended MKCOL when none exists — mirroring the address book (`[carddav].address_book_name`).
- Single default calendar vs **multiple calendars** with names/colours and a visibility toggle; how the agenda merges them and sorts.
- Config surface: `[caldav]` section (url, calendar name, etc.), or reuse `[carddav]`'s host.

Decide. Feeds tickets 07, 09.

## Answer (2026-10-10)

**Multiple calendars per user**, with names, colours, and a visibility toggle; the agenda merges and colour-codes them.

- **Discovery** reuses ticket 25's `.well-known` + principal-enumeration wrapper: `calendar-home-set` → `Depth: 1` for collections whose `resourcetype` contains `calendar`; if none exist, create a default with Extended MKCOL using a configurable name (`[caldav].calendar_name`, default `calendar`).
- **Prefs:** colour/visibility are per-user. Either a small Postgres table (migrations may break) or a deterministic palette by calendar index — ticket 07/09 decides; prefer persisted prefs if the UI exposes per-calendar colours.
- **Config:** `[caldav]` mirrors `[carddav]` (`url`, `calendar_name`, env overrides).
