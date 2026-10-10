# 07: Implement the CalDAV client and `[caldav]` config

**Type:** task
**Blocked by:** 01, 02, 05
**Status:** resolved

**What to build:** an `internal/calendar` client wrapping `go-webdav/caldav`, mirroring `internal/addressbook`:

- RFC 6764 `.well-known/caldav` discovery reusing ticket 25's method-preserving-redirect + principal-enumeration wrapper (factor the shared discovery out rather than duplicating it if practical).
- List calendars; create a default calendar via Extended MKCOL (`collection` + `cal:calendar`) when none exists, using a configurable name.
- `calendar-query` time-range REPORT for the agenda window, `GET`/`PUT`/`DELETE` for events.
- `[caldav]` config (`url`, `calendar_name`, env overrides) mirroring `[carddav]`; authenticate with the session mail password from the vault; never log credentials.
- Tests with a fake CalDAV server over httptest (discovery, create-if-missing, query, get/put/delete).

Drive with the `tdd` skill. `gofmt -l .` empty, `go build/vet ./...`, `go test -short ./...`.

## Resolution (2026-10-10)

Implemented on `24fc7fe`, merged to `v0.3` (`bd60aad`); review P2s fixed in `4f32b3a8`. New `internal/calendar` client (discovery reuse, list/create-if-missing via Extended MKCOL, `calendar-query` window, get/put/delete), `[caldav]` config, and a shared `internal/dav` package the address book now delegates to. Review: **OK with notes**; P2s fixed (dead code, `[caldav]` example, inverted-window rejection, URL-helper hoisting) and `internal/dav` now has direct tests. `go mod tidy` fixed a duplicate `rrule-go` require (review P1).
