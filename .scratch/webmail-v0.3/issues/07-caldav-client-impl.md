# 07: Implement the CalDAV client and `[caldav]` config

**Type:** task
**Blocked by:** 01, 02, 05
**Status:** open

**What to build:** an `internal/calendar` client wrapping `go-webdav/caldav`, mirroring `internal/addressbook`:

- RFC 6764 `.well-known/caldav` discovery reusing ticket 25's method-preserving-redirect + principal-enumeration wrapper (factor the shared discovery out rather than duplicating it if practical).
- List calendars; create a default calendar via Extended MKCOL (`collection` + `cal:calendar`) when none exists, using a configurable name.
- `calendar-query` time-range REPORT for the agenda window, `GET`/`PUT`/`DELETE` for events.
- `[caldav]` config (`url`, `calendar_name`, env overrides) mirroring `[carddav]`; authenticate with the session mail password from the vault; never log credentials.
- Tests with a fake CalDAV server over httptest (discovery, create-if-missing, query, get/put/delete).

Drive with the `tdd` skill. `gofmt -l .` empty, `go build/vet ./...`, `go test -short ./...`.
