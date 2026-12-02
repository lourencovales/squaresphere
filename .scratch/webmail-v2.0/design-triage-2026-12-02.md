# Design triage, 2026-12-02 — every surface, from screenshots

**Reviewed at:** `b2ae3d4` (`calendar: centre the event form on its measure`),
with the two earlier fixes from the same review already in: `62158cd`
(`calendar: stop the month grid stretching to fill the window`) and `b2ae3d4`.

**How the screenshots were produced:** a HEAD build served on
`127.0.0.1:8086`; captures at a 1440×900 viewport (`/tmp/tri-1440-*.png`), a
390×844 viewport (`/tmp/tri-390-*.png`), and two full-page captures
(`/tmp/tri-full-1440-mail.png`, `/tmp/tri-full-1440-calendar-month.png`). The
app under evaluation also runs on `127.0.0.1:8080`.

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
it is tracked on its own and is not part of this triage.

## Not yet reviewed

Screenshots exist for these, but nobody has looked at them:

- message view at 1440 — `/tmp/tri-1440-message.png`
- mailbox at 390 — `/tmp/tri-390-mail.png`
- month view at 390 — `/tmp/tri-390-calendar-month.png`
- the two full-page captures — `/tmp/tri-full-1440-mail.png`,
  `/tmp/tri-full-1440-calendar-month.png`

These are **unread**. The sweep above is therefore not complete, and a reader
should not assume it is.
