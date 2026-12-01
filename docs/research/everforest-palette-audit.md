# Audit: this repo's palettes against upstream everforest

**Status:** audit note, 2026-12-01. Closes the fidelity question the v1.1 ticket left open
and records the result the palette's guards already enforce. Not a blueprint change; no
colour value moved in this audit (one role *label* did — see findings).

Upstream citation of record: [`everforest-upstream-palette.md`](./everforest-upstream-palette.md)
(`sainnhe/everforest` @ `85a86eb`, dark / `medium`). Every upstream hex below comes from that
brief; nothing here was recalled.

## Method

Every colour token in `static/app.css`'s dark block was walked against the upstream table:
the token, the upstream role the repo claims for it (ADR-0016 §3–§7, the v1.1 ticket table,
and the comments in the sheet), the repo hex, the upstream hex, and one verdict:

- **MATCH** — the hex equals the claimed upstream role at `medium`.
- **FITTED** — a deliberate deviation, already documented as one (same hue, lightness moved
  so a measured pair clears its threshold).
- **DRIFT** — claims an upstream role that the value, or the prose, does not hold.
- **NO-UPSTREAM-ROLE** — not from everforest at all.

Ratios in this document are `TestAppCSSTokenContrast`'s own measurements on the served
stylesheet, not arithmetic by hand.

## Dark palette

| Token | Claims role | Repo hex | Upstream hex | Verdict |
| --- | --- | --- | --- | --- |
| `--bg` | `bg_dim` | `#232a2e` | `#232a2e` | MATCH |
| `--surface` | `bg0` | `#2d353b` | `#2d353b` | MATCH |
| `--surface-muted` | `bg1` | `#343f44` | `#343f44` | MATCH |
| `--text` | `fg` | `#d3c6aa` | `#d3c6aa` | MATCH |
| `--text-muted` | `grey2` | `#9da9a0` | `#9da9a0` | MATCH |
| `--border` | `bg3` | `#475258` | `#475258` | MATCH |
| `--border-control` | `grey1` | `#859289` | `#859289` | MATCH |
| `--control-bg` | `bg_dim` | `#232a2e` | `#232a2e` | MATCH |
| `--accent` | `blue` | `#7fbbb3` | `#7fbbb3` | MATCH |
| `--accent-contrast` | `bg_dim` | `#232a2e` | `#232a2e` | MATCH |
| `--selected` | `bg_blue` | `#3a515d` | `#3a515d` | MATCH |
| `--danger` | `red`, fitted | `#f48a8c` | `#e67e80` | FITTED — documented, ADR-0016 §4 + `## Themes` below |
| `--focus` | `yellow` | `#dbbc7f` | `#dbbc7f` | MATCH |
| `--attention` | none (parcel amber) | `#d9a400` | — | NO-UPSTREAM-ROLE — documented, ADR-0018 §1 + `## Themes` |
| `--quote-1-bar` | `blue` | `#7fbbb3` | `#7fbbb3` | DRIFT in the role **label** only — value is right, prose said `aqua` (finding 1) |
| `--quote-2-bar` | `green` | `#a7c080` | `#a7c080` | MATCH |
| `--quote-3-bar` | `red` | `#e67e80` | `#e67e80` | MATCH |

No dark hex needed to change: the sheet is byte-faithful to upstream `medium` everywhere it
claims upstream, and the one fitted ink is argued where the fit is made.

### Findings

1. **`--quote-1-bar` was labelled the wrong upstream role.** The value `#7fbbb3` is
   everforest **`blue`**; `aqua` is `#83c092`. Five places said "aqua": the two comments in
   `static/app.css` (the light block's ramp note and the dark block's note naming "aqua, green
   and red"), `DESIGN.md`'s `## Colors` prose, ADR-0018 §4, and the test comment in
   `internal/server/design_language_css_test.go`. The numbers prove which one the code
   means — blue on `--surface` measures 5.74:1, the ratio ADR-0018 quotes; aqua would be
   5.89:1. Fixed as a label correction in all five, no hex touched, so no measured pair moved.
2. **`--danger` is the only non-literal ink in dark and its documentation was already
   sufficient** — ADR-0016 §4 names the fit and the reason (literal red measures 3.95:1 on
   the panel and fails 4.5 for text), and `## Themes` repeats it as the rule light follows.
   Confirmed rather than re-argued.
3. **`--attention` is genuinely bespoke.** It is parcel's amber `#d9a400`, not an everforest
   entry; ADR-0018 §1 records it as the second chroma role and `TestAppCSSTokenContrast`
   holds it to 3:1 as glyph ink (5.50:1 measured). Nothing to reconcile.
4. **No token maps to the wrong upstream entry while carrying the right value, other than
   finding 1.** The mappings that could have been arbitrary were checked against ADR-0016's
   own reasoning rather than the hex: `--bg`/`--surface`/`--surface-muted` take
   `bg_dim`/`bg0`/`bg1` so the workspace recedes and panels read raised (§5), and
   `--text-muted`/`--border-control` take `grey2`/`grey1` so the muted ink clears 4.5:1
   while the control boundary is the lighter grey (§7, 5.12:1 and 3.84:1 measured).
5. **Upstream roles this repo does not use.** `orange`, `purple`, `grey0`, `bg2`, `bg4`,
   `bg5`, `bg_visual`, `bg_red`, `bg_yellow`, `bg_green`, `bg_red` — the sheet needs no
   more roles than it has, and adding one is a design change, not fidelity.

## Light palette

**Not auditable from the citation of record, and not changed.** The upstream brief covers
dark / `medium` only: the light theme's greys are the `light` step of `palette1`, which this
repo has never cited, and inventing them would be exactly the failure this audit exists to
prevent. What can be said without them:

- The light column is internally consistent: `static/app.css`'s light `:root`, the
  `## Themes` table, and the restated ramp in `internal/sanitize/message.css` agree
  token-for-token (`TestFrameQuoteRampMatchesAppCSS` keeps the last in step).
- Six light tokens are declared **fitted inks** in `DESIGN.md` (`text-muted`,
  `border-control`, `accent`, `danger`, `focus`, and the ramp's bars): every raw light
  accent measures 2.1–3.1:1 on `bg0`, so a literal port fails AA. The fits are the theme,
  not drift from it.
- A light-palette audit needs a matching upstream brief for `light`/`medium` before it can
  say anything about fidelity. That is a research task, not a fix.

## Policy: fidelity never silently wins over a measured pair

If a future audit finds a drifted value whose correct upstream hex drops a pair below its
threshold, the audit stops there and reports the pair, both hexes and both ratios. It does
not choose between fidelity and accessibility — the operator does.

## Guards

The palette is enforced, not just described: `TestAppCSSTokenContrast` recomputes every
measured pair from the served stylesheet, `TestDesignMDMatchesAppCSS` holds `DESIGN.md`'s
frontmatter to the dark block in both directions, and `reasonRootPalette` in
`internal/server/page_shell_css_test.go` is the frozen inventory of `:root` declarations, so
a new colour has to be argued for at the one block where one could be laundered in.
