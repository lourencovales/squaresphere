# Webmail v0.3 release notes (draft)

Third tagged release: the **CalDAV calendar**. The agenda view reads events
from the CalDAV server with a live `calendar-query`, and event create, edit and
delete cover both single occurrences (a `RECURRENCE-ID` override) and the whole
series.

This file is a work-in-progress draft. Ticket 12 owns the final notes and the
`CHANGELOG.md` `## [v0.3]` section.

## Known limitations

- **A series edit rebuilds the master from the form model.** Authored
  `EXDATE`, `RDATE` and `STATUS` are not carried over onto the rewritten
  master, and `ORGANIZER` (which the form does not model) is dropped. Editing
  one occurrence is unaffected: it leaves the master untouched. A follow-up
  could merge the form's changes onto the parsed master instead of rebuilding
  it.
