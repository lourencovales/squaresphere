# 05: Calendar discovery, creation, and multiplicity (design)

**Type:** grilling
**Blocked by:** 02
**Status:** open

## Question

How does the app find and manage calendars on Radicale?

- Reuse the address book's RFC 6764 `.well-known/caldav` + principal discovery (ticket 25), and create a default calendar via Extended MKCOL when none exists — mirroring the address book (`[carddav].address_book_name`).
- Single default calendar vs **multiple calendars** with names/colours and a visibility toggle; how the agenda merges them and sorts.
- Config surface: `[caldav]` section (url, calendar name, etc.), or reuse `[carddav]`'s host.

Decide. Feeds tickets 07, 09.
