# Design decision 1: the mailbox control row speaks one control language

**Status:** resolved
**Lane:** 2.0 design pass — the eleven operator rulings
**Ruling:** `.scratch/webmail-v2.0/design-triage-2026-12-02.md` §Decisions 1
(§1.2-§1.4 of the findings; committed `cb7f5b3`)
**Commits:** `85a3333`, `716a806`, `d01444b`

## The problem, in the operator's words

The control row above the list mixed four idioms: a filled primary button
(Compose), a bare text link (Search), a labelled field with the caption inline
("Filter" plus input), and checkbox pills. Everywhere else in the app a field puts
its label above the control.

## The ruling

Compose stays a filled primary. Search becomes a secondary outline button. The
filter keeps its field but drops the inline caption in favour of a placeholder.
The toggles become pills carrying `aria-pressed` with no native checkbox inside.

**Rejected:** fixing only the pills (leaves four idioms); splitting actions from
filters into two rows (loses Compose from the list view).

## What actually shipped, and where it diverges from the ruling

- **`85a3333`** — Compose stays the filled primary; Search becomes the row's
  secondary control at the same block size. Search stays an `<a>` styled as a
  button rather than becoming a `<button>`, because it navigates. The filter
  field loses its inline "Filter" caption and keeps the placeholder, and keeps a
  real accessible name: `<label for="quick-filter-q">` is still there, visually
  hidden, because a placeholder is not a name. `aria-label` goes with the caption
  so the label is the one name.
- **`716a806`** — each pill becomes one control: the input carries the repo's
  `visually-hidden` utility (the form still posts a real checkbox), the pill is
  the whole hit area, the focus ring moves to `:focus-within`, and a checked pill
  takes the accent edge and fill alongside the heavier label. Measured at
  1440×900: the row's rest shot went 324×26 (3870 B) → 252×26 (3649 B); the
  13-column ink block at x=14..26 inside each pill is gone, and focus paints
  (0,0)-(72,26) — the pill's own ring — where it painted (10,2)-(31,23) around
  the box.
- **`d01444b`** — the markup assertions and the plain-GET baseline move with the
  hidden input (`-update-render-baseline`, the one intended-markup path), and the
  CSS length inventory gains the 2px stroke / 2px offset ring the pill took over.

**The ruling's `aria-pressed` half was refused, in writing, at `85a3333`.** The
toggles keep the native checkbox behind the pill; `DESIGN.md`'s "Quick filter and
chip" component specifies it. The ruling's *intent* — each toggle reads as one
control — is met by the pill being the control's boundary. Read the ruling's
mechanism as not shipped and its intent as shipped.

## Checkable acceptance, as landed

- The row holds one filled primary, one secondary button, one unlabelled-painted
  field with a visually hidden label, and three pills with no visible box.
- A checked pill is never state-by-colour alone (accent edge + fill + heavier
  label).
- `go build ./... && go vet ./... && go test ./...` passed for each commit.

## Deferred

- The row's *widths* (§1.4: the field taking most of the row while the pills
  crowd at the right) were not re-proportioned; the phone's two-row shape is
  decision 8 / `b748079`.
- No browser measured the pills; the pixel claims above are cropped screenshots
  taken at commit time, not a geometry metric, and no metric exists for them.

## Files touched

`templates/partials/mail.html`, `static/app.css`, `DESIGN.md`,
`internal/server/mail_layout_css_test.go`, the render goldens that draw the row.
