# 03: everforest light palette

**Type:** task
**Status:** resolved
**Blocked by:** —
**Read first:** [`../brief-phase-b.md`](../brief-phase-b.md) — decisions 5 and 7, and the gates.

## Context

ADR-0016 shipped dark first and left light as the legacy blue, with the fitted inks already
measured. The two themes have looked like different products for one release; this closes that.
It also finishes the job v1.1 started on controls: dark styles them from tokens, light leaves
them to the browser, so the same app renders two different control languages.

Unlike v1.1, light cannot take everforest values literally either — every raw light accent
measures 2.1–3.1:1 on `bg0` — so this ticket is the one that legitimises the "fitted ink" rule
in both directions.

## Work

### 1. Light tokens

Replace the light `:root` block with these, and add the two control tokens to it:

| token | value | source | measured |
| --- | --- | --- | --- |
| `--bg` | `#F4F0D9` | `bg1` | — |
| `--surface` | `#FDF6E3` | `bg0` | text 5.18 |
| `--surface-muted` | `#EFEBD4` | `bg2` | text 4.66 |
| `--text` | `#5C6A72` | `fg` | 5.18 surface / 4.87 bg |
| `--text-muted` | `#5F6E5F` | fitted `grey2` | 4.53 on `--control-bg`, 4.74 bg, 5.04 surface |
| `--border` | `#E0DCC7` | `bg4` | 1.28 (decorative) |
| `--border-control` | `#7D8C7C` | fitted `grey2` | 3.09 bg / 3.28 surface |
| `--control-bg` | `#EFEBD4` | `bg2` | text 4.66, muted 4.53 |
| `--accent` | `#1177A6` | fitted `blue` | 4.62 |
| `--accent-contrast` | `#FDF6E3` | `bg0` | 4.62 on accent |
| `--selected` | `#E9F0E9` | `bg_blue` | text 4.82 (1.08 vs surface — the weight and the mobile accent border carry the state) |
| `--danger` | `#D22E33` | fitted `red` | 4.66 |
| `--focus` | `#C07800` | fitted `yellow` | 3.28 (non-text 3:1) |

`--text-muted` and `--border-control` moved from the values measured in ADR-0016: muted had to
reach 4.5 on `--control-bg` as well as the surface, and the boundary had to reach 3.0 on the
workspace as well as the panel. Both are the same hue with lightness moved; say so in
`DESIGN.md`.

### 2. Controls in both themes

Move the control rules out of `@media (prefers-color-scheme: dark)` into shared rules, so both
palettes use `--control-bg`, `--border-control`, `--text-muted` placeholders, `--surface-muted`
buttons and `accent-color: var(--accent)`. Keep `input[type="file"]` excluded. Because both
palettes now define the tokens, no `var()` fallback is needed — but check that nothing outside
the dark query still relies on the old fallback form and simplify it if so (the mobile chips use
`var(--border-control, var(--border))`; with light defining the token, the fallback is dead and
should become a plain `var(--border-control)`).

### 3. Documentation

- `DESIGN.md`: frontmatter colours become the light values? **No** — the frontmatter stays the
  dark block, because a test asserts that, and dark is the design language (ADR-0016 §9). Update
  the `## Themes` table to two everforest columns, drop the "legacy" labelling, and state that
  the light fits are the same rule as dark's `--danger`: same hue, lightness moved, measured.
- ADR-0016: add the **"Corrections from implementation"** section (see the brief, decision 7).

## Do not

- Do not change the dark block, the manifest, `theme-color` or the icons.
- Do not touch templates, `nav.js`, or `ui.js` (ticket `04` owns the announcer).
- Do not weaken the contrast gate: it will now assert light's `--border-control` pairs, and
  those must pass as written above. If one fails, the value is wrong, not the test.

## Acceptance criteria

- `go test ./internal/server/ -run 'TestAppCSSTokenContrast|TestDesignMDMatchesAppCSS' -v` passes
  and now prints light pairs for `--border-control` (3.28 / 3.09) instead of skipping them.
- In light, computed styles confirm controls come from tokens: input `background-color`
  `rgb(239, 235, 212)` and `border-color` `rgb(125, 140, 124)`; button `background-color`
  `rgb(239, 235, 212)` (or `--surface-muted` as written). Capture 1440×900 and 390×844 light
  screenshots of `/mail`, an opened message and `/compose`.
- No `var(--border-control, var(--border))` fallback remains where both palettes define the
  token.
- `gofmt -l .` clean, `CGO_ENABLED=0 go build ./...`, `go vet ./...`, `go test ./...` pass.

## Verification notes

SQLite backend (`storage.driver = "sqlite"`, `/tmp` path), `scripts/seed-mail.sh test1` after the
test suite (it empties INBOX), throwaway `chromedp` harness outside the repo.
