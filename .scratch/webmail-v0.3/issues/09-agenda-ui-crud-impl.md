# 09: Implement the agenda UI and event CRUD

**Type:** task
**Blocked by:** 03, 05, 06, 07, 08
**Status:** open

**What to build:** the user-facing calendar surface per the prototype (ticket 06) and the read strategy (ticket 03).

- `/calendar` agenda view: upcoming events grouped by day over the agreed window, from the CalDAV query or the local mirror.
- Create/edit/delete event routes with `requireAuth` + CSRF, following the existing htmx patterns and the message actions' shape.
- The event form (title, when, all-day, recurrence, timezone, notes, calendar); validation and error surfacing.
- Empty state and refresh behaviour.

Drive with the `tdd` skill. `gofmt -l .` empty, `go build/vet ./...`, `go test -short ./...`.
