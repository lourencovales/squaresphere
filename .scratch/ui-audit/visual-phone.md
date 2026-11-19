# Phone-width (390px) visual audit — HEAD 50f6856

Source: the six full-height PNGs in `.scratch/ui-audit/phase0-shots/` (this file was meant for
`.scratch/ui-audit/visual-phone.md`). All measurements below are in **CSS px read off the
390px-wide PNGs** (1 image px = 1 CSS px), verified by scanning border rows/columns, not by eye.

Capture caveat: these are full-page captures, so "the fold" (844px) is not visible; where a
claim depends on what fits in 844px I say so explicitly.

## The 8 claims

| # | Claim | Verdict | What I see |
|---|---|---|---|
| 1 | Rows are three cramped columns; sender lane ~72–80px, time lane ~72px | **CONFIRMED** | Measured on `mail-390x844-light.png`: sender text occupies x≈74–140 inside a 72px lane (x 72–144), time "Oct 6" sits x≈337–367 in a 72px lane (295–367); the subject is the widest lane at only ~96px (x≈194–290), so all three lanes are cramped and *both* sender and subject ellipsize. |
| 2 | Month cells fixed 5rem tall → empty day = 5rem box, busy day silently clipped, no "+N more" | **REFUTED** (at phone width) | `calendar-390x844-light.png`: the grid collapses to a stacked single column (`height:auto`, `overflow:visible` above the 48rem breakpoint). Empty days are ~41px rows (Mon 26 Oct→Tue 27 Oct pitch 41px), and the busy day Sat 31 Oct grows to fit all 10 events with nothing cut off — no clipping, so no "+N more" is needed. |
| 3 | Any control smaller than ~44px in either dimension | **CONFIRMED** | Under 44px tall: folder pills INBOX/Sent/Trash/Junk/Drafts ≈28px; filter pills Unread/Flagged/Attachments ≈26px; "Menu" disclosure ≈33px; every row checkbox ≈16px (13px of ink) and the filter pills' checkboxes ≈16px; compose file input ≈35px with its inner "Choose Files" button ≈22px; "Delete identity" is bare ~19px text; calendar "Prev/Today/Next", "Agenda/Day/Week/Month", the per-day "+" (~10px glyph) and event titles are ~19px text links. Inputs/selects/buttons do meet 44px (settings fields measured 44px, Save preferences 44px, Save draft/Send 44px). |
| 4 | Bulk-action bar uses a one-off padding/gap scale | **NOT VISIBLE** | No capture has a selection made, so the docked bar is never rendered; there is no pixel evidence either way. (The CSS does give it its own 0.4/0.6rem padding, 0.85rem type and `min-height:0` controls, but that is source, not a screenshot.) |
| 5 | Horizontal overflow, clipped text, content at the screen edge | **REFUTED** (no overflow) | Scanned every image for ink past the gutter: rightmost ink is x=381 (compose field borders) / x=377 (calendar table border) on a 390px canvas — nothing runs off-screen and no element is cut by the viewport. Clipped *text* is a different matter and is real (see #8). Tightest cases: compose fields sit 8px from the edge, and calendar event titles run right up to the table border with their underline touching it. |
| 6 | Mode-bar / keymap band still occupies vertical space at phone width | **REFUTED** | No keymap band appears in any of the six captures; the mail footer reads only "Online". Matches `@media (max-width:48rem){ .mode-bar{display:none} }` and the bar's `hidden` default without JS. |
| 7 | Dead space not justified by content | **CONFIRMED** | `mail-390x844-light.png`: 345px of chrome (title+Compose/Menu card 58px, folder card 68px, filter card ~110px, "50 messages") sits above the first message row — **41% of the 844px viewport**. Also every row carries a permanent empty 20px attachment glyph slot, leaving a 54px blank gap (x≈144–198) between sender and subject on rows with no attachment. |
| 8 | Truncation mid-word, titles cut with no affordance, unreadable rows | **CONFIRMED** | Every message row truncates twice: sender reads "Dev Fix…" (72px lane) and subject "Fixture me…" (~96px lane) — no tooltip/expansion affordance visible; the pair is not enough to identify a message. `filters-390x844-light.png` clips the placeholder "folder / address /" mid-phrase with no ellipsis in the 178px input. Calendar event titles are *not* truncated here (they fit, and `overflow-wrap:anywhere` is in place). |

## Not in the list (pixel-visible problems on these six images)

1. **Mail rows carry no distinguishing information** (`mail-390x844-light.png`, and identical in
   `-dark`): all 50 rows are pixel-identical — bold "Dev Fix…", "Fixture me…", "Oct 6", unread dot,
   no row separators, no alternating tone. Since sender and subject are both ellipsized (see #8),
   the list cannot be used to choose a message; the only difference between rows is the occasional
   paperclip.
2. **Header chrome costs 41% of the phone viewport** (`mail-390x844-light.png`): 345px before row 1
   on an 844px screen, and ~110px of that is a "Filter / Subject or sender / Unread / Flagged /
   Attachments" card whose 44px input duplicates the search surface. "Quota unavailable" adds a
   third muted line. In the 844px fold only ~11 of the 50 rows are reachable (extrapolated from the
   44px row pitch; the capture itself is full-height so this is arithmetic, not pixels).
3. **Filters shows three mutually contradictory states at once** (`filters-390x844-light.png`):
   red "The filter server could not be reached. Please try again." + "Open script: (no scripts yet)"
   + a filled "Script name: vacation" field + "Server SIEVE: none advertised". A user cannot tell
   whether a script exists, is loaded, or is unsaveable.
4. **Rules-builder fields are misaligned and ragged** (`filters-390x844-light.png`, y≈1050–1330):
   the "Then" select starts at x=82 while the inputs on the rows above and below start at x=34, so
   the action select sits 48px right of the very field it pairs with ("folder / address /", x=34).
   Right edges are ragged too (318 / 355 / 240 / 212 / 243 inside a card that ends at 368).
5. **Compose has no exit** (`compose-390x844-light.png`): no "Back to mail" link at the top, unlike
   settings/filters/calendar which all have one, and no Discard/Cancel — only "Save draft" and
   "Send". The only escape is browser-back.
6. **Compose's attachment row is the one unstyled control** (`compose-390x844-light.png`, y≈914–949):
   a native file input, 35px tall with a 22px inner "Choose Files" button, sitting in a bordered box
   that visually imitates the 44px text fields above it but isn't one.
7. **Calendar at phone is no longer a calendar** (`calendar-390x844-light.png`): the month becomes a
   single column of day rows with the weekday header row removed; Nov 2–17 is ~370px of nine
   near-identical empty rows whose only affordance is a ~10px "+". Outside-month days (Oct 26–31,
   dimmed at 0.6 opacity) are stacked above Nov 1 in the same column with no month cue other than
   the caption far above.
8. **Settings loses its heading hierarchy** (`settings-390x844-light.png`): "Preferences" is a small
   legend riding the card border (~15px) while "Send-as identities" and "Calendar reminders" are
   full-size section headings (~22px) in the same column, so the first — and most used — block looks
   subordinate to the others. In the same image "Delete identity" is a bare 19px text link butted
   against the "Save identity" button with no danger styling, unlike the "Delete" button on filters.

## Unknowns / not answerable from these captures
- Anything below the 844px fold as it actually scrolls (all six are full-page; sticky/fixed behaviour,
  the docked bulk bar, footer overlap and safe-area handling are unobservable).
- Hover/focus/open states: the "Menu" disclosure, the compose "More actions" disclosure, the
  keyboard-help dialog, and the bulk bar with a selection.
- Dark theme for calendar/settings/filters/compose (only mail was supplied in dark).
- Fonts/line-height are read as rendered; nothing here is a contrast failure (sampled darker muted
  time ink measures ≥4.5:1 on both palettes).