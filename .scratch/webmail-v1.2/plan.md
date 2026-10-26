# webmail v1.2 — plan for the open UI items

**Status:** planning only — nothing here is grilled or ticketed yet
**Inputs:** `.scratch/webmail-v1.1/review.md` (the UI review), `docs/adr/0016-ui-design-direction.md`
**Shipped already:** v1.1 ticket `01` — everforest dark palette (ADR-0016 decision 6 and 7 included)

## Status (2026-10-26)

| Plan id | Ticket file | State |
| --- | --- | --- |
| T1 | `issues/01-mobile-shell.md` | merged (`f738ddc`, fix `b2ad0f9`; review PASS, 1 minor fixed) |
| T8 | `issues/02-contrast-gate.md` | merged (`ab2feac`, fix `5fe7c86`; review PASS, 1 P2 fixed) |
| T7 | `issues/03-light-palette.md` | merged (`70bbc19`, fix `8d7a4c7`; review PASS, 1 P2 fixed) |
| T2 | `issues/04-accessibility.md` | merged (`9dfb964`, fix `337c8e6`; review PASS, 1 P1 + 1 P2 fixed) |
| T3–T6, T9, T10 | not written yet | **not started** — v1.2 closes after ticket 04; phase C/D await a decision |

The plan's ids are planning handles; the ticket files carry the real numbering and are what
`git log` and the review briefs reference.

## How these items are grouped

One ticket = **one surface** or **one cross-cutting mechanism**. That is the only grouping
that survives parallelism: two tickets that both edit `static/app.css` and
`templates/partials/mail.html` cannot run side by side without one worker overwriting the
other. The stylesheet is a single file and stays that way — splitting it into per-surface
files is its own decision and is not proposed here.

Each ticket therefore declares which files it **owns**. Files not listed are off limits.

| # | Ticket | Owns | Depends on | Est. |
| --- | --- | --- | --- | --- |
| T1 | **Mobile shell + message list** — collapsing app bar, search disclosure, folder drawer, list-as-cards below `48rem`, unread dot, drop `Size`/`Flags` columns, tabular dates (review A1–A3, C1, C3) | `base.html`, `mail.html`, `folder-list.html`, `message-list.html`, `app.css` (mail + media sections), `keyboard.js` | — | L |
| T2 | **Accessibility mechanism** — polite/assertive live regions, focus after a swap that replaces the trigger, `aria-describedby`/`aria-invalid` on every inline error, `<dialog>` confirmations for delete (message, contact, identity), remove the duplicate "Keyboard shortcuts" block (B1, B2, B4, B6, B7) | `base.html`, new `static/ui.js`, `message.html`, `settings.html`, `contacts.html`, `login.html`, `search.html`, `filters.html`, `calendar.html`, `app.css` (dialog/live-region) | — | L |
| T3 | **Message view** — one-line headers, single action row (Reply primary, Delete danger + confirm from T2), `72ch` measure (C4) | `message.html`, `app.css` (message section) | T2 | M |
| T4 | **Compose** — label/field grid, full-width subject and textarea, Send primary / Save draft secondary, attachment drop zone (C5) | `compose.html`, `compose.js`, `app.css` (compose section) | T2 | M |
| T5 | **Settings** — one form idiom, `fieldset`/`legend` grouping, sticky save per section (C6) | `settings.html`, `app.css` (settings section) | T2 | M |
| T6 | **Calendar** — one toolbar row (period / view / new event), agenda default, reminders folded into settings, colour filter as a real `fieldset` (C7, B3); calendar event colours only if the remap question is settled | `calendar.html`, `calendar-grid.js`, `app.css` (calendar section) | T2 | M |
| T7 | **Light palette** — light `:root` becomes everforest light with the six fitted inks already measured in ADR-0016; `DESIGN.md` Themes table updated | `app.css` (light `:root` only), `DESIGN.md` | — | S |
| T8 | **Contrast gate** — Go test that parses both `:root` blocks out of `static/app.css` and asserts every text pair ≥4.5 and every control boundary ≥3.0 | new `internal/design/…_test.go` or `assets_test.go`, nothing else | — | S |
| T9 | **Branding chrome** — `theme-color` becomes two media-scoped metas, manifest `background_color`/`theme_color` to the everforest workspace, icons only if a new mark is designed (ADR-0016 decision 8) | `base.html`, `manifest.webmanifest`, `static/icons/` | T2 | S |
| T10 | **Surface polish** — login form gets a panel and a measure (fixes the `--control-bg` ≡ `--bg` flatness found in v1.1), prose `max-width`, the three `letter-spacing` overrides, z-index comment | `login.html`, `app.css` (base + login sections) | — | S |

**Size key:** S ≈ half a day of agent time, M ≈ a day, L ≈ two days plus review.

## What can run together

**Yes, with two rules: one owner per file, one worktree per lane.**

- **T8 runs with anything.** It adds one test file and reads `app.css`; zero conflicts.
- **T7 runs with anything that is not another `app.css` editor**, because it touches exactly
  the light `:root` block. Merges into `app.css` are region-disjoint, but it must be merged
  *first* in a phase so later CSS tickets rebase on the new tokens.
- **T3, T4, T5, T6 are four-way parallel** — different templates, different `app.css`
  regions. The merge rule is **append-only sections**: each ticket adds its rules at the end
  of `app.css` under its own `/* == surface: message == */` banner, and a later cleanup pass
  folds them into the existing sections. Without that rule four worktrees will conflict.
- **T1 and T2 must not run together.** T1 rewrites the mail shell templates and the media
  queries; T2 adds hooks to `base.html` and touches `message.html`. Run T1 → merge → T2.
- **T9 must follow T2**, both because `base.html` is shared and because a second `theme-color`
  meta interacts with the `<meta name="color-scheme">` already there.
- **T10 can run with T1 if and only if** T1's owner takes the `app.css` base section and T10
  the login section; otherwise after.

## Phases

| Phase | Lanes | Why this order |
| --- | --- | --- |
| A | T1 + T8 | T1 is the only P0 left (mobile is unusable); T8 cannot conflict with anything, so it rides along |
| B | T2 + T7 | T2 is the trust debt and every later surface builds on its markup hooks; T7 is one block and closes the two-themes-divergence phase |
| C | T3 + T4 + T5 + T6 (+ T10) | four surfaces in four worktrees, append-only CSS sections |
| D | T9 | branding chrome, last, because it is cosmetic and depends on T2's `base.html` |
| E | version close | `DESIGN.md` regeneration, `docs/blueprint.json` phase, CHANGELOG, release notes, tag |

## Decisions needed before each phase

Not answerable by reading the code — these are the grill questions for the v1.2 spec:

1. **T1:** does the app bar keep all eight destinations visible at phone width, or collapse
   to a menu? Does search become a disclosure or a separate page? Both change the nav model.
2. **T2:** is `Delete` a `<dialog>` on the current page, or a server-rendered confirmation
   page (works without JS and with htmx disabled)? The repo's no-JS position is a real
   constraint, not a detail.
3. **T7:** light becomes everforest `light`/`medium`, or stays blue until the rest of the
   surface work lands? And do fitted inks get documented as deviations, as in dark?
4. **T6:** remap CalDAV event colours to the everforest accents, or leave them as the user
   chose them upstream? The latter keeps user intent and risks two clashing palettes.
5. **T3:** the message body's measure is CSS today (`message-body` iframe/pre). Fixing it at
   `72ch` is one rule, but quoted replies carry their own inline styles — is that acceptable?
6. **All:** do primary/danger button variants get introduced as real classes (they do not
   exist), or does every surface keep using bare `<button>`? T3, T4 and T5 all need the answer.

## Corrections to the review that shape this plan

- **B2 (focus after swap) is narrower than the review states.** htmx 4 restores focus to an
  element whose `id` survives the swap (see `static/htmx.min.js`, the `#Pe`/focus-restore
  path). Focus is genuinely lost only where the *trigger itself* lives inside the replaced
  fragment — the pager links, settings save, filters — not on every swap. T2 should start by
  measuring which cases actually lose focus instead of adding a global hook.
- **B5 (control borders fail 1.4.11) was retracted** in ADR-0016; v1.1 fixed the real problem
  (controls had no styling at all).
- **New, found while verifying v1.1:** `--control-bg` equals `--bg`, so on `/login` — the one
  surface with no panel — a field is bounded only by its border. T10 owns it.
- **`--selected` is safe today** because selected rows paint `--text`, not `--accent`; if a
  future surface puts accent links inside a selected row, the pair drops to 3.84 and the row
  needs a bar-plus-tint treatment. Not a ticket, a constraint.

## Parallel-work ground rules

- One worktree per lane (`git worktree add ../webmail-t3 v1.2`-style), one writer each;
  no two workers in the same checkout.
- Every ticket runs `gofmt -l .`, `CGO_ENABLED=0 go build ./...`, `go vet ./...`,
  `go test ./...` before it is called done, and the mobile tickets add a `390×844`
  screenshot pair to their review evidence.
- Independent review per ticket by the `reviewer` subagent with a bounded prompt: the commit,
  the ticket's acceptance criteria, the files to read, and a stop instruction.
- CI runs on the `v1.2` branch, so merging lanes into it produces a real run per merge.
