# 10: Implement single-occurrence vs series edits

**Type:** task
**Blocked by:** 04, 08
**Status:** resolved

**What to build:** the recurrence edit semantics decided in ticket 04.

- Editing one occurrence writes a `RECURRENCE-ID` override (or an `EXDATE` + new event), leaving the series intact; editing the whole series rewrites the master; "this and future" only if ticket 04 put it in scope.
- The UI asks which scope the edit applies to when an event recurs, and the server-side path honours it.
- Deleting an occurrence vs cancelling the series.

Drive with the `tdd` skill, covering single, series, and delete cases. `gofmt -l .` empty, `go build/vet ./...`, `go test -short ./...`.

## Resolution (2026-10-10)

Implemented on `1fba3e18`, merged to `v0.3` (`48c4e4d`). Occurrence edits write a `RECURRENCE-ID` override with the master and its RRULE untouched; series edits rewrite the master while keeping overrides; delete cancels an occurrence (`STATUS:CANCELLED` override) or removes the series; the scope prompt is honoured server-side (a missing/unparseable `recurrence_id` errors); authored rules survive unrelated edits; the all-day toggle is fixed. Review: **OK with notes**. Residual limitation (folded into ticket 11): a series edit rebuilds the master from the form model, so authored `EXDATE`/`RDATE`/`STATUS`/`ORGANIZER` are not carried over. The four P2s (idempotent re-override test, reject an empty scope on a recurring event, scope-option and all-day `recurrence_id` test gaps) are folded into ticket 11.
