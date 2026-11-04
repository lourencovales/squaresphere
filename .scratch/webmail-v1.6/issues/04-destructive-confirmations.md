# 04: Filter and calendar delete confirmations

**Type:** task
**Status:** resolved

## Work

Add server-rendered confirmation views for Sieve-script and calendar-event deletion, following the existing message/contact/identity pattern. Identify the object, preserve the current script/calendar view and recurrence scope, and keep no-JS behavior. Do not change underlying deletion semantics.

## Acceptance

- Delete leads to a confirmation naming the script/event and permanent effect.
- Cancel restores the originating view without deletion.
- Confirm performs the existing operation with CSRF protection.
- Recurring calendar events retain explicit occurrence/series intent.
- Focus lands on the confirmation heading; focused route tests and full Go gate pass.

## Evidence

Reviewed against commit `93760b1`; the independent reviewer returned PASS with
no blocking findings. Sieve-script and calendar-event deletion now go through
server-rendered confirmations that name the object and the permanent effect,
carry CSRF, and restore the origin on Cancel. Focused tests
(`TestFilterDeleteConfirmNamesTheScript`,
`TestFiltersDeleteControlOpensTheConfirmation`,
`TestCalendarDeleteConfirmNamesTheEvent`,
`TestCalendarDeleteConfirmKeepsOccurrenceScope`,
`TestCalendarDeleteConfirmDefaultsToTheWholeSeries`,
`TestCalendarEventFormDeleteOpensTheConfirmation`,
`TestCalendarDeleteConfirmSubmitsTheSeriesDelete`) are green; the full Go gate
passed.
