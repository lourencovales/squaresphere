# UI review + everforest plan

**Scope:** `v1.0` @ `38ba903`. Review only — no product code was changed.
**Requested target palette:** [`sainnhe/everforest`](https://github.com/sainnhe/everforest) @ `85a86eb` (MIT).

## How this was reviewed

Rendered evidence, not code reading alone:

- The app was run locally (SQLite backend, `test1` seeded with the 50-message fixture
  corpus) and driven with `chrome-headless-shell` via chromedp over CDP.
- **24 full-page screenshots**: 8 surfaces (mail, opened message, compose, settings,
  calendar, contacts, help, filters) × {light, dark} × {1440×900 desktop, 390×844 mobile}.
  Two more were attempted — an empty `\Trash` folder and an empty search — and failed
  to capture (the folder selector did not match); those two states are **not** reviewed.
- **Palette previews**: the everforest mapping below was applied to the running app by
  injecting an override `<style>` after load, so the paletted screenshots are the real
  app, not a mock. Evidence kept outside the repo:
  `/tmp/shots/out/base/` (current palette, 16 shots) and `/tmp/shots/out/` (everforest
  preview, desktop light + dark). Both from a throwaway copy of `tools/browser-smoke`:
  `./shots -out <dir> [-css <override.css>] -only light:desktop,light:mobile`.
- **Contrast maths**: WCAG 2.1 relative luminance over the tokens in `static/app.css` and
  over the everforest palette (`/tmp/pal/contrast.py`). Adjustments preserve hue/chroma in
  OKLab and move lightness only.

Not verified, and out of scope for this pass: screen readers, 200 %/400 % zoom, forced-colors
mode, Firefox/Safari rendering, print, RTL, and the realtime long-poll under load.

## The current UI in one paragraph

One server-rendered shell (`templates/base.html`) with an app bar of 8 equal-weight
links, a permanently open 6-field search form, and a two-pane grid (folder pane +
content pane) that collapses to one column at `48rem`. Every surface is a partial
swapped into `#mail-pane`. The token layer is 11 colours + one radius, both themes,
and it is *measurably* accessible for text: text/surface 16.6:1 light and 13.4:1 dark,
muted 6.0/7.1, accent 7.2/6.5, danger 7.4/7.9, focus ring 5.0/9.1. The problems are
not "wrong colours" — they are hierarchy, structure, mobile behaviour, and the
absence of an interaction-state layer.

---

## Findings

Severity: **P0** broken for a common use, **P1** accessibility/UX defect, **P2** craft,
**P3** hygiene.

### A. Mobile is not usable (P0)

**A1. The message table is a desktop table at 390 px.**
Evidence: `light-mobile-01-mail.png`. Five columns are kept; `From` wraps to 3–4 lines,
`Date`/`Size`/`Flags` collide and clip, rows reach ~100 px. `static/app.css:332` only
hides `td.message-size` / `td.message-flags` below `48rem` — the `<th>` cells remain,
and hiding columns was never a mobile strategy for a 5-column mail list.
*Fix:* below `48rem`, render rows as a two-line card (sender + subject on line 1,
date/preview line 2) or use `display:block` list semantics; never ship a 5-column table
at phone width.

**A2. The chrome never collapses.**
The app bar (8 items + identity + sign out) wraps into a vertical stack, and the
6-field search form stays fully expanded. Together they consume the first two screens;
the mail list starts below the fold. Date inputs (`mm/dd/yyyy`) overflow the viewport.
*Fix:* one-row app bar with primary action + overflow menu; search becomes a single
field that expands, with the 6 filters behind a disclosure.

**A3. The folder pane stacks instead of sliding.**
At phone width folders render above the list, so every folder switch costs a scroll back
down. *Fix:* drawer/inline filter control, or a `<dialog>`-hosted folder picker.

### B. Accessibility (P1)

| # | Finding | Evidence |
| --- | --- | --- |
| B1 | **No live regions anywhere.** Zero `aria-live`, `aria-busy`, or `role="status"` in all 19 partials (only a loading paragraph has `role="status"`). htmx swaps — folder switch, search, settings save, compose send — change the page silently for a screen reader. | `rg 'aria-live\|aria-busy' templates/` → no hits |
| B2 | **Swaps destroy focus.** Every action replaces `#mail-pane` internals; focus falls to `<body>`. `#main` has `tabindex="-1"` for exactly this, but nothing focuses it after a swap. | `templates/base.html:22`, `static/app.css` (`#main:focus`), no `hx-swap-focus`/focus call in `static/*.js` |
| B3 | **Expandable state unmarked.** The calendar colour filter is a bare `<input type="checkbox">` whose only label is a dot and the word "calendar" — no group name, no `aria-expanded`/`aria-controls` on any toggle-in-place control. | `light-desktop-05-calendar.png`, `templates/partials/calendar.html` |
| B4 | **Errors are not attached to fields.** `.settings-error`, `.search-error`, `.calendar-error` exist as sibling paragraphs; no `aria-describedby`/`aria-invalid` on the input that failed. | templates/partials/settings.html, search.html |
| B5 | **Border-only controls fail 3:1.** `--border`/`--surface` = **1.40** light, **1.54** dark. Every input and button whose only boundary is that border fails WCAG 1.4.11 (non-text contrast). Decorative panel borders are fine; control boundaries are not. | measured; `static/app.css` input rules |
| B6 | **Destructive action is unguarded and styled like its neighbour.** Delete sits next to Flag as an identical default button; Sign out sits in the app bar. Neither asks for confirmation. | `light-desktop-02-message.png` |
| B7 | **"Keyboard shortcuts" appears twice** — an app-bar link and a `<details>` block at the bottom of every surface. | all screenshots; `templates/base.html`/`mail.html` |

### C. Craft and hierarchy (P2)

**C1. There is no primary action.** Compose, Settings, Filters, Contacts, Calendar,
Keyboard shortcuts, the identity string and Sign out all share one visual weight, and
Compose — the thing a mail client exists for — is an outlined button indistinguishable
from Sign out. The accent is used for every link, the selected folder, and badges, so
"one accent per view" is not actually honoured.

**C2. Search owns the chrome.** Six fields + two checkboxes + a button occupy ~104 px
of a 900 px viewport, permanently, above all content. A mail client needs one query
field and a filter disclosure.

**C3. The list is a data dump.** Every row repeats "Unread" as text; size is shown on
every row although it is almost never the reason to open a message; dates are not
`tabular-nums`; unread is conveyed by weight only, with no dot marker; the table draws
vertical rules between columns (fence-post look) and the columns are spread across the
full 1440 px (Date at x≈980, Size at 1075).

**C4. The message view is a form.** `From` / `To` / `Date` stack as labels with the
value indented on the next line (`light-desktop-02-message.png`), instead of one line
per header. Actions arrive in three treatments across three lines: `Reply Reply all
Forward` as links, `Flag` and `Delete` as buttons, `Next`/`Back to list` as links. The
body measure is ~1100 px (~150 characters), far beyond a readable 60–80 ch.

**C5. Compose is the weakest screen.** Labels are inline with inputs of fixed ~190 px
width, so the form is a staircase; the `Body format` fieldset draws a full-width box
around two radios; the textarea is ~180×210 px with its label rendered *after* the
control; Send and Save draft have identical weight.

**C6. Settings uses two incompatible form idioms** on one page: labels-above with
570 px inputs for the first form, inline labels with 190 px inputs for identities.

**C7. Calendar layout has no anchor.** `‹ Prev Today Next ›` on the left, the
`Agenda Day Week Month` switcher floating mid-row, `+ New event` on the right, then a
card that ends at ~400 px leaving 60 % of the viewport empty. "Enable reminders"
competes with "+ New event" inside the empty state.

**C8. Hygiene:** `theme-color` is hardcoded `#2b6cb0` (`templates/base.html:7`) and will
not follow any palette; `letter-spacing` is modified in three rules
(`static/app.css:433,499,638`); the `z-index` values (2/5/10/100) are now documented in
`DESIGN.md` but were ad hoc; no prose `max-width` exists anywhere.

---

## D. Everforest: what the palette can and cannot do

The palette is an editor theme: 6 background steps, 7 saturated accents, 3 greys.
Measured against the roles this app needs:

**Raw accents are unusable as text in light mode.** On `bg0 #FDF6E3`:

| token | value | contrast | verdict |
| --- | --- | --- | --- |
| red | `#F85552` | 3.04 | fails 4.5 (ok for non-text) |
| orange | `#F57D26` | 2.48 | fails |
| yellow | `#DFA000` | 2.12 | fails |
| green | `#8DA101` | 2.69 | fails |
| aqua | `#35A77C` | 2.79 | fails |
| blue | `#3A94C5` | 3.13 | fails |
| purple | `#DF69BA` | 2.83 | fails |
| fg | `#5C6A72` | **5.18** | passes |
| grey2 | `#829181` | 3.08 | fails 4.5, ok for non-text |

Dark accents largely survive: on `bg1 #343F44`, orange 4.70, yellow 5.93, green 5.41,
aqua 5.11, blue 4.98, purple 4.69, fg 6.40 — only **red 3.95** falls short.

So a literal port would trade a 7.2:1 link colour for a 3.1:1 one. The way to keep the
identity is: **saturated everforest hues for non-text** (dots, calendar colours, badges,
focus ring, borders) and **hue-preserving ink variants for any role that carries text**.
Fitted by moving OKLab lightness only:

| role | everforest source | light ink | dark ink |
| --- | --- | --- | --- |
| accent (links, primary) | blue `#3A94C5` / `#7FBBB3` | `#1177A6` (4.62) | `#7FBBB3` (5.74, as-is) |
| danger | red `#F85552` / `#E67E80` | `#D22E33` (4.66) | `#F48A8C` (5.26) |
| text-muted | grey2 `#829181` / `#9DA9A0` | `#617061` (4.59) | `#9DA9A0` (5.12, as-is) |
| focus ring (non-text, 3:1) | yellow `#DFA000` / `#DBBC7F` | `#C07800` (3.28) | `#DBBC7F` (6.84, as-is) |

### Proposed mapping (validated, all pairs measured)

| role | light | dark | notes |
| --- | --- | --- | --- |
| `--bg` | `#F4F0D9` (bg1) | `#232A2E` (bg_dim) | workspace |
| `--surface` | `#FDF6E3` (bg0) | `#2D353B` (bg0) | panels |
| `--surface-muted` | `#EFEBD4` (bg2) | `#343F44` (bg1) | hover / recessed |
| `--text` | `#5C6A72` (fg) 5.18 | `#D3C6AA` (fg) 7.38 | |
| `--text-muted` | `#617061` 4.59 | `#9DA9A0` (grey2) 5.12 | fitted light |
| `--border` | `#E0DCC7` (bg4) | `#475258` (bg3) | decorative only; 1.28 / 1.55 |
| `--accent` | `#1177A6` 4.62 | `#7FBBB3` 5.74 | fitted light |
| `--accent-contrast` | `#FDF6E3` 4.62 | `#232A2E` 6.70 | |
| `--selected` | `#E9F0E9` (bg_blue) text 4.82 | `#3A515D` (bg_blue) text 4.94 | **not** `bg_visual` (pink) |
| `--danger` | `#D22E33` 4.66 | `#F48A8C` 5.26 | fitted |
| `--focus` | `#C07800` 3.28 | `#DBBC7F` 6.84 | non-text 3:1 |
| **new** `--border-control` | `#B9B49B` | `#6A7670` | ≥3:1 for input/button boundaries (B5) |

`--border` alone cannot serve both decorative rules and control boundaries; the split is
what fixes B5 without making the layout look like a wireframe.

`theme-color` must become two `<meta>` tags with `media="(prefers-color-scheme: …)"`
(`#F4F0D9` / `#232A2E`) or be dropped.

---

## Plan of action

Five phases. Each is a ticket-sized unit with its own acceptance criteria; no phase
depends on a later one.

### P0 — Accessibility floor (no visual redesign)

1. Status live region: one `role="status" aria-live="polite"` in `base.html`, one
   `role="alert"` for errors, written by the htmx `afterSwap` handler; never wrap the
   swapped fragment itself.
2. Focus after swap: on `htmx:afterSwap`, focus the swapped region's heading (or
   `#main` when the whole pane changed); keep the existing `#main[tabindex=-1]` path.
3. `aria-describedby` + `aria-invalid` on every field with an inline error
   (settings, search, compose).
4. Delete confirmation: a native `<dialog>` (or a confirm page) for message delete,
   expunge, identity delete, contact delete; no silent destructive action.
5. Calendar colour filter: `<fieldset><legend>Calendars</legend>`, checkbox with a
   text label, colour as a `::before` dot — not as the label.
6. Remove the duplicated "Keyboard shortcuts" `<details>` block (keep the app-bar link),
   or keep it only on the help surface.

**Done when:** the six items above hold on all 8 surfaces at desktop and phone widths,
verified by hand against the `fixing-accessibility` checklist (there is no axe-core in
this repo and adding npm tooling for it is a separate decision), every mutation is
announced, focus lands somewhere predictable after each swap, and Delete asks first.

### P1 — Token layer → everforest

1. Replace the 11 tokens per the table above; add `--border-control`.
2. Apply `--border-control` to inputs, buttons and any control boundary (B5).
3. Two `theme-color` metas.
4. Update `DESIGN.md` (+ `## Themes` table) — run `/skill:create-design-md`.
5. Delete the `letter-spacing` overrides (C8) or record them as intentional in DESIGN.md.

**Done when:** every text pair ≥4.5:1 and every control boundary ≥3:1 in both themes
(the table above is the checklist), and the light screenshots read as everforest rather
than "blue app with beige background". **Risk:** light accents are the whole problem —
do not let anyone pick `#8DA101` for a link.

### P2 — Shell restructure

1. App bar: primary action (Compose) + current surface + overflow menu; identity and
   sign out into the menu.
2. Search: single field, filters behind a `<details>`/popover; keep the query on the
   URL so it survives a swap.
3. Surface switcher (Mail / Calendar / Contacts / Settings) as a real nav with
   `aria-current`, not eight links in a row.

**Done when:** the first mail row is visible without scrolling at 390 px, chrome
height ≤ 1 row + 1 search row on desktop.

### P3 — Surface rewrites

- **Mail list:** drop `Size` and `Flags` columns; unread = dot + weight; `tabular-nums`
  dates; card layout below `48rem`; row hover/selected states.
- **Message view:** one-line `From`, collapsed recipients, right-aligned date; one
  action row (Reply primary, Forward/Flag secondary, Delete danger-ghost); body
  `max-width: 72ch`.
- **Compose:** two-column label/field grid or labels-above; full-width subject and
  textarea (min-height 40vh); Send primary, Save draft secondary; attachments as a
  drop zone with a file list.
- **Settings:** one form idiom; group with `fieldset`/`legend`; keep Save sticky at the
  section it saves.
- **Calendar:** one toolbar row (period nav left, view switcher center, New event
  right, per the surface's own reading order); agenda is the default; reminders folded
  into settings.

### P4 — Gates and docs

- Regenerate `DESIGN.md` from the new tokens; update `baseline-ui` with
  `--border-control` and the everforest rule (saturated hues are non-text only).
- Optional but recommended: promote the screenshot harness into
  `tools/browser-smoke/cmd/shots` (nested module, still not in CI) so before/after
  evidence is reproducible instead of living in `/tmp`.
- Add a contrast check to the quality gate: parse `static/app.css`, assert the token
  pairs from the table. That turns "the palette is accessible" into a test rather than
  a claim.

### What I would do first

1. **P1 is cheap and clarifies everything else** — 11 values, one new token, and the
   app stops looking like a generic blue SaaS product.
2. **A1/A2 (mobile)** if the app is used on a phone at all; today it is unusable, which
   is a bigger deal than any colour.
3. **B1/B2 (live regions + focus)** before any visual work, because every later phase
   adds swaps and would have to re-test them.
