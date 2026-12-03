# Design decision 10: the settings identities column is drawn by the same rule

**Status:** resolved
**Lane:** 2.0 design pass
**Ruling:** triage §Decisions 10 (findings §5.2), committed `cb7f5b3`
**Commit:** `4d2d593`

## The problem

The preferences panel on the left is a bordered panel with its legend on the
border, while the right column's "Send-as identities" heading sat on the page's
fill and the panel inside it only began at the first identity. The two columns
read as two kinds of surface.

## The ruling

The right column's heading gains the same panel border treatment as the left
column's legend panel, so the two columns are drawn by the same rule.

## What landed

`4d2d593` (`settings: give the identities column the panel surface beside it`) —
**CSS only**. The identities column takes the panel box from the tokens `.panel`
states (`--surface` fill, `--border` hairline, `--radius`, `--space-3` inset), and
its heading takes the legend's placement: content width at the box's start, the
panel's fill behind it to break the rule, lifted by `calc(-1 * var(--space-3) -
0.5lh)` so the rule crosses the text's middle. No raw length is introduced, so
nothing was added to the raw-length inventory. The identity fieldsets inside stay
panels of their own: each groups one form, and the left column's single form has
no such child.

Red first: `TestAppCSSSettingsBothColumnsArePanels` failed on "app.css has no
'.settings-identities' rule".

## Checkable acceptance

- Both columns are panels, and both headings sit on the panel's border.
- No new raw length; the lift uses `lh` against the heading's own line-height.

## Deferred

- §5.3 (the redundant "Back to mail") went at `acc6726`. Nothing else in settings
  was ruled on; the identity list itself is unchanged.

## Files touched

`static/app.css`, `internal/server/account_pages_css_test.go`, `DESIGN.md`.
