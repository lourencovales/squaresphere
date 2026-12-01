# Research: upstream everforest palette (dark / `medium` contrast)

**Status:** research note, 2026-12-01. Background evidence for the palette audit in
[`everforest-palette-audit.md`](./everforest-palette-audit.md). Not a blueprint change; the
values below are the citation of record for every everforest hex this repo uses.

Pinned source: `sainnhe/everforest` @ **`85a86eb62409e3ec88713bff3d1b9d7374e112e4`** (MIT).
The short sha `85a86eb` **does resolve** (raw.githubusercontent.com served the file at
`85a86eb`), and the commit page expands it to the full sha above. No substitution was needed.
Commit subject: `feat(mini): style mini.input prompts` (author antoineco, dated 2026-06-08 per GitHub).

## Authoritative definition file

The palette is defined **only** in `autoload/everforest.vim`, function `everforest#get_palette(background,
colors_override)`. `colors/everforest.vim` (the only file in `colors/` at this commit — no
`colors/everforest-light.vim`) consumes it via `let s:palette = everforest#get_palette(...)` and defines
**no** palette hexes of its own; the airline/lightline/lualine themes likewise call `everforest#get_palette`.
`palette.md` is the human-readable mirror of the same values.

Two independent files agree: every medium-dark value below appears identically in `autoload/everforest.vim`
(raw fetch) and in `palette.md`'s `<!-- dark medium palette1 -->` / `<!-- dark palette2 -->` sections.
Both files were fetched raw at the pinned sha.

### Line-number caveat (read this)

Hexes and cterm indices below are **byte-verified** from the raw file. Line numbers were obtained by counting
the raw file's lines in order; GitHub reports the file as **313 lines (310 loc)**, and my count reconciles to
within ~3 lines, with the residual drift falling in the trailing helper functions — so the medium block and
`palette2` block line numbers are exact, but treat them as **±1** and prefer the quoted literal as the anchor.
Structured as: `medium` branch begins `elseif a:background ==# 'medium'`, dark sub-branch `if &background ==#
'dark'`, `let palette1 = {`.

## Dark / `medium` palette table

File for every row: `autoload/everforest.vim` @ `85a86eb` (all values `[hex, cterm]`, hex as upstream wrote it).

| Role | Hex | cterm | Line | Evidence |
|---|---|---|---|---|
| `bg_dim` | `#232a2e` | 233 | L78 | direct (raw + palette.md) |
| `bg0` | `#2d353b` | 235 | L79 | direct |
| `bg1` | `#343f44` | 236 | L80 | direct |
| `bg2` | `#3d484d` | 237 | L81 | direct |
| `bg3` | `#475258` | 238 | L82 | direct |
| `bg4` | `#4f585e` | 239 | L83 | direct |
| `bg5` | `#56635f` | 240 | L84 | direct |
| `bg_visual` | `#543a48` | 52 | L85 | direct |
| `bg_red` | `#514045` | 52 | L86 | direct |
| `bg_yellow` | `#4d4c43` | 136 | L87 | direct |
| `bg_green` | `#425047` | 22 | L88 | direct |
| `bg_blue` | `#3a515d` | 17 | L89 | direct |
| `bg_purple` | `#4a444e` | 54 | L90 | direct (not requested; listed for completeness) |

`palette2` dark branch (`if &background ==# 'dark'`, `let palette2 = {` at L145) — **contrast-independent**,
the same for soft/medium/hard:

| Role | Hex | cterm | Line | Evidence |
|---|---|---|---|---|
| `fg` | `#d3c6aa` | 223 | L146 | direct |
| `red` | `#e67e80` | 167 | L147 | direct |
| `orange` | `#e69875` | 208 | L148 | direct |
| `yellow` | `#dbbc7f` | 214 | L149 | direct |
| `green` | `#a7c080` | 142 | L150 | direct |
| `aqua` | `#83c092` | 108 | L151 | direct |
| `blue` | `#7fbbb3` | 109 | L152 | direct |
| `purple` | `#d699b6` | 175 | L153 | direct |
| `grey0` | `#7a8478` | 243 | L154 | direct |
| `grey1` | `#859289` | 245 | L155 | direct |
| `grey2` | `#9da9a0` | 247 | L156 | direct |
| `statusline1/2/3` | `#a7c080` / `#d3c6aa` / `#e67e80` | 142/223/167 | L157–159 | direct (aliases of green/fg/red) |

Note: upstream writes hexes in **lowercase** in `autoload/everforest.vim` but **uppercase** in `palette.md`;
case only, no value difference.

## 1. Are these values user-configurable at `medium`?

**Fixed by default; overridable by an explicit user setting.** Two knobs:

- `g:everforest_background` selects the contrast step (`'hard'`/`'medium'`/`'soft'`, default `'medium'`) —
  see `doc/everforest.txt`, section `*g:everforest_background*` (direct evidence).
- `g:everforest_colors_override` is a dictionary that replaces palette keys wholesale, e.g.
  `let g:everforest_colors_override = {'bg0': ['#202020', '234'], 'bg2': ['#282828', '235']}` — see
  `*g:everforest_colors_override*` (direct evidence), applied as
  `return extend(extend(palette1, palette2), a:colors_override)` at the end of `everforest#get_palette`
  (direct evidence). Any role in the table above can be thus replaced.
- Options such as `g:everforest_ui_contrast`, `g:everforest_float_style`, `g:everforest_pmenu_style`,
  `g:everforest_transparent_background` change **which** palette entry a highlight group uses and whether a
  background is emitted at all; none of them rewrites a palette hex (source interpretation of
  `get_configuration()` + `colors/everforest.vim` usage; I did not audit all ~1500 lines of that file).

## 2. Contrast steps' effect on the grey ramp

Only `palette1` (backgrounds) varies by step; hex values, from the same `get_palette` function:

| Role | hard (dark) | **medium (dark)** | soft (dark) |
|---|---|---|---|
| `bg_dim` | `#1e2326` (L44) | **`#232a2e`** (L78) | `#293136` (L112) |
| `bg0` | `#272e33` (L45) | **`#2d353b`** (L79) | `#333c43` (L113) |
| `bg1` | `#2e383c` (L46) | **`#343f44`** (L80) | `#3a464c` (L114) |

Direction: `hard` is darkest, `soft` lightest; the whole `bg0…bg5` ladder and the `bg_*` accents shift with
the step (e.g. `bg5` = `#4f5b58` / `#56635f` / `#5d6b66`; `bg_visual` = `#4c3743` / `#543a48` / `#5c3f4f`).
Direct evidence from all three blocks; `palette.md` shows the identical three-block layout. The accent inks in
`palette2` do not vary by step at all.

## 3. Published contrast ratios

**Upstream states none.** `palette.md` publishes no WCAG/APCA numbers and no ratio table; the README/doc
describe the design qualitatively only ("Designed to have soft contrast for eye protection",
`doc/everforest.txt` Introduction). No ratio in this brief is upstream's claim; the numbers this repo relies
on are recomputed by [`TestAppCSSTokenContrast`](../../internal/server/assets_test.go) and quoted in
[`../adr/0016-ui-design-direction.md`](../adr/0016-ui-design-direction.md). Treat all contrast figures for
this palette (from blogs, ports, or theme galleries) as third-party and unverified.

## Contradictions

None found between `autoload/everforest.vim` and `palette.md`. Minor documentation quirks, not value conflicts:
`palette.md` labels the soft block's HTML anchor `<!-- dark low palette1 -->` (says "low", means soft), and
`colors/everforest.vim`'s in-repo FAQ example references `palette.bg_visual_yellow` / `bg_visual_red`, keys
that do not exist in `get_palette` (separate pre-existing doc bug, irrelevant to values).

## Missing evidence

- Exact line numbers cannot be independently pinned without a line-numbered render; GitHub's blob HTML is
  JS-rendered and the extracted text drops blank lines. Numbers above are counted and ±1 uncertain.
- `colors/everforest.vim` was not exhaustively scanned for stray literal hexes; only the palette-source
  function and the two docs were verified. Confidence that no second definition exists is high but not
  exhaustive-audited.
- **The light palette was not researched.** This brief covers `medium`/dark only, so the repo's light theme
  cannot be checked against it — see the light-mode section of the audit.
- No contrast ratios (none published upstream; the brief computed none).

## Sources

- Kept: `sainnhe/everforest` `autoload/everforest.vim` @ 85a86eb —
  https://raw.githubusercontent.com/sainnhe/everforest/85a86eb/autoload/everforest.vim — canonical definition.
- Kept: `palette.md` @ 85a86eb — https://raw.githubusercontent.com/sainnhe/everforest/85a86eb/palette.md —
  independent mirror of the same values + usage semantics.
- Kept: `doc/everforest.txt` @ 85a86eb —
  https://raw.githubusercontent.com/sainnhe/everforest/85a86eb/doc/everforest.txt — configurability doc.
- Kept: commit page — https://github.com/sainnhe/everforest/commit/85a86eb — resolves the short sha and dates it.
- Rejected: DeepWiki / everforest.vercel.app / vimcolorschemes / helix-discussion ports — derived copies, no
  pinning to a commit, and at least one (helix) is explicitly a "Dark Hard" port.

## Next steps

If exact line anchors matter for a citation comment in this repo: cite the literal
`'bg_dim':     ['#232a2e',   '233'],` plus the function name rather than a line number, or re-derive lines
from a clone (`git show 85a86eb:autoload/everforest.vim | cat -n`).
