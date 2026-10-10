# 02: Radicale calendar semantics

**Type:** research
**Blocked by:** none
**Status:** open

## Question

How does the deployment's Radicale behave for calendars, so the client can target it correctly?

- Creating a calendar collection: does the Extended MKCOL (RFC 5689) used for the address book work with `resourcetype` `collection` + `cal:calendar`? What `supported-calendar-component-set` / displayname does it need?
- `calendar-query` / `calendar-multiget` REPORT support: does Radicale honour time-range filters on `VEVENT` (so an agenda window is a server-side query), or must we fetch and filter?
- Recurring events (given `test1` has a calendar once one exists): does Radicale store and return `RRULE`/`EXDATE`/`RECURRENCE-ID` verbatim, and does it support `THISANDFUTURE`?
- Any auth/`/.well-known/caldav` differences from CardDAV (we already handle the latter).

Answer with primary sources (Radicale docs/source) and note anything only verifiable live. Feeds tickets 05 and 07.
