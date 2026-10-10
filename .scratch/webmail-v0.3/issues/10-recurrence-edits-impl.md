# 10: Implement single-occurrence vs series edits

**Type:** task
**Blocked by:** 04, 08
**Status:** open

**What to build:** the recurrence edit semantics decided in ticket 04.

- Editing one occurrence writes a `RECURRENCE-ID` override (or an `EXDATE` + new event), leaving the series intact; editing the whole series rewrites the master; "this and future" only if ticket 04 put it in scope.
- The UI asks which scope the edit applies to when an event recurs, and the server-side path honours it.
- Deleting an occurrence vs cancelling the series.

Drive with the `tdd` skill, covering single, series, and delete cases. `gofmt -l .` empty, `go build/vet ./...`, `go test -short ./...`.
