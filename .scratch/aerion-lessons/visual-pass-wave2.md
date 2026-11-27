# Visual pass, wave 2: the composition surfaces and the dark reader

**Date:** 2026-11-27 · **Tree:** tools at `a2ea0b6`, app binary built from
`96477cb` (no template, stylesheet or handler changed between them) · **App:**
`http://127.0.0.1:8080`, `test1` account, INBOX held 78 rows (the 50-message
fixture corpus plus the earlier probe messages: the iMIP invite, the three
crafted dark-mail messages) · **Engine:** Google Chrome for Testing
155.0.8059.39, `chrome-headless-shell`, driven only through the nested
`tools/browser-smoke` module.

Images cited here are PNGs under `/tmp/visual-pass-wave2/`; they are **not**
committed and are not evidence anyone can re-read from this file. Each claim is
named with the command and the viewport that produced it — a `geometry` number,
a `smoke` row, or a named PNG at a named viewport — and `shots` prints its own
line beside each capture, which is quoted where the number is the point.

## What was run

| command | result |
| --- | --- |
| `go run ./cmd/shots -pages mail,compose,contacts -out /tmp/visual-pass-wave2/surfaces` | 30 images, 0 failed, `no horizontal overflow` on every one |
| `go run ./cmd/shots -pages calendar,calendar-week,search-results -out /tmp/visual-pass-wave2/surfaces2` | 30 images, 0 failed, `no horizontal overflow` on every one |
| `go run ./cmd/shots -pages message,message-toggle,message-row1 -out /tmp/visual-pass-wave2/dark` | 30 images, 0 failed (the dark-reader set below) |
| `/tmp/geometry -base http://127.0.0.1:8080 -check` | **220 metrics, 220 pass, 0 fail**, exit 0 |
| `go run ./cmd/smoke -base http://127.0.0.1:8080` | **48 PASS / 4 SKIP / 0 FAIL**, exit 0 (`FRAME-REBIND` and `FILTERS` are the two documented SKIPs, each printed once as an evidence block and once in the table) |

Viewports are 390×844, 768×900 (geometry only — `shots` does not capture it),
1440×900, 820×1180, 3072×1728 and 2560×1440, in both colour schemes.

## Surfaces

### 1. Mail list fill — **PASS**

`geometry`: `mail.content-fill` = 98.3% of `innerWidth` at 1440×900 and 99.1% at
2560×1440, both schemes. That is the surface filling the window, not a card
sitting in the middle of it: `mail-2560x1440-light.png` shows the folder rail,
the 78 rows and the footer's mode bar spanning the full width, with the date
column flush right and no dead space under the list. `shots` reports `no
horizontal overflow` at every viewport.

The phone list at 390×844 is not a content-fill metric — the fill proportion is
only pinned above the 48rem breakpoint, where a page cap is invisible at 1440 and
a third of the window at 2560. On the phone the measurement that matters is
`mail.chrome-above` and the row pitch, both green in the same run.

### 2. Calendar, both axes — **PASS**

Horizontal axis: `calendar.content-fill` = **100.0%** at both 1440×900 and
2560×1440, both schemes, with `overflow.horizontal` = 0. `calendar-2560x1440-light.png`
shows seven day columns edge to edge; the month grid has no page cap left to
fight at 2560.

Vertical axis: `calendar.grid-height` 629.4px at 1440×900 and 1169.4px at
2560×1440, `calendar.week-row-height` 95.9px and 185.9px, `calendar.grid-gap`
24.0px in both. The rows grew to share the window instead of the grid stopping at
its 5rem floor and leaving empty page under it — the same three numbers ticket 15
introduced, still green. The week view holds the same shape:
`calendar.week-column-height` 540.8px at 1440×900 and 1048.5px at 2560×1440 with
`calendar.week-gap` 24.0px, and `calendar-week-2560x1440-light.png` shows the
hour grid filling the window.

Below 48rem the month stacks (`calendar-390x844-light.png`, 390×5847px): every
week becomes a block and the grid follows the fixture's events. That case is
deliberately not pinned — `.calendar-cell` is `height: auto` there, so a number
would flap the next time a probe event lands in that week.

### 3. Search stacked — **PASS**

`search-results-390x844-light.png` / `-dark.png`: the criteria form sits above the
results as one stacked block (subject field, "More fields", scope choice, Search),
the `Subject: Fixture ×` chip sits under it, and the result rows are a single
column — sender, then subject, then the folder label and date on the right. The
sender cell truncates with an ellipsis (`Dev Fi…`) rather than pushing the date
off the row, and `shots` reports `no horizontal overflow` at 390.

`geometry` confirms the wide case the same way: `search.content-fill` 98.3% at
1440×900 and 99.1% at 2560×1440, `search.content-left` 12.0px wide / 8.0px
stacked, `search.subject-lane` 150px at 390 and 944px at 1440. In
`search-results-1440x900-dark.png` the form is a narrow centred block inside the
wide workspace and the rows use the full width — the ticket 17 workspace shape,
unchanged.

### 4. Compose pane fill — **PASS, with the number stated**

`compose.content-fill` = **67.5%** of `innerWidth` at 1440×900 and **38.0%** at
2560×1440, both schemes — and that fall is the cap working, not the pane losing
its fill. `compose-2560x1440-light.png` shows a centred 940px form column with
symmetric gutters: fields span the column, the message textarea spans it, and
nothing is squeezed to one side. `compose-1440x900-dark.png` shows the same form
in the dark palette with the field borders and the Send button legible against
the panel.

So the honest reading of "pane fill" on compose is: the form fills its section
and the section is capped. A form that grew to 99% at 2560 would be a different
defect, not a fill.

### 5. Contacts as a PIM — **PASS**

`contacts-1440x900-light.png`: the two-part PIM layout — the edit form on the
left (Name, Emails, Organization, Job title, Phones, Street, City, Region, Postal
code, Country, Note, Add contact) and the existing contacts on the right with a
per-row Edit control. The form carries the fields ticket 24 added, each with its
hint (`comma-separated`, `one per line`) in place, and the note fields are
textareas rather than single lines.

The stacked phone layout keeps the same field order, and `contacts` reports `no
horizontal overflow` at every viewport. `smoke`'s contacts checks (round-trip
preservation of the PIM fields) pass in the same run.

### 6. Dark reader — **PASS**

The three crafted messages are list rows 0–2 and `shots` names the row it
photographs, so each claim below can be traced to a capture:

- **White → dark.** `message-1440x900-dark.png` (the "probe dark-mail white
  background" message, which paints its own white background and black ink): the
  body renders dark with light ink, the shell around it is the dark palette, and
  the control reads "Lighten this message" — the transform is on and reversible.
- **Self-dark untouched.** `message-row1-1440x900-dark.png` ("probe dark-mail
  self-dark", a message that ships its own dark styling): it renders exactly as it
  was sent and the control reads "Darken this message", i.e. no transform was
  applied to it in the first place. `shots` printed `frame marked=false` for that
  row in every viewport while printing `frame marked=true` for the white-background
  row.
- **Toggle round-trip.** `shots`'s own line: `dark-mail toggle at
  /mail/message?…&uid=38284: "Lighten this message" -> "Darken this message";
  frame marked true -> false`. `message-toggle-1440x900-dark.png` is the same
  message after the click: white background, black ink, alt text visible where
  the image sits. The state rides the URL (`&dark=off`), so the capture and the
  printed href agree.
- **Images unwashed — asserted, not photographed.** The sheet re-inverts `img`,
  `video`, `iframe` and `[data-no-invert]` so a photo or logo keeps its colours,
  and `internal/sanitize/frame_css_test.go` fails the build if any of those
  exemptions disappear. The captures cannot confirm it: the probe message's
  `<img src="red.png">` never loads in the reader (a broken-image icon plus its
  `alt` text in `message-toggle-1440x900-dark.png`), so no photograph of an
  unwashed image exists from this pass. That is a fixture gap, not a defect, and
  it is listed below as a limit.

Both schemes and all five `shots` viewports were captured; at 390×844, 820×1180
and 3072×1728 the same marker and control-label transitions print.

## Finding: `mail.subject-lane` was green by fixture coincidence — **fixed in this pass**

This one goes in the record because it is the pass's most useful lesson, not
because anything is still broken.

`mail.subject-lane` measured the first `.message-subject` in the DOM — row 0 —
and its note claimed every fixture row carries no glyph. That was false. The
glyph cell is content-sized, so the same row reads **156px with no glyph, 140px
with one and 120px with both** at 390px (534 / 518 / 498 at 768). A `smoke` run
appended an iMIP invite to the top of INBOX; row 0 grew a 16px calendar glyph and
`geometry` reported a +16px drift with no stylesheet change. It went green again
a few minutes later only because the invite came back and the baseline had been
captured under exactly that state.

So the guard was pinning fixture content, and its green said nothing about the
stylesheet. The metric now reads the first row that carries **no** `.message-glyph`
(`tools/browser-smoke/cmd/geometry/main.go`), the four 390/768 baseline rows moved
to the glyph-free 156 / 534, and 1440 / 2560 — which never drifted, the wide grid
puts the glyph in its own fixed column — stayed at 686 / 1806. After the change a
`-check` on the same server reports **220/220**, and the number no longer depends
on what the last probe run appended.

The underlying drift still exists: the glyph cell is content-sized at the phone
width, so a real row with a flag or attachment still starts its subject 16–36px
late. That is v1.10 backlog item 5, still open — this pass pinned the metric, it
did not fix the CSS.

## One-off: `mail.chrome-above` failed once

Between two `geometry` runs an hour apart, `mail.chrome-above` read 268.1px
against a 223.6px baseline at **390×844 light only**, while 390 dark and all
three other viewports passed on the same run. The next run, with no change to the
tree, passed. Nothing in the app, the fixture or the tool explains it; it has the
shape of a first-paint measurement rather than a layout change (the harness
settles 400ms after the ready selector and waits on `document.fonts.ready`).
Recorded rather than chased: treat a lone `chrome-above` failure at one
viewport/one scheme as suspect, re-run once, and look for it in a second
viewport before believing it.

## Limits of this pass

- No image was photographed unwashed (§6): the probe message's `red.png` does not
  load in the reader.
- `shots` does not capture 768×900, so the tablet grammar is covered by `geometry`
  numbers only, not by an image.
- Hover, focus and keyboard-cursor paint are still never rendered — nothing here
  measures them (`tools/browser-smoke/README.md`, "What this does not cover").
- The captures were taken with the fixture in its accumulated state (78 INBOX
  rows, the invite, the three crafted dark-mail messages). Row counts and the
  calendar's event pile-up in the week view are that state, not a design claim.
