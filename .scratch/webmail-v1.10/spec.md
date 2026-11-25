# v1.10: Page-shell grammar and the field primitive

**Status:** resolved

**Goal:** stop every surface from inventing its own page anatomy. Define **one
page-shell grammar** (title scale, back-nav placement, panel chrome, content
measure, footer position) and **one field primitive**, then apply them to every
route — so the UI reads as one product at 1440, 3072 and 390 CSS px instead of
eight forms that each made a different local decision.

**Evidence:** four artefacts in `.scratch/ui-audit/`, in decreasing authority:

1. `visual-desktop.md` and `visual-phone.md` — pixel-measured audits of the
   phase-0 baseline PNGs (`phase0-shots/`, HEAD `50f6856`). These decide the
   verdicts.
2. `phase0-shots/MANIFEST.md` — what the baseline contains, what it does not,
   and the tool failure that keeps the reader view out of it.
3. The static CSS audit (`papercuts.md`, 39 items) — a **hypothesis set**, not
   fact: six of its claims are refuted by the pixels. Where the two disagree,
   the pixels win.
4. `governance.md` — cited in the audit for what is machine-pinned in
   `internal/server/*_css_test.go`, what is aspirational prose, and the CI
   `paths-ignore` hole; **absent from this checkout** (only
   `version-and-format.md`, `visual-desktop.md`, `visual-phone.md` and
   `phase0-shots/` are present), so it is not a source this phase can be
   verified against. Ticket 11 records the absence.

## The diagnosis

The colour and token layer is healthy and in fact the only part that is
enforced: both palettes pass `TestAppCSSTokenContrast`, DESIGN.md's colours are
bijective with the dark `:root`, and the layout grammar's 16 literals are pinned
by substring. What is broken is **composition**. Each surface picks its own
title size (22px ink on Settings/Contacts/Filters, 13px on Search/Calendar), its
own panel chrome (every form surface boxes itself except compose), its own label
placement (four `.field` implementations plus two 7rem-label-column grids), its
own field width and its own footer position (the footer sits in normal flow, so
short pages end in a 388–552px void). And that drift was invisible to the test
suite because **the whole `*_css_test.go` gate is negative assertions** — "this
rule has no box-shadow". Nothing requires a page to *have* the primitives, so
nothing catches a surface that omits them.

The secondary defects (state styling, phone density, message-row legibility,
filters' contradictory states, calendar desktop cells) are consequences of the
same gap: no primitive exists, so each site improvises.

## Refuted claims

Measured against the phase-0 PNGs. Recorded here so no future reader
re-litigates them, and so `papercuts.md` is never again read as a work list.

1. **"Filters renders Activate as a button and Delete as a bare link."**
   Refuted: both render as the same bordered button (~89×34 and ~74×34, same
   border, radius, height, 11px apart). The bare-link-among-boxes defect is real
   but it lives in a *different* row — `Check & save` / `Check` boxed beside a
   bare `Revert` link.
2. **"The calendar colour dot hangs below the baseline."** Refuted: measured on a
   Thursday event, the dot is 11px tall at y 894–904 against text baseline 904 —
   the dot is centred on the line.
3. **"Empty states are bare paragraphs with no panel."** Refuted: the empty
   search state is inside a bordered panel (x 552–1379, y 68–138). The real
   defect is the padding — ~10px from the left border against ~25px above and
   below, so the text hugs the left edge of its own box.
4. **"The settings identity row has no gap and no baseline alignment."**
   Refuted: ~10px gap, baselines coincide within 1px. The real defect is the
   affordance mismatch — a boxed button beside a bare underlined link.
5. **"Field-label type size visibly differs between settings, contacts and
   filters."** Refuted: 11px cap height on all four surfaces measured, same
   size, weight and colour. The labels differ in *placement*, not type.
6. **"The 5rem month cell silently clips a busy day at phone width."** Refuted at
   390px: the grid collapses to a stacked single column with `height: auto`, so
   empty days are ~41px rows and the busy day grows to fit all ten events. No
   clipping, so no "+N more" is needed *at that width*. The cell is still a
   desktop defect (ticket 09).

## Scope decisions

- **Phase 1 is the page shell plus the field primitive** (maintainer decision).
  Not a papercut sweep and not shell-last: the primitives come first, and the
  surfaces are then rewritten to consume them.
- **The footer is pinned to the viewport bottom** (accepted design decision,
  recorded, not re-opened): a sticky bottom band on every page so a short page
  never leaves a void, with tall pages scrolling normally beneath it. The
  motivating measurements are contacts **388px**, search **529px**, login
  **552px** of blank page below the chrome, plus login's card sitting top-anchored
  at y 31 rather than vertically centred.
- **The reader view is out of scope for visual review** until
  `cmd/shots -pages compose-reply` is fixed. The `.message-link` click issues no
  request, the 60s per-capture timeout fires, and `exit 3` aborts the run, so
  the message frame, action row and thread view have **no screenshots at all**.
  Ticket 12 caps the tool; until it lands, reader tickets cannot be visually
  accepted and must be pinned structurally instead.
- **No interaction state is in the baseline.** No hover, focus, keyboard cursor,
  selected row, open menu, dialog, toast, loading skeleton, empty mailbox or
  error state was captured (the filters notice is the one error surface
  present). Ticket 06 therefore cannot be verified by comparison — it is
  verified by rendered capture at named viewports with the state forced, or by
  structural test.
- **`papercuts.md` is a hypothesis set.** Six of its claims are refuted above;
  the remaining items are distributed to the ticket that owns the surface, not
  swept in one pass. Where an item is bound to a file:line that a ticket
  rewrites, the ticket is authoritative over the audit.
- **`docs/blueprint.json` is the plan of record**; `docs/BLUEPRINT.md` is
  generated by `scripts/render-blueprint.py` and is never hand-edited.

## Out of scope

- Colour, palette, contrast, elevation: enforced and healthy, untouched.
- The layout grammar's token values (`--shell-measure`, `--space-*`,
  `--control-height`, the pane tokens): pinned by
  `layout_grammar_css_test.go`, not re-opened. Tickets change what *consumes*
  them, not what they are.
- Motion, animation, custom fonts, GPU work.
- Any route, handler, CSRF or htmx-behaviour change beyond what a ticket names
  explicitly (the filters state ticket is the one possible server touch — see
  Open questions).
- Server-side data work: snippets, threading, search indexing.
- The `manageSieve`-unavailable filter fixture: the reference dev server has no
  ManageSieve on :4190, so filters' populated state stays unreviewable.
- Making the browser-smoke lane part of CI (deliberate, `docs/frontend.md`).

## Tickets

| # | Ticket | Intent (one line) | File targets | Blocked by |
|---|--------|-------------------|--------------|------------|
| 01 | Page shell grammar | One title scale, one back-nav placement, one panel chrome on every form surface, one content measure — applied to all eight routes. | `static/app.css`, `templates/base.html`, `templates/partials/{search-page,calendar,compose,settings,contacts,filters,login,mail}.html` | — |
| 02 | `.field` primitive | Replace the four field implementations, the two 7rem label-column grids and `.search-field` with one `.field` (+ `.field--wide`), killing compose's 128px in-form label drift. | `static/app.css`, `templates/partials/{compose,calendar,settings,contacts,filters,search,login}.html` | 01 |
| 03 | Pinned footer | Pin the mode bar + connectivity strip to the viewport bottom as an accepted decision, closing the measured 388/529/552px voids. | `templates/base.html`, `static/app.css`, `templates/partials/mode-bar.html` | 01 |
| 04 | Phone density | Reclaim the 345px (41% of 844px) of chrome above row 1, chiefly the ~110px filter card whose 44px input duplicates search; raise reachable rows from ~11 of 50. | `static/app.css`, `templates/partials/{mail,message-list,search-page}.html` | 01, 02 |
| 05 | Message-row legibility at 390px | Widen/relane sender and subject so both stop ellipsising, give rows a separator or alternating tone, and stop reserving a permanent 20px attachment slot. | `static/app.css`, `templates/partials/message-list.html` | 04 |
| 06 | State primitive | Add the missing `:disabled`, anchor-hover and row-hover rules, stop `.htmx-indicator` toggling `display` (layout shift), and unify empty-state padding at 10px vs 25px. | `static/app.css`, `templates/partials/{message-list,compose,folder-list}.html` | 01, 02 |
| 07 | Compose surface completion | Give compose the shell chrome it lacks (exit/back-nav), restyle the browser-native file input, and reserve the status track so feedback stops pushing the buttons down. | `templates/partials/compose.html`, `static/app.css` | 01, 02 |
| 08 | Filters coherence | Resolve three simultaneous contradictory states and fix field widths (475px input over 1152px textarea), the ~200px-of-1152px Scripts panel, and `Revert` as a bare link among boxed buttons. | `templates/partials/filters.html`, `static/app.css` | 01, 02, 06 |
| 09 | Calendar desktop cells | Separate stacked events, truncate instead of wrapping into per-line-underlined fragments, and stop one busy day setting the height of the whole week row. | `static/app.css`, `templates/partials/calendar.html` | 01, 02 |
| 10 | Positive structural gate | Add the missing *positive* assertions: every page-shell form carries the panel class, every field uses `.field`, and no raw rem/px in a component rule outside a documented allowlist. | new `internal/server/page_shell_css_test.go`, `internal/server/*_css_test.go`, plus a template scan | 01, 02, 03, 06 |
| 11 | Documentation, blueprint and CI bookkeeping | Refresh DESIGN.md's Components section (9 documented drifts), backfill `v1.9-1` and add `v1.10-1` to the blueprint, and close the `paths-ignore` hole. | `DESIGN.md`, `docs/blueprint.json`, `docs/BLUEPRINT.md` (generated), `.gitea/workflows/ci.yaml` | 01–09 |
| 12 | Reader baseline tooling | Fix `cmd/shots -pages compose-reply` (the `.message-link` click issues no request) so the reader view can be baselined, and decide the fate of the captured-then-deleted 820×1180 band viewport. | `tools/browser-smoke/cmd/shots/`, `docs/dev-environment.md`, `tools/browser-smoke/README.md` | — |

**12 tickets.** Merged from a larger candidate list, and why:

- *(a) page shell* absorbed the standalone "title scale", "back nav", "panel
  chrome on every surface" and "content measure" candidates: they are one
  grammar and cannot be reviewed or reverted separately.
- *(b) field primitive* absorbed the 7rem-label-column grids and `.search-field`
  — the audit's four implementations plus two grids are the same defect, and a
  second ticket would have had to touch the same rules twice.
- *(d) phone density* kept separate from *(e) row legibility*: the chrome above
  the list and the row grid inside it are different consumers of different
  tokens, and (e) needs (d)'s space decision settled first.
- *(g) compose* was **split**, not merged: panel chrome and label placement are
  delivered by 01/02 (compose is just their consumer), so 07 keeps only what is
  compose-specific — the missing exit, the native file input, the status track.
- *(f) state primitive* absorbed the audit's "hover idioms differ" and
  "`aria-current` styled in one place" items, and (a)'s empty-state padding
  drift, under one `.empty-state` + one hover + one disabled rule.
- *(j) positive test gate*, *(k) DESIGN.md + CI*, *(l) blueprint* and
  *(m) tooling*: (k) and (l) merged because both are plan-of-record bookkeeping
  at close and share a reviewer; (j) stayed alone because it is the only ticket
  that adds a gate rather than consuming one; (m) stayed alone because it
  touches a nested Go module and cannot ride a CSS ticket.
- The audit's spacing-ladder items (`0.4rem`/`0.8rem` literals, `.mode-bar`
  negative-margin bleed, `72ch` vs `--measure-prose`) were **not** ticketed
  separately: they are consumed by 02, 03, 07 and enforced by 10's allowlist.
  A dedicated "snap the ladder" ticket would have re-edited rules those tickets
  already rewrite.

## Verification

Per ticket: the `tdd` skill, `use-modern-go`, `baseline-ui` and
`fixing-accessibility`; `go build ./...`, `go vet ./...`, `go test ./...` green;
independent `reviewer` pass (different model, fresh context, bounded brief with
the diff inlined) before the ticket counts as done.

How each ticket is verified, since not all of them are `go test`-shaped:

- **`go test ./...` (structural only, required):** 06's structural half and 10 —
  seam tests in `internal/server/*_css_test.go` reading the served sheet, in the
  style of `layout_grammar_css_test.go` (`cssRule`, `phoneRule`, `cssValue`) plus
  the template class-list assertions of
  `account_pages_templates_internal_test.go`.
- **Structural + rendered comparison:** 01, 02, 03, 04, 05, 07, 08, 09 — 01, 02
  and 03 each carry rendered re-capture criteria (the h1 ink edge and cap height
  across five routes; compose's label edges and filters' 390px `Then` select;
  the footer's bottom edge on three routes), so none of them is
  structural-only. For every one of them the relevant partial's rendered output
  is re-captured at **1440×900 and 390×844, both themes**, and measured against
  the numbers this spec records (e.g. 05 must show sender and subject no longer
  both ellipsised at 390px; 04 must show the pre-row-1 chrome well under 345px
  and materially more than 11 of 50 rows in an 844px fold; 01's five h1 ink
  edges agree within 1px). Comparison is by the `tools/browser-smoke` lane, not
  by eyeball. 03's footer criterion needs a viewport shot the tool cannot make
  yet — see 03's `## Comments` and 12's lane for the tooling edit.
- **Rendered capture with the state forced (no baseline exists):** 06's hover,
  focus, disabled, loading and empty states are **not in the phase-0 baseline at
  all**. They are verified by driving the state in a headless capture at
  1440×900 and 390×844 and recording the screenshot in the ticket, plus the
  structural assertions above; absence of a baseline is stated, not papered
  over.
- **Structural + a state assertion, not pixels:** 08's contradictory filters
  states cannot be reproduced on the reference dev server with ManageSieve
  reachable (port 4190 is closed), so the rendered check is limited to the
  unavailable state; the "no three contradictory states at once" criterion is a
  render-level test of the handler's output rather than a screenshot.
- **`go test ./...` after regenerating, never by hand:** 11 — `DESIGN.md`'s
  `colors:` mapping is machine-read by `TestDesignMDMatchesAppCSS`, and
  `docs/BLUEPRINT.md` must be regenerated by `scripts/render-blueprint.py`, never
  hand-edited. The `paths-ignore` change is verified by a doc-only commit
  actually running the job.
- **The tool's own exit code:** 12 — `cd tools/browser-smoke && go run ./cmd/shots
  -pages compose-reply` must exit 0 and write a non-empty
  `compose-reply-1440x900-light.png`; that PNG is the phase's reader-view
  evidence.
- **Phase gate:** `scripts/ci.sh` green, `tools/browser-smoke/cmd/smoke` exit 0
  against a single dev instance, and no horizontal overflow reported at any
  baselined width.
- The reader view cannot be visually accepted until 12 lands. Any ticket whose
  acceptance would need reader evidence must say so and pin structurally
  instead.

## Open questions

Recorded rather than decided — the evidence does not settle them:

1. **Is filters' contradictory-state fix template-only or does it need handler
   logic?** The pixels show a filled "Script name: vacation" beside "no scripts
   yet" and "Server SIEVE: none advertised". Whether that is three independently
   rendered fragments (template) or a stale server-rendered script list (handler)
   is not answerable from a screenshot. Ticket 08's file targets may need
   `internal/server/filters.go` added — a scope decision for the maintainer.
2. **Should the 820×1180 band viewport be baselined or dropped?** It is captured
   on every run and deleted from the set, so the regression window between the
   48rem query and the old search-grid floor is unrepresented. Keeping it means
   +16 images per baseline and a wider visual review; dropping it means
   accepting that window unmeasured. Ticket 12 must decide, with the maintainer,
   which.
3. **What is the title scale's top step?** The pixels give 22px ink
   (Settings/Contacts/Filters) versus 13px (Search/Calendar), but not which one
   is intended. 01 must pick one and record it in DESIGN.md's type scale —
   which is currently wider than any document admits (12 distinct `font-size`
   values; the `baseline-ui` whitelist omits `0.9rem`, the second-most-used size).
4. **Does pinning the footer interact with safe-area insets on phone?** The
   phone captures are full-page, so sticky behaviour, footer overlap and
   `env(safe-area-inset-bottom)` handling are unobservable. 03 must state what it
   assumes and 04 re-measure the fold after it lands.
5. **How strict is 10's raw-value allowlist?** `app.css` still carries 17×
   `0.4rem`, 9× `8rem`, 7× `5rem`, 5× `2.75rem`, 5× `4.5rem`, 5× `0.6rem` — none
   a `--space-*` rung. A rule strict enough to be useful may fail on day one
   unless a documented allowlist is agreed. The allowlist's *size* is a product
   decision, not a test detail.
6. **Is the mode bar's 44px band on every desktop page still wanted** once the
   footer is pinned? On a pinned footer the band is permanently visible
   (`papercuts.md` §3.8 proposes folding it into one line). Not re-opened here —
   but 03 changes its position and 04 measures its phone treatment, so the
   question will resurface.
7. **Does the reader-view baseline gap block phase acceptance?** If 12 is not
   fixed before the phase closes, the reader is accepted on structural tests
   alone. That is a risk acceptance the maintainer must make explicitly.
