# Design triage, 2026-12-02 — every surface, from screenshots

**Reviewed at:** `b2ae3d4` (`calendar: centre the event form on its measure`),
with the two earlier fixes from the same review already in: `62158cd`
(`calendar: stop the month grid stretching to fill the window`) and `b2ae3d4`.

**How the screenshots were produced:** a HEAD build served on
`127.0.0.1:8086`; captures at a 1440×900 viewport (`/tmp/tri-1440-*.png`), a
390×844 viewport (`/tmp/tri-390-*.png`), and two full-page captures
(`/tmp/tri-full-1440-mail.png`, `/tmp/tri-full-1440-calendar-month.png`). The
app under evaluation also runs on `127.0.0.1:8080`.

**Second pass:** at `8c91f02`, after reading the three captures this document
first listed as unread — see the section of that name below.

**Why this file exists:** the findings below were made while looking at the
screenshots, not while reading code. A triage that lives only in a chat
transcript dies with the session, so it is written down here instead.

Each finding is an observation, not a fix. Nothing in this document has been
acted on except where a line says otherwise.

---

## 1. Mailbox (`/mail`)

1. **"INBOX" appears twice.** The sidebar `h1` and the selected folder row sit
   directly beneath it, roughly 25px apart. The selected row already carries
   `aria-current` and a highlight, so the heading adds no information. This
   predates today's work — it is present in a 28 Nov capture — but it is more
   prominent now that the `h1` sits in the sidebar.
2. **The control row mixes four idioms.** A filled primary button (Compose), a
   bare text link (Search), a labelled field with the label inline ("Filter" plus
   input), and checkbox pills (Unread / Flagged / Attachments). Everywhere else
   in the app a field puts its label above the control (`.field`).
3. **The pills render a platform checkbox inside a pill border**, reading as two
   controls rather than one.
4. **The row's widths are uneven.** The filter input takes most of the row while
   the three pills crowd at its right end; the gaps are uneven.
5. **Nothing separates the control row from the list.** "150 messages" floats
   directly beneath it with the same 8px rhythm as the rows.
6. **"Quota unavailable"** — developer phrasing surfaced to the user in the
   sidebar.

## 2. Calendar, month view

1. **Five stacked rows of chrome before the grid:** "Back to mail", the
   "Calendar" heading, "Calendars" / "Show calendar", "Prev Today Next", then the
   "December 2026" caption. Roughly 230px before any content.
2. **The toolbar is distributed across the full width.** Prev/Today/Next at the
   left, Agenda·Day·Week·Month at the centre, "+ New event" at the far right —
   the same "disconnected islands across a wide bar" defect the removed mailbox
   band had.
3. **"Calendars" renders as a label on its own line** above the "Show calendar"
   checkbox, reading as a stray label with no control.
4. **The grid now stops around 765px with ~60px of empty page below** at
   1440×900 — the accepted trade-off after removing the stretch. It looks
   acceptable here, but it has not been reviewed at other heights.

## 3. Search

1. **Renders inside the mail shell**, so it carries the sidebar plus a redundant
   "Back to mail".
2. **Heading and form disagree on alignment.** The "Search" heading is
   left-aligned while the search form is centred in the pane.
3. **Two widths stacked.** The empty-results panel spans the full pane width
   while the form above it is a narrow centred column.
4. **Very large unused area below the content** — page 900 tall, content ends
   around 470.
5. **"Search" appears three times as an action:** the heading, the
   app-bar-adjacent link in the mailbox row, and the submit button.

## 4. Contacts

1. **The page reads unbalanced.** Two columns, the right one containing only "No
   contacts."; the left form is long (empty state).
2. **Redundant "Back to mail".**
3. **The search row reads "Search [input] [Search]"** — the label and the button
   repeat each other.

## 5. Settings

1. **Broadly balanced:** "Preferences" panel left, "Send-as identities" right,
   "Calendar reminders" spanning the width below.
2. **Minor asymmetry:** the right column's heading has no panel border while its
   child panel does, unlike the left column where the legend sits on the panel
   border.
3. **Redundant "Back to mail".**

## 6. Filters

1. **The populated design could not be judged.** The surface shows the
   environmental error state ("The filter server could not be reached" — there is
   no ManageSieve in this VM).
2. **Redundant "Back to mail".**

## 7. Compose

1. **Three field widths in one form:** To/Cc/Bcc are ~480px, Subject and Message
   span ~1100px.
2. **The action row is below the fold.** The Message textarea runs to the bottom
   of the viewport and is cut by the footer; Send / Save draft / Cancel sit below
   the fold at 1440×900, so sending requires scrolling.
3. **Redundant "Back to mail"**; **"INBOX" duplicated** in the sidebar as in §1.

---

## Cross-cutting

1. **"Back to mail" renders on six surfaces** — calendar, contacts, settings,
   filters, compose, search — and is redundant now that the app bar carries Mail.
2. **"INBOX" is duplicated on every surface that renders the mail shell.**
3. **Wide toolbars with controls pushed to opposite edges read as disconnected**
   (the calendar toolbar; formerly the mailbox band).
4. **Control idioms differ for equivalent actions:** filled button vs bare link
   vs labelled non-`.field` input vs pills.

## Already fixed during the review, for the record

- The mailbox band was removed at `62158cd`.
- The month grid no longer stretches and its `thead` can no longer absorb surplus
  (same commit).
- The event form is centred at `b2ae3d4`.

## Known and registered separately

The "All day" checkbox inside the event form is centred inside its `.field` row
because `.field` is a column flex with no `align-items`, so the default `stretch`
centres a replaced element. The fix belongs in `.field`, not in a calendar rule;
it is tracked on its own and is not part of this triage. **This paragraph's
mechanism is incomplete — see the second pass below**, which also records that
the box is now fixed.

## Second pass — phone, message view, and two corrections

**Read in this pass:** the three captures the first pass listed as unread — the
mailbox and the month view at 390×844, and the message view at 1440×900. The
code was re-read at `8c91f02` (`fix: align a checkbox to its field's leading
edge`), which landed between the first pass and this one.

**Why a second section rather than edits above:** four of the statements the
first pass made about these surfaces turned out to be wrong or incomplete, and a
triage that quietly rewrites its own record teaches the next reader nothing. The
corrections are written here, next to the finding each one changes.

### Mailbox at 390×844 (`/tmp/tri-390-mail.png`)

1. **The app bar's five destinations are the smallest targets on the screen.**
   Mail / Calendar / Contacts / Settings / the account are inline text roughly
   20px tall. The only 44px target on the bar is the account glyph, so the
   primary navigation — the one control a phone user reaches for on every
   screen — is the hardest thing on the bar to hit.
2. **The folder list becomes a horizontal chip strip that clips "Drafts"
   mid-word.** There is no fade, no scroll cue, and nothing to suggest the strip
   scrolls: the cut word reads as a rendering fault rather than as an
   affordance.
3. **"Options" — the filter disclosure — sits alone on its own row**, a bordered
   box with nothing beside it, reading as a stray control rather than as the
   head of a section.
4. **The filter input is squeezed to roughly 250px** between two 44px glyph
   buttons, and truncates its placeholder. At 390 the row spends its width on
   two icon buttons and gives what is left to the field that needs it most.
5. **"INBOX" is printed twice again** — the `h1` plus the selected chip — so
   the duplication recorded in §1.1 survives the phone layout in its new form.

### Month at 390×844 (`/tmp/tri-390-calendar-month.png`)

1. **It collapses to one day per row, which is the right call** — and then six
   rows of chrome stand above it. The list does not begin until about y=285, a
   third of the viewport, before a single date is visible.
2. **Every day row carries a "+" add affordance**, so roughly 35 plus signs run
   down the page as noise at equal weight to the dates themselves.
3. **The "Today" row is outlined in a way that reads as a permanent focus
   ring** rather than as a date highlight — it looks like the row the keyboard
   happens to be on, not like today.

### Message view at 1440×900 (`/tmp/tri-1440-message.png`)

**Correction — the assistant first suspected a composition divergence here, and
there is none.** Three statements, so the next reader does not repeat the
suspicion:

- **There is no `/mail/messages/{id}` route.** The detail route is
  `GET /mail/message?uid=N` (`internal/server/routes.go:71-72`).
- **The route is covered by the 2.0 invariant.**
  `composition_internal_test.go:176-180` registers it with `chromeRequired` and
  no `diverges` entry, and it renders through `messageShell` → `mailShell` →
  `ChromeFull` (`internal/server/actions.go:234-249`, `internal/web/render.go:170`).
- **The apparently missing app bar is a scroll artefact, not a defect.** At
  capture time `scrollY=65`; `.app-bar` is `position: static` and 53px tall, so
  it sat entirely above the viewport and the `h1` rendered at y=9 (74−65). Both
  entry paths — a real hit-tested click, and a direct URL load at `scrollY=0` —
  put exactly one `header.app-bar` in the DOM at `top: 0`. Verified; it is not
  listed as a defect.

**The real finding underneath it, which is a defect:**

1. **Opening a message does not reset or reposition scroll.** The document stays
   at its previous offset — `scrollY=65` after the click — so the app bar and the
   message's own header can be above the fold the moment the pane swaps. The
   artefact above is how this surfaced.

**Open design question for the operator, not decided:** whether the app bar
should be sticky at all, given that it scrolls away on every surface.

**Ordinary observations that stand:**

2. **The body frame is a large empty bordered box** for an empty message — the
   frame is drawn whether or not there is anything to put in it.
3. **Eight actions sit in one row**, and only Reply / Reply all / Forward carry
   glyphs; the other five are text-only at the same size.

### Checkbox — fixed at `8c91f02`, with the mechanism corrected

**Fixed at `8c91f02`** (`fix: align a checkbox to its field's leading edge`).
The first pass's note under "Known and registered separately" implies the box
was centred inside the field row; the mechanism was different and is worth
restating, because it is the part that generalises:

- **The checkbox does stretch with the column flex.** Its element box filled the
  480px row at 473px wide (x 503–976) while still 13px tall.
- **Chromium paints the native indicator in the CENTRE of that oversized control
  box** — indicator ink at x 733–745 against a field centre of 739. A 400px-wide
  box put the indicator at centre 702.5 against a box centre of 703. What was
  off the edge was the ink, not the element.
- **`align-self: start` on the control stops the stretch**, giving a 13px box at
  x 503.

**Residual, as an open design question:** the box still sits 4px in from the
field's leading edge because of the platform's default checkbox margin. It
aligns to the field edge, not to the label's ink.

### Harness correction

The first pass's backlog note that "smoke selectors still query `.mail-band`"
was **wrong**, so no harness work is owed for it:

- `tools/browser-smoke/cmd/smoke/main.go:2274` counts `.mail-band`
  **deliberately, as a deleted-name canary**, and `:2417` fails if that count is
  non-zero — the count is the assertion, not a stale selector.
- The row itself is targeted through `.list-controls` (`:2243`), including the
  `inPane`, `aboveList` and paint checks.

---

## Still not reviewed

The three captures above have now been read. These two have not:

- the two full-page captures — `/tmp/tri-full-1440-mail.png`,
  `/tmp/tri-full-1440-calendar-month.png`

These remain **unread**. The sweep is less incomplete than the first pass said,
but a reader should still not assume it is finished.

---

## Decisions

The operator reviewed the findings above one at a time and ruled on eleven of
them. Each subsection below is one surface: the decision first, then the
rejection where an alternative was seriously considered and turned down. These
rulings — not the findings — are the specification for the next round of work.
Where a ruling supersedes a finding, the finding stays as written; the decision
is what the code follows.

### 1. Mailbox control row — one control language (§1.2–§1.4)

The row speaks a single idiom per kind of thing. Compose stays a filled primary
button. Search becomes a secondary outline button instead of a bare text link.
The filter keeps its field but drops the inline "Filter" label in favour of a
placeholder. The three toggles become pills carrying `aria-pressed` with no
native checkbox inside, so each reads as one control rather than a box inside a
border.

**Rejected:** fixing only the pills — that leaves four idioms in the row and
settles only the least visible one. Also **rejected:** splitting actions from
filters into two rows — it buys uniformity at the cost of losing Compose from
the list view, which is where it is most useful.

### 2. Mailbox list top edge (§1.5–§1.6)

The list gets a visible top edge: a hairline rule under the control row, a quiet
"N messages" caption on its own line, and a second rule below the caption. The
quota line disappears entirely when the server reports no quota, rather than
saying "Quota unavailable".

**Rejected:** rewording the quota into a sentence about storage — it keeps
developer phrasing on the page and still shows a line that says nothing.

### 3. Calendar chrome — five rows to two (§2.1–§2.3)

The calendar chrome collapses to two rows. Row one: the Calendar title on the
left, `+ New event` on the right. Row two: `Prev / Today / Next`, then the
period ("December 2026"), then the four view links pushed right. The
`Show calendar` checkbox leaves the page and becomes a display preference in
Settings, where the other display options already live.

**Rejected:** keeping `Show calendar` on the calendar as a small toggle in row
two — it is a preference, not a per-visit control, and it keeps a third
idiom in the chrome. Also **rejected:** moving only the `+ New event` button —
row one would still hold a lone title and the row count would not change.

### 4. Search — align heading and form (§3.2–§3.3)

The heading becomes centred with the form panel so heading and form agree on
alignment, while the results panel keeps the full pane width.

**Rejected:** one left-aligned column at the form measure (the shape Settings
and Contacts use) — a results list wants the pane's width, and constraining it
to the form measure would narrow every hit. Also **rejected:** dropping the
heading entirely — the page then has no name, and the form alone is a weaker
landmark than a heading above it.

### 5. Contacts — one column (§4.1)

The page becomes one stacked column at full width: the search row, then the
form, then the list beneath it. No second column, so no empty column to
balance.

**Rejected:** keeping two columns with an improved empty state — it keeps the
unbalanced shape and only dresses it. Also **rejected:** keeping the current
order — the list is what the page is about, and it cannot lead from a column
that does not exist.

### 6. Compose — one measure, actions at the top (§7.1–§7.2)

Every field takes the form's measure, so the form has one left edge down the
page. Send, Save draft and Discard move up beside the "New message" title, top
right, so they stay reachable whatever the length of the body.

**Rejected:** one measure with the actions left at the bottom — Send still falls
below the fold at 1440×900, which is the defect being fixed. Also **rejected:**
keeping the current three widths — the uneven measures are the reason the form
reads as unfinished.

### 7. Message view — actions tiered, body frame sized (§"Message view at 1440×900" 2–3)

Reply, Reply all and Forward stay visible with their glyphs. Flag, Reply later,
Set aside and Lighten this message move behind a `More` disclosure beside them.
Delete stays outside the disclosure at the far right, because hiding a
destructive action is worse than showing it slightly prominently. Separately,
the body frame sizes to its content up to a maximum instead of filling a fixed
height, so an empty message is not a large empty box.

**Ruling 11 is the body-frame half of this ruling**, recorded here rather than
as a twelfth surface.

**Rejected:** hiding Delete in the disclosure with the secondary actions — a
destructive action that must be hunted for is the one an impatient reader
mis-clicks.

### 8. Phone mailbox (§"Mailbox at 390×844" 2–4)

The folder strip scrolls horizontally with a mask that fades at the edge, so a
clipped label reads as "more this way", and snaps so a chip is never left
half-shown. The filter field takes its own full-width row under the two glyph
buttons, and the toggle disclosure is renamed and sits at the right end of that
row instead of alone on the next one.

**Rejected:** a native folder select below 48rem — it introduces a second
folder-navigation pattern that exists at one breakpoint only, so the phone and
the desktop stop teaching the same model. Also **rejected:** wrapping the chips
onto a second row — it pushes the list, already below a third of the viewport,
further down.

### 9. Phone month (§"Month at 390×844" 2–3)

The per-day `+` affordance disappears below 48rem; the header's `+ New event` is
the affordance. Today is marked with a filled accent date chip rather than an
outline, which currently reads as a stuck focus ring.

**Rejected:** keeping `+` only on the Today row — a single exception in a list
of equal rows reads as an inconsistency, not as a pattern.

### 10. Settings (§5.2)

The right column's heading gains the same panel border treatment as the left
column's legend panel, so the two columns are drawn by the same rule.

### State at the time of the decisions

Two fixes from the earlier small-item list had already landed when these
rulings were made:

- `8cac10a` — the mailbox `h1` is now visually hidden rather than painted. It
  is still the page's only `h1` and still the source for `aria-labelledby`.
- `acc6726` — `.section-back` is removed from search, calendar, settings,
  contacts, filters and compose, having verified that none of them was a
  sibling-list link the app bar cannot reach.

One item from that same list is still outstanding: the app bar's five
destination links are about 20px tall at 390 while only the account glyph is
44px. Bringing them to 44px must not wrap the bar to two rows or change its
61px height — the target size and the bar's geometry are both constraints, and
neither may be traded for the other.
