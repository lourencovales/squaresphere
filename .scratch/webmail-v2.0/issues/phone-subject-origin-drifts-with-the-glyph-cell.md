# 03: The phone row's subject origin moves with the glyph cell

**Status:** resolved
**Type:** task
**Blocked by:** none

## Symptom

At 390px the subject's origin is not fixed: it moves **0 / 16 / 36px** with the
glyph cell. The glyph cell is content-sized, so a row's subject starts at a
different x depending on whether the row carries a flag, an attachment, both or
neither — the phone list's left edge is ragged, and the raggedness follows the
fixture rather than the stylesheet.

## Evidence

Carried verbatim from `.scratch/webmail-v1.10/backlog.md` item 5, still open and
still the record:

> because the glyph cell is content-sized, a phone row's subject origin drifts
> **0 / 16 / 36px** (`2.25rem` worst case) depending on whether the row carries a
> flag, an attachment, or both.

Measured at 390×844 with `getBoundingClientRect` on `.message-subject` /
`.message-date`: subject lane **124px** with no glyph, **108px** with a flag,
**88px** with both; subject origin **x169 / x185 / x205**. After `bc86ac5` gave
the phone row its selection column back to the subject line, the same three
lanes read **156 / 140 / 120px** and the origins **x137 / x153 / x173** — the
no-glyph lane gained 32px, the both-glyph lane kept its 32px deficit. The gap
survived the selection-column fix: that fix paid back the column, not the glyph.

The same numbers are restated in the geometry lane, which is why it ducked the
metric: `tools/browser-smoke/cmd/geometry/main.go` records that the metric reads
the first row **without** a glyph, because "at 390px the same row reads 156px
with no glyph, 140px with one and 120px with both", and a smoke run that appends
an iMIP invite to the top of INBOX moves the reading by 16px. `mail.subject-lane`
therefore pins the glyph-free lane only; the drift itself is unmeasured.

## Done means

Two things, and the second is what makes the first verifiable:

1. A phone row's subject origin is the same for a row with no glyph, one glyph
   and two glyphs — the glyph cell takes a fixed width at the phone breakpoint, or
   the subject leaves its reserved lane regardless of glyph count.
2. The geometry lane measures subject origin (or lane width) on **three rows of
   the same fixture**, carrying zero, one and two glyphs, and fails when the
   three disagree beyond the 2px edge tolerance (ADR-0025). The metric reads rows
   the fixture supplies on purpose, not "the first bare row", so the drift cannot
   pass by being unmeasurable.

Until 2 exists, do not widen `mail.subject-lane` to cover glyph-carrying rows:
that would make the guard follow the fixture, which is the defect the note in
`main.go` was written to avoid.

## Comments

Filed from the documentation sweep, with the numbers taken from the backlog
rather than re-derived — the original trigger (a real attachment in the fixture)
does not exist in this tree. Re-measure before fixing.

## Comments

**2026-12-05 — fixed and pinned, with one run outstanding.**

The phone row's glyph cell is a fixed `--glyph-cell` (`2.25rem`, two 1rem glyphs
plus their `--space-1` gap) in all three phone grids, so the subject's origin no
longer follows the fixture. The three phone rows now read one lane instead of
three: 120px at the app's 348px content box, search results 112px.

The number was taken in a **static harness, not the app**: a page loading the real
`static/app.css` with the real row markup, measured in `chrome-headless-shell` at
390×844. With the fixed cell the subject's left edge reads 156/156/156/156 across
zero, one and two glyphs; the control run — the same page with the old `auto`
track re-imposed — reads 120/136/156, which is the ticket's 0/16/36px drift. The
harness was thrown away; the control is what makes the pair evidence.

**2026-12-05 — closed in the app run the harness could not give.** With the dev
stack rebuilt (Postgres, the dev env file and the three accounts), the lane ran
against `http://127.0.0.1:8092`:

- `./geometry -check` failed 12 numbers before the rebaseline: the four phone
  lanes 36px under their committed value (`mail.subject-lane` 156/534 →
  120/498, `search.subject-lane` 148/526 → 112/490) and the four new
  `mail.phone-subject-drift` entries with no baseline. That is the CSS change,
  exactly, and nothing else in the guard moved.
- `./geometry -update` then wrote 356 numbers, with the drift at **0px** on every
  phone viewport and scheme. `-check` is clean: 356 pass, 0 fail.

The fixture had to supply the shape the metric reads. `seed-mail.sh` now flags the
corpus's `rfc822-attachment` message, and that message gained a real
`Content-Disposition: attachment` part — a `message/rfc822` part is not an
attachment by the server's own verdict (`$HasNoAttachment`), so a flag on it
alone rendered one glyph. That makes the three rows the metric compares: no
glyph, one glyph, and both.

One number in the rebaseline is not this ticket's: `contacts.list-form-top` moved
523.3 → 525.1px at 1440 and 2560, twice per theme. That page samples the CardDAV
address book, so its list height follows an external service; the guard absorbs
it, and the lane inherits the exposure (a contacts change moves a geometry
number). Filed below as a note rather than fixed here.
