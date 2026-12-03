# Fix: remove the duplicate "Back to mail" link from six surfaces

**Status:** resolved
**Lane:** 2.0 design pass — the triage's outstanding small items
**Commit:** `acc6726`
**Ruling source:** triage §Cross-cutting 1, §"State at the time of the decisions"

## The problem

The app bar carries a Mail link on every authenticated page, so six surfaces each
offered two identical ways back to `/mail`: the bar's destination and a
`.section-back` anchor above the surface's heading (search, calendar, settings,
contacts, filters, compose).

## What landed

`acc6726` (`fix: remove the duplicate 'Back to mail' link from the six
surfaces`). The anchor, its two stylesheet rules (the shared `.section-back`
placement and the calendar's flow-laid variant, plus compose's copy of it) and the
tests that pinned its presence are gone.

The check the ticket insisted on was made: **none of the six pointed at a sibling
list the bar cannot reach.** Search's href was `/mail?folder=<the folder it was
opened from>` — the same mailbox page the bar's Mail opens — so nothing was kept.
Message rows' `.message-back` is a different control (it restores the list a
message was opened from) and is untouched.

Red proof (`TestNoSurfaceCarriesASectionBackLink`, which replaces the test that
required the anchor):

```
page_shell_css_test.go:204: partials/search.html still carries a .section-back
link, so the surface offers a second way to /mail beside the app bar's own Mail
link
```

(same for calendar, settings, contacts, filters, compose)

DESIGN.md and `docs/compatibility.md` enumerate no `.section-back` selector, so no
contract file needed the edit. Plain-GET render baselines re-captured: nine
deletions of the one anchor line.

## Deferred — and a geometry debt this created

Removing the calendar's `.section-back` row moved eight calendar metrics, and no
capture followed until later: `3a47ab3` records them as already failing
`geometry -check` because "`acc6726` removed the `.section-back` line from the
calendar chrome after the baseline was captured at `1c5e36e`, and no capture
followed it". `ddde807` is the re-baseline that closed it.

## Files touched

`templates/partials/search.html`, `calendar.html`, `settings.html`,
`contacts.html`, `filters.html`, `compose.html`, `static/app.css`,
`internal/server/page_shell_css_test.go`, nine render goldens.
