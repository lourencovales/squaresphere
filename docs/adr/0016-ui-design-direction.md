# UI design direction: everforest, dark first

The UI review of v1.0 (`38ba903`, evidence in
[`.scratch/webmail-v1.1/review.md`](../../.scratch/webmail-v1.1/review.md)) found that
the interface's problem is not its colours — the text pairs all pass WCAG — but that
the design system was documented only after it was built, so hierarchy, mobile
behaviour and interaction state accumulated behind a "correct" palette. This ADR
records the direction that comes out of that review: adopt **everforest** as the
design language, ship **dark first**, and take the palette change as the first bite
rather than the whole meal.

## Context

The review was not a code read. The app was run locally (SQLite backend, the 50-message
fixture corpus seeded) and driven with `chrome-headless-shell` over CDP; roughly 24
rendered pages were captured across {light, dark} × {1440×900, 390×844}, and the
proposed palette was re-rendered by injecting an override stylesheet into the running
app. Contrast figures are WCAG 2.1 relative luminance, computed from the tokens in
`static/app.css` and from the everforest palette at commit `85a86eb` (MIT).

**The current palette is accessible.** Measured on the shipped tokens:
text/surface 16.56 light and 13.41 dark, text-muted 6.00/7.06, accent 7.23/6.50,
danger 7.36/7.91, focus ring 5.02/9.05. Nothing here is a colour failure.

**What the review did find**, in severity order:

| Severity | Finding |
| --- | --- |
| P0 | At 390 px the message list is still a 5-column table: `From` wraps to 3–4 lines, `Date`/`Size`/`Flags` collide, rows reach ~100 px, and `static/app.css:332` hides only two `<td>`s, never their `<th>`s. |
| P0 | The chrome never collapses: an 8-item app bar plus a permanently open 6-field search form consume the first two screens on a phone; date inputs overflow the viewport. |
| P1 | No live regions anywhere: zero `aria-live`/`aria-busy`/`role="status"` in all 19 partials, so every htmx swap is silent. |
| P1 | Swaps destroy focus: each action replaces `#mail-pane`; focus falls to `<body>`, and the `#main tabindex="-1"` hook is never used. |
| P1 | Errors are sibling paragraphs with no `aria-describedby`/`aria-invalid`. |
| P1 | Delete sits beside Flag as an identical button and is unguarded; Sign out sits in the app bar. |
| P1 | **Controls are outside the token system.** `static/app.css` has no rule for `input`, `select`, `textarea` or `button`, so they render UA-styled: in dark, `#3B3B3B` with a `#858585` border on a `#1D2127` page, and buttons `#6B6B6B` with a white border. |
| P2 | No primary action; the accent is spent on every link, the selected folder and badges. Search owns ~104 px permanently. The message view is a label stack with actions in three treatments and a ~150-character measure. Compose is a staircase of fixed-width inputs. Settings mixes two form idioms. The calendar's view switcher floats mid-row. |

A claim in the first draft of the review — that control borders fail WCAG 1.4.11 at
1.55:1 — was **wrong** and is retracted here: the app draws no control borders at all,
and Chrome's UA border measures 3.38:1 against an everforest panel. `--border`'s 1.55 is
only ever used on panels, table cells, fieldsets, `kbd` and the message iframe, which are
decorative.

**The palette that was asked for cannot be ported literally.** On `bg0 #FDF6E3`, every
raw everforest *light* accent measures 2.1–3.1:1 (red 3.04, orange 2.48, yellow 2.12,
green 2.69, aqua 2.79, blue 3.13, purple 2.83) — a literal port would replace a 7.23:1
link with a 3.13:1 one. Dark is nearly usable as-is: on `bg1 #343F44`, orange 4.70,
yellow 5.93, green 5.41, aqua 5.11, blue 4.98, purple 4.69, `fg` 6.40 — only red fails,
at 3.95.

## Decision

The direction, in ten parts:

1. **Adopt everforest `dark`/`medium` as the design language.** `medium` is pinned: the
   `hard`/`soft` ladders differ by a few hex points and mixing steps would silently break
   the measured pairs.
2. **Dark ships first.** The light palette keeps today's blue, untouched, and gets its
   own ticket where every accent needs a hue-preserved ink variant (see Context).
3. **Accent is everforest blue `#7FBBB3`** (5.74:1 on the panel). Green `#A7C080` is
   reserved as the positive/active marker instead of competing with every message link.
4. **Fitted inks are permitted where the raw palette fails for text**, hue preserved in
   OKLab, lightness moved only. In dark that is exactly one token: `--danger: #F48A8C`
   (5.26), while literal red `#E67E80` remains available for dots, borders and icons.
5. **Surface ladder** `bg_dim #232A2E` / `bg0 #2D353B` / `bg1 #343F44` for
   `--bg` / `--surface` / `--surface-muted`: the workspace recedes, panels read raised.
6. **Controls join the palette, in dark only.** One dark-scoped rule block styles
   `input`/`select`/`textarea` with `--control-bg #232A2E`, `--border-control #859289`
   and `--text-muted` placeholders, and buttons with `--surface-muted` plus the same
   border; the primary button keeps the accent. Because every rule is inside
   `prefers-color-scheme: dark`, the light theme renders byte-identically and the two new
   tokens do not need light-block counterparts.
7. **`--border-control` (everforest `grey1`, 3.84:1 on panel, 4.49:1 on workspace) is
   the control boundary; `--border` stays the decorative separator at 1.55** and keeps
   its existing 12 call sites.
8. **`theme-color`, `manifest.webmanifest` and the PNG icons stay as they are**
   (`#2b6cb0`). PWA chrome will visibly mismatch dark until a branding ticket; that is a
   deliberate deferral, not an oversight. **Resolved in v1.4**: both documents carry an
   un-scoped dark `--bg` `theme-color` plus a `media="(prefers-color-scheme: light)"`
   override, the manifest takes `#232A2E` for `background_color` and `theme_color` (one
   value cannot follow the OS), and the icons keep their shipped geometry with the tile
   recoloured to `--surface` and the envelope to `--text`.
9. **`DESIGN.md` becomes dark-normative**, with the `## Themes` table carrying today's
   light values labelled legacy.
10. **The review's other findings are prerequisites, not styling polish.** Mobile
    layout, live regions, focus-after-swap, error association, delete confirmation and
    the P2 surface rewrites are recorded here as the direction's remaining work and
    ticketed separately; no palette work may be used to argue they are cosmetic.

## Consequences

- **The two themes look like different products for one release.** Accepted: it buys a
  dark theme that is finished rather than two that are half fitted. `DESIGN.md` says so
  explicitly so a reader does not mistake it for drift.
- **The palette is now a documented contract with measured values.** The table in the
  v1.1 ticket is the acceptance criterion. There is no automated gate yet — a follow-up
  ticket parses `static/app.css` and asserts the pairs, at which point the numbers stop
  being prose.
- **Only `static/app.css`'s dark block and a new dark-scoped control block change**, plus
  the two new tokens. No layout, typography, component or template change rides along;
  the token swap does not fix hierarchy, and pretending otherwise would hide the P2 work.
- **Calendar event colours remain external.** Every dot is `--dot: {{.Color}}` fed from
  CalDAV, so user-chosen event colours will sit next to everforest unfiltered until
  someone decides whether they should be remapped.
- **`--selected: #3A515D`** keeps the selected-folder text at 4.94:1 because
  `.folder-link` paints `--text`, not `--accent`. If a future surface fills a selected
  row that contains accent-coloured links, the accent drops to 3.84 on that fill and the
  row needs the bar-plus-tint treatment instead.
- **Everforest's semantics are borrowed, not obeyed.** Its green means "strings", its
  blue "identifiers"; this app uses blue for links. The mapping is recorded rather than
  discovered later.

## Alternatives considered

- **Port the palette literally.** Rejected: every light accent fails 4.5:1, and dark red
  fails at 3.95 — the theme would ship with a documented accessibility exception for the
  error state.
- **Convert both themes at once.** Rejected for sequencing, not for merit: the light
  palette needs six fitted inks, and doing it in the same ticket would have doubled the
  diff and blurred which theme the review's evidence supports.
- **Keep the palette, fix only hierarchy and mobile.** Rejected by the requester: the
  visual identity is the goal, and the palette swap is the cheapest step that also makes
  the review's structural work visible.
- **Add an in-app theme switcher while converting.** Rejected: the app deliberately has
  none — `prefers-color-scheme` and the `color-scheme` meta do the work with no
  JavaScript — and adding one would create a second source of theme truth.

## Follow-ups

| Item | Position |
| --- | --- |
| Light palette → everforest, with fitted inks | Next ticket; the fits for accent/danger/muted/focus are already measured |
| Automated contrast gate over `static/app.css` | Deferred once, deliberately; the ADR keeps the table as the interim contract |
| Mobile list + collapsing chrome (P0) | Prerequisite work, not palette work |
| Live regions, focus-after-swap, error association (P1) | Prerequisite work |
| Delete/Sign out confirmation and danger affordances (P1) | Prerequisite work |
| Message/compose/settings/calendar rewrites (P2) | The review records the specific defects; each is its own ticket |
| `theme-color`, manifest, icon marks | Branding ticket; shipped in v1.4 — dual `theme-color`, a dark-value manifest, and the original mark recoloured from `#2b6cb0` to the everforest surface/text pair |

## Corrections from implementation

The v1.0 review (`.scratch/webmail-v1.1/review.md`) keeps its original text: what it got
wrong is part of the record. Three of its findings were wrong or imprecise, and the v1.2
accessibility and palette work built to the measured version rather than the review's
wording.

**B5, "border-only controls fail WCAG 1.4.11 at 1.55:1" — retracted.** The finding assumed
the app drew a control border from `--border`. It drew none: at v1.0 `static/app.css` had no
rule for `input`, `select`, `textarea` or `button` at all, so every control rendered as
browser chrome, and Chrome's UA border measures 3.38:1 against an everforest panel.
`--border`'s 1.55 is only ever used on panels, table cells, fieldsets, `kbd` and the message
iframe, which are decorative. The real defect was that controls carried no styling at all,
which is what decision 6 — a `--border-control` boundary and a `--control-bg` fill — was for.
**Lives in:** the Context section above, and `DESIGN.md`.

**B1, "no live regions anywhere" — restated.** The finding counted zero
`aria-live`/`aria-busy`/`role="status"` nodes. That was true of v1.0 and is no longer true:
`templates/` carries 18 `role="status"` and 14 `role="alert"` nodes across 12 files in this
tree. What is missing is not the attribute but a region that exists *before* the content
changes — an in-fragment status node is silent when the swap inserts it, and a swap that
replaces the region removes it. **Lives in:** v1.2 ticket `04-accessibility.md`, which adds
two persistent regions in `base.html` and mirrors swapped status text into them, instead of
adding more attributes to more fragments.

**B2, "swaps destroy focus" — narrowed.** The finding implies that every htmx swap drops
focus. htmx 4 restores focus to an element whose `id` survives the swap (see
`static/htmx.min.js`, the focus-restore path), so focus is lost only where the *trigger*
sits inside the replaced fragment: the pager links, settings save and the filters.
**Lives in:** the v1.2 plan's corrected scope, and ticket `04`, which measures those cases
and fixes them rather than adding a global after-swap hook.

Decisions 6 and 9 above are superseded, not corrected: light joined the palette in v1.2
(`DESIGN.md`, `## Themes`), so controls are painted from tokens in both themes and light is
no longer the legacy blue this ADR described.
