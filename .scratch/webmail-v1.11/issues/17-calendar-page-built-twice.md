# 17: One calendar save or delete renders the whole agenda twice

**Status:** resolved
**Type:** task
**Lane:** B — audit lane 2 (server-auth) finding 7.
The whole-repo audit's report is not carried on `main`; the finding is restated
under **Brief**.
**Report finding:** 17 (should fix)
**Blocked by:** (none)

## Brief

`handleCalendarSave` builds a full page before validating
(`internal/server/calendar.go:620-624`) and again after the write (`:669`);
`handleCalendarDelete` does the same (`:850`, `:978`). `calendarPage` loads every
calendar, every visible calendar's events over the view window (a CalDAV
time-range query or multiget), the user's preferences and identities, then
expands recurrences. A successful write therefore pays two full window loads, and
a rejected write pays one that existed only to render a validation message.

## The `calendar.go` boundary with ticket 15

`17` and `15` both list `internal/server/calendar.go`, and they are in different
lanes, so the split is written down in both tickets:

- **`17` owns the handlers** — `handleCalendarSave` and `handleCalendarDelete` —
  and the render calls they make.
- **`15` may touch `mergeCalendarPref` and nothing else** in that file.
- **`renderCalendar` (`internal/server/calendar.go:1704-1712`) is in neither
  ticket's bounds.** It is the shared render helper the handlers already call, so
  `17`'s fix changes which page is built and where — not the helper — and `15`
  has no reason to open it. The reason this is written down rather than assumed:
  the helper starts two lines below `mergeCalendarPref`'s closing brace (`:1702`),
  so it sits inside git's three lines of hunk context. A ticket that reformatted
  or edited it would put both diffs on the same context lines and invite a
  conflict over a function neither ticket has to change. If either ticket finds
  it genuinely must edit `renderCalendar`, that is a stop-and-escalate, not an
  edit.
- `calendar_internal_test.go` is `17`'s; `15`'s reproduction lives in a new
  `internal/server/calendar_prefs_internal_test.go`.

Neither ticket renames, moves or reformats `calendar.go`, so the two diffs do
not overlap.

## Reproduce first

`TestCalendarSaveBuildsOnePage` in
`internal/server/calendar_internal_test.go`: a fake DAV client counts
event-window loads while a save is handled; the succeeded case and the rejected
case each assert the count. At HEAD the succeeded case is two and the rejected
case is one.

## Acceptance

- The up-front `buildPage` is replaced by the inputs validation actually needs —
  the chosen calendars, which needs the calendar list only — and `buildPage` is
  called on the paths that render. A rejected save pays no event window load; a
  successful one pays exactly one.
- Both handlers are changed together; the reproduction test covers save and
  delete, succeeded and rejected.
- Rendered output is unchanged for every branch: the success path, the
  validation-error path and the delete-confirmation path render the same markup
  as at HEAD, asserted by comparing rendered bytes in a test rather than by eye.
- No change to the CalDAV calls themselves: the same query window, the same
  multiget, the same recurrence expansion. The ticket removes a duplicate load,
  not a load.
- One `info`-level line per write decision stays exactly as it is; no new debug
  logging is added for the removed load.
- `go test ./internal/server/` green.

## Files likely touched

`internal/server/calendar.go` (the two handlers and the `buildPage` calls they
make; **not** `renderCalendar`), `internal/server/calendar_internal_test.go`.

## Resolution

**Merged:** `1b96eab` (`merge v1.11-lane-b`); reproduction `cff7dcb`, fix
`8a5890e`.

**Pinning test:** `TestCalendarWriteBuildsOnePage`
(`internal/server/calendar_internal_test.go`) — four sub-cases over a fake DAV
client counting event-window loads: a successful save and a successful delete
were 2 at HEAD, a rejected save and a rejected delete 1; after, 1/1/1/1.

**Review:** lane B verdict **OK with P2 notes**; both P2s are accepted, not
fixed, and are recorded here so they are not lost:

- **Ticket prose vs the reproduction.** The acceptance said "a rejected save pays
  no event window load", while the ticket's own reproduction says the rejected
  case is 1 at HEAD. A rejected write still has to render the agenda that carries
  the message, so 1 is the reachable number; the lane implemented the only
  self-consistent reading (1/1/1/1) and flagged the contradiction rather than
  trimming the load to match the prose.
- **Rendered-unchanged is asserted by fragment containment, not full bytes.**
  The acceptance words said "comparing rendered bytes"; the test asserts the
  branch-specific markup with `strings.Contains`. Accepted as recorded.

**Boundary held:** `renderCalendar` and `mergeCalendarPref` were untouched;
`calendar.go` changed inside the two handlers plus the new `calendarChoices`
helper.
