# 09: Implement the agenda UI and event CRUD

**Type:** task
**Blocked by:** 03, 05, 06, 07, 08
**Status:** resolved

**What to build:** the user-facing calendar surface per the prototype (ticket 06) and the read strategy (ticket 03).

- `/calendar` agenda view: upcoming events grouped by day over the agreed window, from the CalDAV query or the local mirror.
- Create/edit/delete event routes with `requireAuth` + CSRF, following the existing htmx patterns and the message actions' shape.
- The event form (title, when, all-day, recurrence, timezone, notes, calendar); validation and error surfacing.
- Empty state and refresh behaviour.

Drive with the `tdd` skill. `gofmt -l .` empty, `go build/vet ./...`, `go test -short ./...`.

## Resolution (2026-10-10)

Implemented on `6597457`, merged to `v0.3` (`71b57c6`); review P1/P2s fixed in `77fc7c3a` (merged `7561c73`). Agenda view (live `calendar-query` + expansion + day grouping + legend/empty state), event CRUD with `requireAuth` + CSRF, multi-calendar prefs (migration `0007`), and the ticket-08 parse-warning contract. Review: **OK with notes**; fixed the stale-after-save list (P1), added `repeats` validation (closes a raw-RRULE injection), preserved authored rules on edit, and made all-day fields round-trip. A live-DB run caught a test-only ordering bug. Known follow-up owned by ticket 10: real recurrence editing and the all-day toggle on a fresh form.
