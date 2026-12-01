# 01: everforest dark palette

**Type:** task
**Status:** resolved
**Blocked by:** —

## Context

ADR-0016 settles the direction: everforest `dark`/`medium` becomes the dark theme,
`medium` is pinned, the accent is everforest blue, and the only fitted ink is the danger
text colour. The measured evidence is in [`../review.md`](../review.md); this ticket is
the mechanical part.

Two facts decide the shape of the work:

- The current dark block is 11 tokens (`static/app.css:29–40`). Every one of them
  changes; `--radius` is declared once in the light block and stays.
- **Controls have no styling at all.** `static/app.css` contains no rule for `input`,
  `select`, `textarea` or `button`, so they are UA-styled — measured in the running app
  as `#3B3B3B` with a `#858585` border on dark, and `#6B6B6B` with a white border for
  buttons. A token swap alone would leave the app's most-touched surfaces in Chrome grey,
  so this ticket adds one dark-scoped control block. Everything in it is inside
  `prefers-color-scheme: dark`, which is what keeps the light theme untouched and lets
  the two new tokens live in the dark block only.

## Work

### 1. Dark tokens

Replace the declarations in the `@media (prefers-color-scheme: dark)` `:root` block
(`static/app.css:29`) with these, and add the two new tokens to it:

| token | value | everforest source | measured |
| --- | --- | --- | --- |
| `--bg` | `#232A2E` | `bg_dim` | — |
| `--surface` | `#2D353B` | `bg0` | text 7.38 |
| `--surface-muted` | `#343F44` | `bg1` | text 6.40 |
| `--text` | `#D3C6AA` | `fg` | 7.38 |
| `--text-muted` | `#9DA9A0` | `grey2` | 5.12 |
| `--border` | `#475258` | `bg3` | 1.55 (decorative only) |
| `--border-control` | `#859289` | `grey1` | 3.84 panel / 4.49 workspace |
| `--control-bg` | `#232A2E` | `bg_dim` | text 8.62, muted 5.97 |
| `--accent` | `#7FBBB3` | `blue` | 5.74 |
| `--accent-contrast` | `#232A2E` | `bg_dim` | 6.70 on accent |
| `--selected` | `#3A515D` | `bg_blue` | text 4.94 |
| `--danger` | `#F48A8C` | fitted red (hue preserved) | 5.26 |
| `--focus` | `#DBBC7F` | `yellow` | 6.84 |

`--danger` is the only token that is not a literal everforest value: upstream red
`#E67E80` measures 3.95 on the panel and fails 4.5 for text. `#F48A8C` is the same hue
with OKLab lightness moved; literal red stays available for non-text.

### 2. Dark control block

Add a block at the end of `static/app.css`, inside `@media (prefers-color-scheme: dark)`,
styling controls from the tokens. It must use `var()` only — no literals — and must not
introduce component classes (there are none to style; primary/danger button variants are
P3 work):

- `input:not([type="file"])`, `select`, `textarea`: `background: var(--control-bg)`,
  `border: 1px solid var(--border-control)`, `color: var(--text)`,
  `border-radius: var(--radius)`.
- `::placeholder` for input/textarea: `color: var(--text-muted)`.
- `button`: `background: var(--surface-muted)`, `border: 1px solid var(--border-control)`,
  `color: var(--text)`, `border-radius: var(--radius)`.
- `button:hover`: `background: var(--border)`.
- `input[type="checkbox"]`, `input[type="radio"]`, `progress`: `accent-color: var(--accent)`.

`input[type="file"]` keeps its UA rendering on purpose: its inner button is not
styleable, and recolouring the outer box would produce a half-painted control.

### 3. DESIGN.md

- Frontmatter `colors` become the everforest dark values above, plus `border-control` and
  `control-bg`.
- `## Themes` keeps the current light values, labelled **legacy** (the two themes
  deliberately differ until the light ticket lands).
- `## Colors`, `## Elevation & Depth`, `## Shapes` and `## Components` prose updated where
  it names a role that moved: selection is now `bg_blue`, the focus ring is yellow,
  controls are token-styled in dark and UA-styled in light (say so explicitly), and depth
  remains flat (no shadow was added).
- Keep the document dark-normative per ADR-0016 §9.

## Do not

- Do not touch the light `:root` block, `theme-color`, `manifest.webmanifest`, the icons,
  any template, or any layout/typography rule. The diff is two CSS regions plus
  `DESIGN.md`.
- Do not add `--border-control`/`--control-bg` to the light block: nothing outside the
  dark media query consumes them, and an unused light token would be dead weight.
- Do not add a contrast test in this ticket (deferred, see the spec).
- Do not "fix" the review's P0/P1 findings here.

## Acceptance criteria

- The dark block declares exactly the 13 tokens above with those values (`--radius` is
  not repeated there).
- Every measured pair in the table passes on recomputation: text roles ≥4.5,
  `--border-control` ≥3.0 against `--surface` and `--bg`, `--accent` ≥4.5 on `--surface`,
  `--accent-contrast` ≥4.5 on `--accent`, `--text` on `--selected` ≥4.5.
- **The light theme is pixel-identical.** Capture `http://127.0.0.1:8080/mail` at
  1440×900 with `prefers-color-scheme: light` before and after, and compare the two PNGs
  byte-for-byte; the dark block and the new media-scoped rule block cannot affect it.
  (Light has no dark control rules to inherit; `--border-control` is unset there, which is
  safe precisely because every consumer is inside the dark query.)
- In dark, computed styles confirm the control rules landed: input `background-color`
  resolves to `rgb(35, 42, 46)`, button to `rgb(52, 63, 68)`, both with
  `border-color: rgb(133, 146, 137)`.
- `DESIGN.md` states that dark is everforest and light is legacy, and names no token that
  `static/app.css` does not declare.
- `gofmt -l .` clean, `CGO_ENABLED=0 go build ./...`, `go vet ./...`, `go test ./...` all
  pass (no Go changed; `internal/server/assets_test.go` asserts structural properties of
  the stylesheet, which this change preserves).
- Screenshots of at least `/mail`, an opened message and `/compose` in dark are attached
  to the review, captured from the running app.

## Verification notes

Local run: SQLite backend, `WEBMAIL_CONFIG` pointing at a config with
`storage.driver = "sqlite"`, `scripts/seed-mail.sh test1` for the corpus. The screenshot
harness is a throwaway copy of `tools/browser-smoke` outside the repo
(`/tmp/shots/cmd/shots`, `-only light:desktop,dark:desktop`, optional `-css` override);
the main module must not gain a browser dependency.

## Resolution

**Resolved 2026-12-01.** Shipped in `621f58f` (v1.1 ticket 01, 2026-10-26): the dark block
became everforest `dark`/`medium` with the thirteen tokens above, `DESIGN.md` became
dark-normative, and the dark-scoped control block landed in the same commit. This ticket was
left `open` in error — the work was done, the only thing missing was the status.

### What this ticket prescribed that no longer holds

The ticket is a record, not a work order: re-applying it as written would regress the app.

- **Superseded by v1.2 ticket 03 (`70bbc19`, "everforest light palette and shared control
  rules").** That ticket moved the control rules out of `prefers-color-scheme: dark` so both
  themes style controls from tokens, which reverses §2 and its "every rule is inside the dark
  query" rationale, reverses the "do not add `--border-control`/`--control-bg` to the light
  block" instruction, and voids the **"the light theme is pixel-identical"** acceptance
  criterion. It also made light reasonable: light is now everforest's daylight counterpart,
  not the legacy blue this ticket's `## Themes` step told the author to label.
- **The "do not add a contrast test in this ticket" deferral was closed.** The deferral is
  gone: `TestAppCSSTokenContrast` recomputes every measured pair from the served stylesheet,
  `TestDesignMDMatchesAppCSS` holds `DESIGN.md` to the dark block in both directions, and
  `reasonRootPalette` freezes the `:root` declaration inventory.
- **ADR-0016 §8's branding deferral** (`theme-color`, manifest and icons left at `#2b6cb0`)
  was resolved in v1.4; all three now carry the palette.
- **The palette grew past thirteen tokens.** ADR-0018 added `--attention` and the
  `quote-1-bar`..`quote-3-bar` ramp (v1.9–v1.10), so the sheet now has seventeen colour
  tokens in both themes.

### Re-applying this ticket would break the app

Applying it literally would overwrite the dark `:root` block with the thirteen-token list and
therefore **delete `--attention` and the three quote bars** (ADR-0018's second chroma and the
reader's nesting ramp), and its light instructions — keep the blue, label it legacy, add no
light counterparts to the two control tokens — would **break light mode**, where both themes
now style controls from the same tokens. Read it for the reasoning, not for the diff.

### Audit

The palette's fidelity to upstream was audited on 2026-12-01 against the pinned citation
(`sainnhe/everforest` @ `85a86eb`, dark/`medium`); the verdict table, the fit arguments and
the light-mode caveat are in
[`docs/research/everforest-palette-audit.md`](../../../docs/research/everforest-palette-audit.md),
against the value table in
[`docs/research/everforest-upstream-palette.md`](../../../docs/research/everforest-upstream-palette.md).
Result: every dark token still holds its claimed upstream hex, `--danger` remains the one
documented fit, `--attention` is bespoke by design, and the only drift found was a role
*label* — `--quote-1-bar` was described as everforest `aqua` in prose while its value has
always been `blue` `#7fbbb3` — corrected on 2026-12-01 with no hex moved.
