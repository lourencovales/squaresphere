# 15: Toggling one calendar's visibility can lose another tab's toggle

**Status:** resolved
**Type:** task
**Lane:** D — audit lane 2 (server-auth) finding 8 and lane 4 (storage-lean)
finding 2.
The whole-repo audit's report is not carried on `main`; the finding is restated
under **Brief**.
**Report finding:** 15 (should fix)
**Blocked by:** (none)

## Brief

`mergeCalendarPref` (`internal/server/calendar.go:1681-1702`) reads every
calendar preference for the user, replaces one entry, and writes the whole set
back through `SaveCalendarPrefs`, which deletes every row and re-inserts it
(`internal/store/settings.go:102-126`, same shape in
`internal/storage/sqlite/store.go:198`). Two tabs toggling different calendars
read the same old set and both replace it, so the later write silently drops the
earlier toggle. Each replace is atomic, so a reader never sees a half-written
set — the defect is modelling "upsert one row" as "replace the set", which
cannot be serialised against its own read. `mergeCalendarPref` is the only
production caller of `SaveCalendarPrefs`.

**Lane D owns this ticket**, even though lane B reported the symptom: the fix is
a store-side single-row write on both dialects plus a conformance case, which is
storage work, and the handler change is one function.

**The unique constraint this fix needs already exists — verified.** The
`ON CONFLICT (user_id, calendar_path)` target requires a unique constraint, and
`calendar_prefs` is created by
`migrations/postgres/0007_calendar_prefs.sql` and
`migrations/sqlite/0007_calendar_prefs.sql`, not by `0001_init.sql`. Both
declare:

```sql
PRIMARY KEY (user_id, calendar_path)
```

A primary key is a unique constraint, so the upsert needs **no new constraint,
no new index and no migration**, and this ticket writes no file under
`migrations/`. (Verified by reading both 0007 migrations; no database was
started to confirm it. If an implementer finds a later migration that dropped or
replaced that key, this ticket stops and asks rather than adding a constraint of
its own — migrations are ticket 09's file set in this phase.)

## The `calendar.go` boundary with ticket 17

`15` and `17` both list `internal/server/calendar.go`, and they are in different
lanes, so the split is written down in both:

- **`15` may touch `mergeCalendarPref` and nothing else** in that file — its
  doc comment and its body (`:1681-1702`), and nothing around it.
- **`17` owns those handlers**, `handleCalendarSave` and
  `handleCalendarDelete`, and the `buildPage` calls they make.
- **`renderCalendar` (`internal/server/calendar.go:1704-1712`) belongs to
  neither ticket.** It starts two lines below `mergeCalendarPref`'s closing
  brace, inside git's three lines of hunk context, which is why it is named
  here: `15` stops at `:1702` and does not reformat the helper's comment, and
  `17` changes which page is built rather than the helper that renders it.
- `15`'s handler-level reproduction is a **new** file,
  `internal/server/calendar_prefs_internal_test.go`;
  `internal/server/calendar_internal_test.go` belongs to `17`.

Neither ticket renames, moves or reformats `calendar.go`, so the two diffs do
not overlap.

## Reproduce first

`TestTwoCalendarTogglesDoNotLoseEachOther` in
`internal/server/calendar_prefs_internal_test.go`: two `mergeCalendarPref` calls
for two different calendars, the second started from the same read the first
saw (the fake store returns the same set to both), then a read back, asserting
both rows carry their new value. At HEAD the second write replaces the set and
the first toggle is gone, on both dialects.

## Acceptance

- The store seam gains a single-row upsert
  (`INSERT … ON CONFLICT (user_id, calendar_path) DO UPDATE`) in both dialects,
  and `mergeCalendarPref` calls it — with no read of the whole set and no
  delete-all write. The seam's method list changes in
  `internal/storage/storage.go`'s `CalendarPrefStore`.
- No migration and no new constraint: the existing
  `PRIMARY KEY (user_id, calendar_path)` is the conflict target, and
  `migrations/` is untouched.
- `SaveCalendarPrefs` loses its last caller and is deleted, removing a method
  from the storage seam rather than adding one. If a test-only caller remains,
  it is repointed at the upsert; the method does not stay on the seam.
- The reproduction test fails at HEAD and passes after, on both dialects, and
  the conformance suite gains the upsert case (single insert, then update, then
  a read back).
- The handler's behaviour is otherwise unchanged: the same form, the same
  redirect, the same rendered state, and one log line per write at the level it
  is logged at today. `mergeCalendarPref`'s signature and its doc comment's
  claim ("upserts one preference") stay true — the comment now describes what
  the code does.
- A concurrent case is asserted at the store level (two upserts for different
  calendars interleaved) so the guarantee is not only a handler-level accident.
- `go test ./internal/server/ ./internal/store/ ./internal/storage/...` green.

## Files likely touched

`internal/store/settings.go`, `internal/storage/sqlite/store.go`,
`internal/storage/storage.go` (`CalendarPrefStore` only),
`internal/storage/conformance/conformance.go` (the calendar-pref case only),
`internal/server/calendar.go` (`mergeCalendarPref` only),
`internal/server/calendar_prefs_internal_test.go` (new). No file under
`migrations/`.

## Resolution

**Merged:** `242ce57` (`merge v1.11-lane-d`); reproduction `1206238`, fix
`13e83a8`.

**Pinning test:** `TestTwoCalendarTogglesDoNotLoseEachOther`
(`internal/server/calendar_prefs_internal_test.go`) — red at HEAD with the later
write replacing the set. The conformance case
`calendar_pref_upsert_is_a_single_row` pins the seam for both dialects.

**Review:** lane D verdict **OK with notes**; the reviewer verified the upsert is
single-row against the existing primary key and that the reproduction genuinely
fails against the old read-merge-replace handler.

**No migration, no new constraint:** `0007_calendar_prefs.sql` already declares
`PRIMARY KEY (user_id, calendar_path)`, and `SaveCalendarPrefs` (the delete-all
write) is gone from the seam. `internal/server/calendar.go` changed only inside
`mergeCalendarPref` plus the one seam-interface line the method rename forced;
`renderCalendar` was not touched.
