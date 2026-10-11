# webmail v0.5 — calendar depth + browser smoke harness

**Status:** open
**Plan of record:** `docs/blueprint.json` (phases are added as work is scoped)

## Why

v0.3 shipped an agenda-only calendar with four accepted limitations
(`docs/release-notes-v0.3.md`), and the v0.3→v0.4 browser smoke checks were
run by a throwaway probe outside the repo. This effort closes the calendar
limitations that are UI-shaped and gives the browser smoke checks a home in
the repo so they can gate future UI work.

## Agreed sequencing

1. **Series edits preserve authored fields** — a small, well-defined model bug:
   a whole-series edit rebuilds the master from the form model and drops
   `EXDATE`/`RDATE`/`STATUS` and `ORGANIZER`. Fix by merging the form's changes
   onto the parsed master. No browser harness needed. (ticket `01`)
2. **Productize the browser smoke harness** — promote the external
   `chromedp` probe into the repo as a nested Go module (`tools/browser-smoke/`)
   so it is versioned and reviewable, without adding a browser dependency to the
   main module or to `go test ./...`. (ticket `02`)
3. **Month/week/day views** — the grid, timezone/DST placement, day-cell
   interaction, keyboard/focus. Built against the harness.
4. **Then, separately scoped** after a Radicale capability check: invitations
   (iTIP/iMIP RSVP), shared calendars/ACLs, `VALARM` alarms, offline/PWA.

## Deferred-item triage (from the v0.3 limitations)

| Item | Difficulty lives in | Browser harness |
| --- | --- | --- |
| Series edits preserve authored fields | Go model | low — fix alone |
| Month/week/day views | UI/layout/JS | high |
| "This and future" | model (Liberation: Radicale has no `THISANDFUTURE`) | medium |
| Invitations (iTIP/iMIP) | protocol/data | low |
| Shared calendars / ACLs | CalDAV/DAV protocol | low |
| `VALARM` alarms | browser-native | essential |
| Offline / PWA | browser-native | essential |

Capability check for the CalDAV server done: [`docs/research/v0.5/radicale-calendar-capabilities.md`](../../docs/research/v0.5/radicale-calendar-capabilities.md).
Reference Radicale advertises no `access-control`, no calendar-proxy, no
`calendarserver-sharing`, and no `schedule-outbox` — so **sharing/ACLs is not
buildable via DAV** here, **invitations must be client-side iMIP** (email, not
CalDAV scheduling), and **alarms/offline are client-side** (offline can use
`sync-collection`).

## Decisions

- Keep the main module free of browser dependencies: the harness lives in the
  nested module `tools/browser-smoke/`, which the parent build walk excludes, so
  `go test ./...` stays hermetic and `chromedp` never enters the root `go.mod`.
- Keep `go 1.27` and the repo's modern-Go rules for all new Go.
- Land the series-merge fix independently of the calendar views so it can be
  released without waiting for the larger UI work.
