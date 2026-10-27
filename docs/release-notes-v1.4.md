# Release notes — v1.4

**Branding release.** The palette shipped in v1.2 and the surfaces in v1.3. v1.4 is the last
follow-up from ADR-0016's design direction: the browser chrome that sits outside the document
and had never been repainted.

## The short version

Everything the app draws has come from `static/app.css` since v1.2. Everything the *browser*
draws around it had not: the tab strip pointed at `#2b6cb0`, the PWA title bar and splash were
the same blue, and the home-screen icon was a blue square with a white envelope. On a dark
everforest workspace that read as a different product wearing the app's clothes.

v1.4 repaints all four from the palette, and it does it the boring way: the values are the
`--bg`, `--surface` and `--text` tokens, and the tests read those tokens out of the stylesheet,
so the chrome cannot quietly drift the next time a colour moves.

## What is different

**The tab strip follows your theme.** Both documents now carry two `theme-color` metas: the
dark workspace as the un-scoped default, and the light one scoped to
`prefers-color-scheme: light`. The order matters. A browser that understands the `media`
attribute takes the light value only in light mode; one that ignores it keeps the un-scoped
dark value, which is the dark-normative choice ADR-0016 made. Either way the browser bar is
never a colour from outside the palette.

**The installed app is everforest too.** The manifest's `background_color` and `theme_color`
are now the dark workspace. A manifest holds one value and cannot follow the OS setting, so
the splash screen and the installed title bar are dark even in light mode. That is the one
deliberate mismatch in the system, and `DESIGN.md` says so.

**The icon is everforest.** The three PNGs keep the geometry they shipped with — a tile with
an envelope — and change only their palette: the tile is the dark `surface`, the envelope the
dark `text`. Sizes are unchanged, and the maskable variant still keeps the mark inside the
circle a launcher may crop to, which a pixel test proves rather than the manifest declaring it.
`scripts/recolour-icons.py` records how the binaries were produced; nothing in the build or the
tests runs it.

**A settings field no longer hides under the Save.** On a tall preferences form the Save is
sticky at the bottom of its section, which is what keeps it reachable. A field that came to
rest at the viewport edge — exactly where a focus scroll leaves it — could sit underneath the
docked button. Every field now carries a scroll margin equal to the dock, so it comes to rest
clear of it. The button keeps its position and remains the section's only primary action.

## What an operator needs to do

Nothing. There is no configuration change, no migration, no protocol change and no new
dependency. The icons are static files, so a browser or a launcher may keep the old blue icon
cached until its own cache expires; a hard reload or a reinstall refreshes it.

## Testing

Four new tests derive the expected chrome colours from the served stylesheet instead of a
second colour table: the two `theme-color` metas and their order, the manifest pair, the icon
pixels, and the maskable safe circle. The settings stylesheet test now also pins the scroll
margin against the dock offset, so removing it or shrinking it fails. The v1.2 contrast gate,
the `DESIGN.md` drift check and the accessibility tests are untouched and green.

## Not in this release

- **No designed mark.** The icons are a recolour of the placeholder, not new artwork. There is
  no drawing source in the repo, and inventing one without a design review would swap one
  placeholder for another.
- **No per-theme manifest.** One manifest, one value; the `theme-color` meta handles the tab.
- **No theme switcher.** The app still follows `prefers-color-scheme` with no JavaScript.
- **The external human security review (`v1.0-1.3`, part 3) is still open.** An agent
  environment cannot perform it and this release does not claim it.
