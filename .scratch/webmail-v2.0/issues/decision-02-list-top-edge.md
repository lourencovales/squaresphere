# Design decision 2: the list gets a top edge, and the empty quota line goes

**Status:** resolved
**Lane:** 2.0 design pass
**Ruling:** triage §Decisions 2 (findings §1.5-§1.6), committed `cb7f5b3`
**Commit:** `3a47ab3`

## The problem

"150 messages" floated directly under the control row at the same 8px rhythm as
the rows, so the list had no visible top; and the sidebar printed "Quota
unavailable" — developer phrasing surfaced to the reader — whenever the server
reported no quota.

## The ruling

A hairline rule under the control row, a quiet "N messages" caption on its own
line, a second rule below the caption. The quota line disappears entirely when
there is no quota.

**Rejected:** rewording the quota into a sentence about storage — it keeps
developer phrasing on the page and still shows a line that says nothing.

## What landed

`3a47ab3` (`feat: give the message list a top edge and drop the empty quota
line`): the count row is the list's top edge; the caption takes a line between
two rules. The quota element is **not rendered at all** when the server reports no
quota — the string is gone from the source rather than reworded — and the phone's
`.folder-quota--unavailable { display: none }` rule and the test that pinned it
went with it. A quota that exists renders exactly as before, and the sidebar still
has content without it (the folder tree is the pane).

## Checkable acceptance

- A hairline sits between the control row and the caption, and a second below it,
  with the rows beginning under the second.
- No rendered mailbox document contains "Quota unavailable".
- A reported quota renders as it did before.

## Measurement

`mail.chrome-above` +6.0px at 390, 768, 1440 and 2560 — two hairlines (2px) plus
two `--space-1` paddings (8px) less the 8px margin the row no longer spends. Same
at every width because the band is not width-dependent. Re-baselined here:
168.9 → 174.9 at 1440/2560, 230.6 → 236.6 at 768, 278.6 → 284.6 at 390, both
themes.

## Not absorbed, named

Eight calendar metrics were already failing `-check` before these commits:
`acc6726` removed the calendar's `.section-back` line after the baseline was
captured at `1c5e36e`, and no capture followed it. `3a47ab3` says so rather than
folding a different change's drift into its own re-baseline.

## Files touched

`templates/partials/mail.html`, `static/app.css`,
`internal/server/mail_density_internal_test.go`,
`tools/browser-smoke/geometry-baseline.json`, render goldens.
