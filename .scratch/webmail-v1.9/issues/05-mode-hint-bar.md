# 05: Mode hint bar — draw the keyboard

**Status:** open
**Type:** task
**Blocked by:** 01

Parcel's identity move ([`../parcel-analysis.md`](../parcel-analysis.md) §0,
§7.7): a permanent bar where every key is shown and clickable. Ours already
has the keys — `static/keyboard.js` — they're just invisible.

## Design

- A bar pinned to the app footer (where `ui.js` renders the online/offline
  line — compose, don't replace). Height ≈44px, `bar` tone, no top border.
- **Left: mode badge.** A solid `accent` tile, uppercase, no radius on the
  outer corners, naming the current surface: `MAIL` (folder list),
  `READ` (open message), `SEARCH`, `COMPOSE`, plus the section pages'
  modes. The badge is text, not decoration — it names where the keymap
  applies.
- **Middle: key hints.** For the active mode, the handful of keys
  `keyboard.js` already implements (`j/k`, `Enter`, `x`, `;`, `l`, `a`, `e`,
  `/`, `Esc`, `Ctrl+K`, …): monospace glyph in `accent`, one-space gap,
  label in `text-muted`. **No keycap boxes.** Each pair is a `<button>`
  that dispatches the same event the key press does (the skill's parity
  rule from parcel `kit.zig`: a click presses the key).
- **Right:** `Ctrl+K commands` (today: opens the existing help dialog).
- No-JS fallback: buttons are hidden without script (they do nothing
  without it); the help dialog stays reachable via its link.
- The bar is hidden on phone widths (there is no keyboard) — the space is
  not spent there.

## Acceptance

- A `static/` module (or an extension of `keyboard.js`) owns the bar's mode
  awareness (body/`data-*` driven) and the button→event wiring; **no new
  client state** beyond the current keymap (ADR-0006/0017 boundary holds).
- Every hint button dispatches exactly the event `keyboard.js`'s key handler
  listens for — verified by a DOM-level test in the browser-smoke module if
  wired, else a unit test of the dispatch helper.
- Render/template test pins the bar's structure and per-mode hint sets;
  CSS-seam test pins badge/glyph/label tokens.
- Accessibility: buttons carry accessible names (`aria-label` = "Press j:
  next message"); the bar is a `nav` landmark labelled "Keyboard shortcuts";
  contrast of glyph/label pairs meets AA in both themes.
- Existing keyboard/help-dialog tests pass; build/vet/test green.

## Files likely touched

`templates/base.html` (or a partial), `static/app.css`,
`static/keyboard.js`, `static/icons/` (if any glyphs needed), tests.
