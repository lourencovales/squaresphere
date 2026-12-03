# After the design batch: the UI/UX review, and the fixes that followed the rulings

**Status:** record
**Lane:** 2.0, after the eleven operator rulings

The eleven rulings landed 2026-12-03 (`cb7f5b3` recorded them; the commits are the
`decision-*.md` files beside this one). What follows is the work that came after
them, so a reader can tell "the ruling" from "the review that tested it". The
review's own findings live in `.scratch/webmail-v2.0/ui-ux-review.md`.

## The order things happened in

1. **Rulings land** (`85a3333` … `4d2d593`), then `392fb5a` re-baselines the batch
   and `5a97c0e` rewrites `ROW-FILTER` for the phone's two-row control row — the
   old check asserted the field's top within 2px of Compose's, a design that no
   longer existed.
2. **`921ba5e`** (`docs: bring the blueprint in line with the shipped v2.0`) adds
   the v2.0 phase to the plan of record and corrects `v0.8-1`/`v0.8-1.5`, which
   still described the calendar's drag and resize as shipped after `1524c82`
   deleted them.
3. **UI review batch 1** — `09b3674`, `763ed74`, `befc5b2`, `7722387`, `182785c`.
4. **UI review batch 2** — `7aa9b97`, `d7da238`, plus `13a937a`.
5. **Non-design fixes found alongside** — `3da94b7`, `e07d0bd`, `10110da`,
   `3f80ad9`, `3325dba`, `cd043b0`, `6526735`, `2df6126`, `6fa1887`, `a59a27d`,
   `9a16ce6`, `8973ab0`, `c350115`, `123c358`.

## Batch 1 (`09b3674`, `763ed74`, `befc5b2`, `182785c`, `7722387`)

- **One control primitive** (`09b3674`): `button` and anchor-buttons are sized by
  one rule, `a:where(.btn-primary, .btn-secondary, .btn-danger,
  .mail-search-link)`, so a variant's box is not a property of the element that
  carries it. The anchor branch uses `:where()` on purpose so a surface that
  deliberately compacted a link-button (the reader's `.message-reply` /
  `.message-delete`) still wins. Also advisory and outside-month ink, and unread
  named.
- **The control's box belongs to the container** (`763ed74`, `befc5b2`): the base
  states `box-sizing: border-box`, `min-width: 0` and `max-width: 100%` on
  text-entry kinds — and the pre-CSS `size`/`cols` hints had to go, because a
  `ch` hint is measured against the font and `font: inherit` grew every hinted
  field. /calendar/new scrolled sideways by 295px at 390×844 before the removal.
- **The sheet ordered by its cascade** (`182785c`): the shared control rules sat
  after every surface and won only by being last; `.message-reply`'s own paint beat
  `.btn-primary` only by file position.
- **`7722387`** follows the rename in the smoke suite: `CALENDAR`/`CALENDAR-GRID`
  were failing on a selector naming the old `.primary`/`.danger` classes, so no
  `POST /calendar/new` reached the server.
- **`13d06e9`** re-baselines the overflow metric to 0 (see
  `geometry-rebaselines.md`).

## Batch 2 (`7aa9b97`, `d7da238`, `13a937a`)

- **`7aa9b97`** is the one that corrects the record: the reader's way back
  (`.message-back-top` was `display: none` above 48rem — and the review's frame
  **height** claim did not reproduce, see `decision-11-message-body-frame.md`);
  Send names its own indicator and `hx-disable="this"`, so a failed send lands its
  error with the button enabled again; the **search heading** finally shares the
  form's axis (heading 319.2 vs form 854.0, delta 534.8px, → 0.0px — see
  `decision-04-search-heading-axis.md`); the contacts field gains a visible
  placeholder and its panel takes the fields' measure (948px holding 480px fields
  → 480px panel, 454px fields); and a sub-45-minute event draws a one-line `short`
  variant. Geometry needed no re-baseline: 304/304 matched.
- **`d7da238`**: option lists written once instead of repeated per selected value,
  and one status line the sheet paints. No visual redesign; the computed ink and
  weight are unchanged and a test says so.
- **`13a937a`**: the contacts page root gains `data-focus-after-swap`, so an edit
  that swaps `#contacts` no longer drops focus to `body`.

## The rest, briefly

- **`3da94b7`** — the Attachments chip returned nothing; a real defect with a
  non-obvious cause, filed as `attachments-filter-verdict.md`.
- **`e07d0bd`, `10110da`, `3f80ad9`** — ghost rows: a draft expunge's envelope rows,
  a message the server no longer has (say it is gone and drop its row), and the
  list's long poll waking when a ghost row is dropped.
- **`3325dba`** — `fix(dav): refuse resource paths outside the user's own
  collection`; **`cd043b0`** — revalidate a warm folder on select, once per
  interval; **`6526735`** — stop the undo stack holding the plaintext IMAP
  password; **`2df6126`** — the warning status gets its own ink; **`6fa1887`** —
  cap login failures per client address, not just per username (M2).
- **`8973ab0`** — the swap-site census and the swap rule, filed as
  `swap-site-census.md`.
- **`c350115`** — `--measure-page` names the three-place `calc(...)`; two tokens
  stopped being restated. **`123c358`** — 47 ticket references removed from
  `static/app.css` and the cascade order written down.
- **`a59a27d`, `9a16ce6`** — realtime test discipline: poll waits bounded by the
  suite deadline rather than an idle machine (an L-flake), and the message-store
  fake guarded by one mutex, not one call site.

## Not reconstructed, stated plainly

The batch-1 and batch-2 boundaries come from `ui-ux-review.md`'s item numbering,
which is **untracked on disk and not committed**; the commits name their items,
so the mapping above is readable from the commit bodies. Nothing in this file
invents a commit: every hash above exists in `git log v1.11..HEAD`.
