# Release notes — v1.2

**Design-language release.** Nothing about mail, calendar, filters or storage changed. What
changed is how the app looks, how it behaves on a phone, and what it tells assistive
technology — plus the machinery that keeps those three from drifting back.

## The short version

The UI review of v1.0 measured the running app instead of reading it: around forty rendered
pages across light and dark, desktop and phone, with WCAG contrast computed for every token
pair. It found that the palette was *not* the problem — every text pair already passed — and
that the real defects were structural: the app was unusable at 390 px, announcements died with
the fragment that produced them, deleting anything was a single unguarded click, and inputs and
buttons had no styling at all.

ADR-0016 records the direction that followed. Dark shipped first on the `v1.1` branch; v1.2
adds everything else.

## What is different

**Both themes are everforest.** Dark is the design language, light is its daylight counterpart,
and both are pinned to the `medium` step. Where a raw everforest colour fails the text contrast
minimum — which is most of the light accents, at 2.1–3.1:1 on their own background — the hue
is preserved and only the lightness moves. Five tokens are fitted this way in each theme, and
`DESIGN.md` states the rule instead of listing the exceptions.

**Controls are part of the palette.** At v1.0 `static/app.css` had no rule for `input`,
`select`, `textarea` or `button`, so every control was browser chrome: `#3b3b3b` fields and
`#6b6b6b` buttons on a `#1d2127` page. One shared block now paints them from
`--control-bg`, `--border-control`, `--surface-muted` and `--text` in both themes.

**Phones get a real layout.** A one-row bar keeps Compose visible and puts the rest behind a
native `<details>` menu; search is one field with a filters disclosure; folders become a
horizontal strip; the message list becomes two-line cards with an unread dot; `Size` and
`Flags` are gone from both the list and search results. No new JavaScript framework, no new
build step, and the desktop bar is unchanged.

**The palette is now tested.** `TestAppCSSTokenContrast` parses both `:root` blocks out of the
stylesheet *as served* and asserts an explicit role table: seven text pairs at 4.5:1,
`--border-control` at 3.0:1, `--border` as the single documented decorative exemption. A pair
whose token is absent from a palette is skipped — which is what lets the light theme not need
dark-only tokens — but every token named by the table must exist in at least one palette, so a
typo fails instead of being skipped. `TestDesignMDMatchesAppCSS` fails if `DESIGN.md` drifts
from the dark block.

**Announcements survive the swap.** The app already carried 18 `role="status"` and 14
`role="alert"` nodes; every one of them was inserted by the swap that produced it, so there was
no region that existed *before* the content changed. Two persistent regions in the shell now
receive whatever a fragment announces, and clear on the next request.

**Destructive actions ask first.** Deleting a message, a contact, or a send-as identity now
goes through a server-rendered confirmation view. The controls are ordinary links, so the flow
still works with JavaScript disabled — and the confirmation never renders a message body.

**Errors point at their field.** Where the server knows which input failed, the error carries
`aria-describedby` and the field carries `aria-invalid`; where the input lives outside the
fragment that carries the error (compose recipients, search dates) a small opt-in mapping
reflects the attributes and removes them again when the error goes. The login form keeps one
generic error on purpose: per-field markup there would become a username oracle.

**A malformed search date is reported.** It used to be treated as "no filter", so a typo
returned *unfiltered* results in silence.

## What was deliberately not done

- `theme-color`, `manifest.webmanifest` and the three PNG icons still hardcode `#2b6cb0`.
  PWA chrome therefore does not match dark. A brand mark is a design decision, not a token swap.
- The four surface rewrites from the review (message view, compose, settings, calendar) are not
  in this release. They are specified in the review and planned as phase C.
- On phones the message table's headers leave the accessibility tree. The rows describe
  themselves (sender, date, subject) and are positioned by grid areas, so the loss is small;
  a visually-hidden `thead` interacts badly with a table restyled into blocks.
- No `aria-busy`: a busy region makes several screen readers suppress the very announcements
  this release adds.

## An honest note on the review

Three of the review's own findings were wrong or overstated, and ADR-0016 now says so:

- **"Control borders fail WCAG 1.4.11 at 1.55:1" — retracted.** The app drew no control border
  at all; browser chrome did, and it measures 3.38:1 against the panel. The real defect was
  larger than the finding: controls were outside the token system entirely.
- **"No live regions anywhere" — restated.** 32 `role=status`/`role=alert` nodes existed. What
  was missing was persistence, which is a different ticket.
- **"Focus dies on every swap" — narrowed.** htmx 4 restores focus to an element whose `id`
  survives the swap; only triggers inside the replaced fragment lost it.

The review document keeps its original text. What a review got wrong is more useful than a
review that was quietly edited.

## Upgrading

There is nothing to do. No config key, route, schema or storage behaviour changed. A deployment
on v1.0.x or v1.1 picks up the new assets with the binary; both themes follow
`prefers-color-scheme` exactly as before, and the app still ships no npm dependency and no
front-end build step.
