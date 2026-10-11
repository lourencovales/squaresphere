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
   `chromedp` probe into the repo behind a build tag so it is runnable and
   reviewable, without adding a browser dependency to normal `go test`.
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

## Decisions

- Keep the module free of browser dependencies: the harness is a build-tagged
  test, off by default, so `go test ./...` stays hermetic.
- Keep `go 1.27` and the repo's modern-Go rules for all new Go.
- Land the series-merge fix independently of the calendar views so it can be
  released without waiting for the larger UI work.
