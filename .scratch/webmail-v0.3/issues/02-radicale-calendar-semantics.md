# 02: Radicale calendar semantics

**Type:** research
**Blocked by:** none
**Status:** resolved

## Question

How does the deployment's Radicale behave for calendars, so the client can target it correctly?

- Creating a calendar collection: does the Extended MKCOL (RFC 5689) used for the address book work with `resourcetype` `collection` + `cal:calendar`? What `supported-calendar-component-set` / displayname does it need?
- `calendar-query` / `calendar-multiget` REPORT support: does Radicale honour time-range filters on `VEVENT` (so an agenda window is a server-side query), or must we fetch and filter?
- Recurring events (given `test1` has a calendar once one exists): does Radicale store and return `RRULE`/`EXDATE`/`RECURRENCE-ID` verbatim, and does it support `THISANDFUTURE`?
- Any auth/`/.well-known/caldav` differences from CardDAV (we already handle the latter).

Answer with primary sources (Radicale docs/source) and note anything only verifiable live. Feeds tickets 05 and 07.

## Answer (2026-10-10)

Radicale supports **Extended MKCOL** (RFC 5689) with `resourcetype` `collection`+`cal:calendar` — identical to the address-book flow — and also `MKCALENDAR`. It accepts `supported-calendar-component-set`/`displayname` but **does not enforce** the component set (send only `VEVENT`). Its `calendar-query`/`calendar-multiget` REPORTs **honour `time-range` filters server-side, including recurrence expansion**. Caveats: items are **re-serialised via `vobject`, not stored byte-verbatim**, and `RECURRENCE-ID;RANGE=THISANDFUTURE` is **not implemented**. `.well-known/{caldav,carddav}` 301 to the server root. Brief: `docs/research/v0.3/radicale-calendar.md`.
