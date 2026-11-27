# Aerion: how its dark-mode-for-email-body works, and how it fails

Repo: https://github.com/hkdb/aerion @ `7f50a62` (shallow clone at `/tmp/aerion`).
All paths below are relative to `/tmp/aerion/`.

## TL;DR

Aerion does **not** parse/rewrite email CSS. It renders the HTML in a sandboxed
`<iframe srcdoc>` and applies a single CSS filter to the iframe's root element:
`filter: invert(A) hue-rotate(180deg) saturate(S) hue-rotate(H)` where `A` is
derived from the active theme's chrome lightness, plus a compensating second
filter on `img/video/iframe` so photos come back "normal". It is CSS-only, per
theme, with a global on/off setting plus a per-message ☀️/🌛 override.
The maintenance comments in the code and the per-theme fudge variables are the
best evidence of its failure modes: it is a *global colour transform*, so
anything whose correctness depends on absolute colour (images, brand colours,
mid-luminance neutrals, `prefers-color-scheme` CSS inside the email) is
approximated and drifts.

## Mechanism (file:line)

Entry point / renderer: `frontend/src/lib/components/viewer/EmailBody.svelte`

| What | Where |
|---|---|
| `darken` prop (per-message filter on/off) | `EmailBody.svelte:22,25` |
| Iframe built as a full HTML document with inline `<style>` | `EmailBody.svelte:170-196`, `355-395` |
| **The dark filter itself** | `EmailBody.svelte:189-192` |
| Invert amount derived from `--background` lightness | `EmailBody.svelte:112-137` (`getChromeBgLightness`), used at `182` |
| Per-theme `--dark-mail-saturate` fudge | `EmailBody.svelte:139-149`, used at `183` |
| Per-theme `--dark-mail-hue` fudge | `EmailBody.svelte:151-166`, used at `184` |
| Image de-invert compensation (`1/S`, `-H`) | `EmailBody.svelte:185,191` |
| Iframe outer element bg matched to filtered surface (no seam at rounded corners) | `EmailBody.svelte:52-58`, `129-136`, applied at `786` |
| Iframe sandbox (no `allow-same-origin`) + CSP | `EmailBody.svelte:785`, `362` |
| Rebuild of `srcdoc` on theme/darken change | `EmailBody.svelte:641-654` (`iframeElement.srcdoc = content` at `649`) |
| Plain-text mail path — **not** filtered, uses app theme tokens | `EmailBody.svelte:789-800` |
| Global setting `darkMailContent` | `frontend/src/lib/stores/settings.svelte.ts:43,118,223,295` |
| Per-message override map + gate | `frontend/src/lib/components/viewer/ConversationViewer.svelte:118-131` |
| Per-message ☀️/🌛 button | `ConversationViewer.svelte:1629-1639` |
| Toggle UI (only shown when a dark theme is active) | `frontend/src/lib/components/settings/GeneralTab.svelte:265-280` |
| "is a dark theme active" (`.dark` class mirrored from theme `color-scheme`) | `frontend/src/lib/stores/theme.svelte.ts:18-38` |
| Composer body: white by default in dark mode, via *variable redefinition* (not filter) | `frontend/src/lib/components/composer/Composer.svelte:61-63`, `2156`; `frontend/src/app.css:112-131` (`composer-body--light`) |

The generated iframe CSS, verbatim (`EmailBody.svelte:189-192`):

```css
html { filter: invert(A) hue-rotate(180deg) saturate(S) hue-rotate(Hdeg); background: #fff; color-scheme: dark; }
img:not([data-blocked-src]), video, iframe, [data-no-invert] {
  filter: invert(A) hue-rotate(180deg) saturate(1/S) hue-rotate(-Hdeg);
}
```

with `A = 1 - (--background lightness)`, i.e. ~0.88–0.96 for every shipped dark
theme, `S`/`H` defaulting to `1` / `0` and overridden per theme
(`themes/catppuccin.css:49,90,131`, `themes/github.css:52`,
`themes/tokyo-night.css:9`, `themes/built-in.css:156`).

Base iframe defaults that interact with the filter: `html, body { color:
#1a1a0a; background-color: white }` (`370`), `a { color: #2563eb }` (`382`),
`blockquote:not([style]) { color: #6b7280 }` (`384`), `pre:not([style]) {
background: #f3f4f6 }` (`385`) — all authored assuming they will be inverted.

Composer: **no filter at all.** In dark mode the composer editing surface is
forced to a light palette by redefining the theme CSS variables
(`--foreground/--muted/--muted-foreground/--border`) on the subtree
(`app.css:120-131`), because the TipTap content must match what the recipient
sees. `forceLightComposer = isDark && !darkComposerBody`
(`Composer.svelte:61-63`). This is a deliberately different mechanism from the
viewer and is the sanest part of the feature.

Printing: `getPrintableHtml()` (`EmailBody.svelte:518-539`) asks the iframe to
hand back `body.innerHTML` — the filter lives on `html` in a `<style>`, so the
printed document (`ConversationViewer.svelte:999-1029`, `body { color:#000;
background:#fff }`) comes out **un-inverted**. Correct output, but by
construction rather than by an explicit "print = light" decision.

## Failure modes (each with root cause)

### 1. Images in every shipped dark theme are washed out / low-contrast  ⚠️ top-3
Root cause: the compensating filter on `img` uses the *same* `invert(A)` as the
parent (`EmailBody.svelte:182,191`), and `invert(A)` applied twice is **not**
identity unless `A = 1`:

```
f(c) = c(1-2A) + A          ->  f(f(c)) = (1-2A)²·c + (2A - 2A²)
```

For `A = 0.88` (built-in "dark balanced" / tokyo-night, `--dark-mail-bg-l: 10-12`)
a pure-black pixel lands at `0.212` (#363636) and the output range is squeezed to
**58% of the input contrast**. For `A = 0.96` (default dark, L=4.1%) blacks floor
at `0.077` and contrast is squeezed to 85%. Photos, logos and screenshots get a
milky black point and a dulled white point; the effect gets worse the lighter the
theme's chrome is — precisely the themes the `--dark-mail-bg-l` overrides were
added for. Because `hue-rotate(180)`+`-180` and `saturate(S)`+`1/S` *do* cancel,
the visible symptom is purely "flat/greyish images", which is easy to
misdiagnose as "email image quality".

### 2. Any non-`<img>` imagery is inverted, not compensated  ⚠️ top-3
Root cause: the de-invert selector is an element-type allowlist —
`img:not([data-blocked-src]), video, iframe, [data-no-invert]`
(`EmailBody.svelte:191`). Everything else inherits the parent invert:
`background-image` (hero images, CSS logos, `border-image`, sprite/`<td
background=...>` after the URL is allowed), inline `<svg>` logos, `canvas`,
`object`/`embed`, `<picture>` is fine only because the inner `img` matches. So a
newsletter with a white-background logo as `background-image` renders as a
**negative** while the same logo as `<img>` renders correctly — in the same
email. `[data-no-invert]` is an escape hatch with **no producer in the codebase**
(nothing ever sets that attribute), so it only helps email authors who happen to
use it, i.e. nobody.

### 3. Emails that ship their own `prefers-color-scheme: dark` get double-processed  ⚠️ top-3
Root cause: the iframe declares `color-scheme: dark` as a property
(`EmailBody.svelte:190`) but the email's stylesheet is evaluated against the
*host* `prefers-color-scheme`, which Aerion never controls — there is no
`nativeTheme.themeSource` (or equivalent) call anywhere in the Go side
(`grep -rn "nativeTheme\|ThemeSource" --include=*.go .` → nothing), so the media
query follows the **OS**, not the app theme. Two bad combinations:
- OS dark + app dark theme → the email applies its own dark palette, and then the
  filter inverts it → the message renders **light** even though "Dark mail
  content" is on.
- OS dark + app *light* theme → `darken` is false (`shouldDarkenMessage` gates on
  `getIsDarkActive()`, `ConversationViewer.svelte:124-127`), so the user gets a
  dark email inside a light app with no way to fix it.
Related: `color-scheme: dark` on the root also flips UA-rendered form controls /
scrollbars / default canvas inside the iframe, which then get inverted *back* to
light — so `<input>`s in emails invert inconsistently with surrounding content.

### 4. Coloured / mid-luminance content is hue-shifted, which forced per-theme hacks
Root cause: `A < 1` breaks the exact-complement assumption of
`hue-rotate(180deg)`. A partial invert leaves residual chromaticity, and the
rotation then maps it into a different hue family — the code itself documents the
symptom ("minimize hue-rotate **brown** artifact", `themes/github.css:52`,
`themes/catppuccin.css:49,90,131`; "warm/red chromatic shift",
`EmailBody.svelte:142-145`). Consequences: neutral greys drift warm/brown on
light-chrome themes; brand blues turn teal-ish; syntax-highlighted `pre` blocks,
diff/patch emails and coloured status badges lose their colour coding (both hue
shift *and* a global lightness remap: `#f3f4f6` code background → near-black, and
each token colour moves independently). The fix is `--dark-mail-saturate` /
`--dark-mail-hue` hand-tuned **per theme, per flavour** — 6+ declarations across
5 theme files, and it still cannot be right for all content, because the correct
correction depends on the email, not the theme.

### 5. Mid-luminance text/background pairs keep their contrast — including bad ones
Root cause: `invert(A)` has a fixed point at `c = 0.5`. Anything at ~50%
luminance is unchanged, so a "grey-on-grey" or 50%-grey-on-white design keeps its
original (often poor) ratio, while near-white backgrounds go to near-black. Net
effect: high-luminance designs invert beautifully, mid-tone designs look almost
unprocessed. There is no per-message background/foreground override at all — the
only per-message control is "filter on/off" (`ConversationViewer.svelte:118-131`).

### 6. Tables/quoting: fine, but only because of the `:not([style])` defaults
Root cause for the good case: inline `style="background:#fff"` on wrapper tables
**is** handled — it is inverted like everything else. The failure is on the
*defaults* side: `blockquote:not([style]) { color:#6b7280 }` (`384`) and
`pre:not([style]) { background:#f3f4f6 }` (`385`) only apply when the email has
no inline style, which for real HTML mail is rare (Outlook/Gmail emit inline
styles everywhere). So the quoted-reply styling is inconsistent across clients'
output, and the `a { color:#2563eb }` default (`382`) is inverted+hue-rotated,
i.e. a different blue than the app's link colour.

### 7. Toggling a message throws away iframe state
Root cause: `darken` is only consumed by rebuilding the document —
`iframeElement.srcdoc = content` (`EmailBody.svelte:649`, effect at `641-654`).
One ☀️/🌛 click therefore reloads the whole iframe: height collapses back to the
`200px` initial (`785`) until the postMessage height arrives, freshly
un-blocked remote images are re-fetched, inline `cid:` images are re-posted
(`lastSentMessageId = null`, `651`), and scroll position is lost. Cheap
alternative: put the filter on the iframe *element* (`iframe { filter: ... }`)
or toggle a class inside the document via postMessage.

### 8. Inconsistent placeholder treatment (cosmetic, but visible)
Root cause: blocked images get `data-blocked-src` and are deliberately excluded
from the de-invert (`97`, comment at `175-177`), so they render **dark**; but the
`cid:` loading placeholder (`47`, written at `80-84`) carries no such marker, so
it *is* de-inverted and appears as a **white box** on a dark email — a white
flash that then resolves to the real image. Two placeholders, two treatments,
same intent.

### 9. Filtering the whole document is expensive
Root cause: `filter` on `html` promotes the entire email to a single composited
layer. Long newsletters / image-heavy mail re-rasterise on scroll and on iframe
resize; it also makes `html` a containing block, which changes behaviour for
`position: fixed` email content. Nobody in the code mitigates this.

## What to keep

1. **Two-layer architecture**: sandboxed iframe (no `allow-same-origin`) with the
   transform injected into the *iframe's own* document, never the host app. The
   host app's dark theme therefore cannot be broken by email CSS, and vice versa.
   (`EmailBody.svelte:785`, `362`)
2. **Per-message override with an icon button** (`ConversationViewer.svelte:1629-1639`)
   — the single most valuable UX affordance: any global filter *will* mangle some
   mail, so give the user a one-click escape per message, not just globally.
   Runtime-only (resets per conversation, `378`) is the right scope.
3. **Separate knobs for viewer vs composer** (`darkComposerBody`) and **composer
   body stays light by default**, so what you write matches what recipients see.
   Non-negotiable for a mail client.
4. **Composer handled by redefining theme variables on the subtree**, not by
   filtering (`app.css:120-131`) — same reason as (3), and it flips list markers,
   code blocks and placeholders coherently instead of one by one.
5. **Plain-text mail bypasses the filter entirely** (`789-800`) and uses app
   tokens — no point inverting text that has no colours.
6. **Print path is un-filtered by construction** (`518-539`).
7. **Matching the iframe element's outer background to the filtered surface**
   (`52-58`, `129-136`) so rounded corners/dead space don't leak white.

## What to avoid

1. **Do not use `invert()` on arbitrary HTML as the primary mechanism.** The
   double-invert for images is mathematically wrong for `A ≠ 1` (failure 1), an
   element allowlist can never cover `background-image`/SVG/canvas (failure 2),
   and partial invert breaks the complementary-hue assumption (failure 4).
   Aerion's own code comments and 6 per-theme fudge variables are the receipt.
2. **Do not gate the transform on a theme-derived lightness you then have to
   hand-tune per theme.** With `A = 1` images are lossless and hues are exact;
   the moment `A` is tuned for chrome harmony, image fidelity and hue fidelity
   are sacrificed. If a softer surface is wanted, choose it from the *email
   background* after inversion (e.g. a post-invert overlay) rather than from a
   global constant.
3. **Do not compensate with an element allowlist** — invert a *structural*
   subset (or, better, transform colours at the CSSOM level: rewrite
   `color`/`background-color`/`border-color` declarations in the iframe's
   stylesheets and inline styles, leaving images untouched). That immediately
   removes failures 1, 2 and 7's root causes.
4. **Do not leave `prefers-color-scheme` uncontrolled.** Either force
   `nativeTheme.themeSource` to the app theme so an email's own dark variant is
   consistent, or explicitly strip/neutralise `@media (prefers-color-scheme)` in
   the email so only one darkening pass ever happens.
5. **Do not re-`srcdoc` to toggle.** Keep the document stable; toggle a class
   inside it (or filter the iframe element) so scroll, height and images survive.
6. **Do not skip the host-level `color-scheme`** — declare `color-scheme:
   dark` only alongside a real `prefers-color-scheme` story, otherwise UA-drawn
   controls (inputs, scrollbars) invert inconsistently with content.

## Residual risks / open questions

- Behaviour of the filter on `@font-face`-less emails with web fonts: the CSP is
  `default-src 'self' data:` (`362`), so remote fonts never load — untested
  whether this masks or creates colour fallbacks.
- Whether Electron's Chromium honours `prefers-color-scheme` from
  `nativeTheme` in this build was not verified at runtime (no `nativeTheme` call
  found in Go, so the assumption is "follows OS"), so failure 3's first bullet is
  inferred from code, not observed.
- No automated tests cover `buildIframeContent`; all failure modes above are
  observed-by-reading, not reproduced in a running app.
