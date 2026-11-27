# 27: The dark-mail surface sits on the palette, not on black

**Status:** resolved
**Type:** task
**Blocked by:** (none)

## Problem

Ticket 18's dark transform (`internal/sanitize/message.css:58-62` at `HEAD`) gives the frame
root `background-color: #fff` and then inverts the whole document. `#fff` inverts to pure black, so the reading area is not the app's dark background (`--bg: #232a2e`,
`static/app.css:97`, a grey-green) but black: a tonal seam around a frame that otherwise sits
in the theme. The frame is bounded by the app's border and radius in both themes
(`static/app.css:1423-1431`), so in dark mode the reader sees a black slab inside a grey-green
page.

### Measured: three landings

Method: `chrome-headless-shell` (`/home/claude/.cache/chrome-headless-shell/`), `--window-size=200,200`,
the ticket-18 rule verbatim as `html[data-dark-mail] { filter: invert(1) hue-rotate(180deg);
color-scheme: light; background-color: <value> }` with an empty body, the screenshot's centre
pixel sampled, `prefers-color-scheme` not overridden (the filter is unconditional once the marker
is present, so the scheme does not change the pixel):

| root `background-color` | frame pixel | what it is |
| --- | --- | --- |
| `#fff` (today) | `#000000` | pure black — the seam this ticket closes |
| `#f4f0d9` (the light palette's `--bg`, `static/app.css:25`) | `#151100` | dark, but olive and darker than the chrome: 1.30:1 contrast against `#232a2e`, where black is 1.44:1 |
| `#d0d7db` | `#232a2e` | exactly the dark palette's `--bg` |

So inverting the light palette's background tone does **not** close the seam — it trades a black
gap for an olive one. The value that has to be inverted is the tone whose *filtered* result **is**
the dark background, and that is `#d0d7db`. This is a correction to the direction this ticket was
opened with (the light `--bg`), and the numbers above are why.

### The derivation, and why the literal is not arbitrary

`#d0d7db` is a **derived** literal, the light-side partner of the dark `--bg` under this exact
filter, not a palette tone and not a magic number:

- `invert(1)`: `#d0d7db` → `#2f2824` (each channel `255 - c`).
- `hue-rotate(180deg)` on that: `#2f2824` → `#232a2e`, which is `--bg` in the dark palette
  (`static/app.css:97`) to the channel. The 180° matrix reproduces it exactly:
  `R' = -0.574r + 1.430g + 0.144b`, `G' = 0.426r + 0.430g + 0.144b`, `B' = 0.426r + 1.430g -
  0.856b`, giving 35.4 / 42.4 / 46.4 → `#232a2e`.

The frame stylesheet cannot reference `app.css`'s `:root` tokens: the frame is an opaque-origin
`srcdoc` document and `style-src 'unsafe-inline'` is its only style source, so no same-origin
sheet is reachable (ADR-0005/0009, `internal/sanitize/render.go:19-24`). Both ends are therefore
literals, and the pair must be kept in step by a test — the same discipline as the quote ramp
(`TestFrameQuoteRampMatchesAppCSS`) and the raw-length inventory, applied to a *derived* value:
a synced literal with a guard, not an untracked number.

### A sender's own paint is untouched — known limit, not acceptance

Measured the same way, with the message's own white background on `body` (the shape
`internal/sanitize/bench_test.go:16` carries with `#f4f4f4`, and the one the sanitizer keeps —
`internal/sanitize/css.go:52-55` allows `background`/`background-color` through
`safeStyleValue`): the frame pixel is still `#000000` with the root rule applied. The root's
`background-color` is the canvas; a sender's own paint covers it and the filter inverts *their*
colour, which is the mechanism working on their paint, not a defect of ours. So this ticket
closes the seam where the frame's own canvas shows — a message with no background of its own, the
margins around a sender's table, a short body — and it does not touch the case where the sender
painted the surface. The per-message toggle (`dark=off`) remains the escape hatch there.

## Acceptance

- **(a) The rule.** `internal/sanitize/message.css`'s `html[data-dark-mail]` rule sets
  `background-color: #d0d7db` instead of `#fff`, unchanged otherwise (`filter`, `color-scheme:
  light`). The rule's comment states: the derivation (`invert(1)` `#d0d7db` → `#2f2824`,
  `hue-rotate(180deg)` → `#232a2e`), that the result must be the dark palette's `--bg` tone and
  that both ends are recomputed together if either palette changes, and that the value is a
  literal because the frame cannot read `app.css`'s tokens across the `srcdoc` boundary. The
  frame sheet states no light-mode base background today; **do not add one** — light mode stays
  byte-identical (ticket 18's minimum), and `#d0d7db` is used only as the filter's input.
- **(b) The guard.** `internal/sanitize/frame_css_test.go` gains
  `TestFrameDarkSurfaceLandsOnTheDarkBackground`: read the frame literal out of the rule, read
  the dark palette's `--bg` out of `static/app.css` (same file-reading seam as
  `TestFrameQuoteRampMatchesAppCSS`), apply the invert-then-`hue-rotate(180deg)` matrix to the
  literal in the test, and require the result to equal that token channel for channel. The
  failure message must tell the editor to recompute the pair, since changing either palette or
  the filter parameters breaks the derivation. This pins both ends with one check, so a palette
  change on either side fails loudly instead of quietly drifting.
- **(c) The existing tests.** `TestFrameStylesheetCarriesTheDarkTransform`
  (`frame_css_test.go:175`; the `#fff` assertion is `:185`) currently requires
  `background-color: #fff;` in the transform rule; update it to the new literal (and keep
  requiring `color-scheme: light;`, the fixed filter
  parameters, no per-theme variable, and that every `filter:` declaration lives inside the dark or
  print block). No other test is expected to name the value; grep before starting.
- **(d) The measurement, redone.** Re-run the three-landing measurement after the change and record
  it in the closing note: frame pixel in OS-dark before `#000000`, after `#232a2e` — the dark
  palette's `--bg`, so the seam is gone by construction and not by eye. Re-confirm the
  sender-painted-`body` case still composes to `#000000` and record it as the known limit above.
- **(e) Unchanged by this ticket.** The image counter-filter is still `invert(1)
  hue-rotate(180deg)` on `img`, `video`, nested `iframe` and `[data-no-invert]`, and its `invert`
  still cancels the page's exactly (the `hue-rotate` pair still loses chroma on saturated colours;
  that is ticket 18's measured limit). The print reset is untouched: `@media print` keeps
  `filter: none` **and** `background-color: #fff`, because paper is white and not a palette.
- **(f) Docs and gates.** `DESIGN.md:569-572` states the mechanism with `background-color: #fff`;
  reword it to the derived value and one clause of derivation, so the design doc and the sheet
  agree. `go build ./...` and `go vet ./...` clean; `go test ./internal/sanitize/...
  ./internal/server/...` green (the sanitize package owns the frame sheet, and
  `internal/server/state_css_test.go` reads stylesheets).

## Files likely touched

`internal/sanitize/message.css`, `internal/sanitize/frame_css_test.go`, `DESIGN.md` (the
**Dark mail content** bullet's quoted declaration), and this ticket.

## Implementation

The rule now reads `background-color: #d0d7db` with the derivation, the both-ends
sync rule and the srcdoc-literal reason in its comment
(`internal/sanitize/message.css`); light mode still states no base background and
the print block still resets to `#fff` (paper is not a palette).

**The guard.** `TestFrameDarkSurfaceLandsOnTheDarkBackground` reads the frame
literal out of the dark rule, reads the dark `--bg` out of `static/app.css`, runs
the literal through invert(1) then the 180° hue matrix in the test and requires
channel equality; the failure names both ends and says to recompute the pair.
Mutation-checked both ways: with the frame at `#f4f0d9` it fails with
`#f4f0d9 filters to #151100, not ... #232a2e` (the ticket's measured olive
landing, reproduced by the maths rather than restated), and with app.css's dark
`--bg` moved to `#222a2e` it fails naming the new token. `TestFrameStylesheetCarriesTheDarkTransform`
moved from `#fff` to the new literal and gained a print-background assertion so
the two `background-color` declarations are not "unified" later.

**The measurement, redone** (`cmd/shots`, `chrome-headless-shell` 200, the
crafted dark-mail messages, `-pages message,message-row1,message-row2` at
1440x900 dark, run first against the pre-change app on `:8080` and then against a
build of this change on `:8090`):

| capture | before | after |
| --- | --- | --- |
| `message` (uid 38288, no paint of its own) | frame slab 426 382 px of `#000000` | 0 px of `#000000`; `#232a2e` count rose by 426 384 |
| `message-row1` (uid 38284) | slab 418 841 px of `#000000` | canvas `#232a2e`; 139 645 px of `#000000` remain in a smaller band (x 522..1184, y 249..470) — the sender's own paint |
| `message-row2` (uid 38283, self-dark, unmarked) | 0 px of `#000000` | byte-identical PNG |

So the frame's own canvas now lands on the dark `--bg` exactly, and the residual
black in `message-row1` is the known limit below (a sender-painted surface), not
a seam: the filter inverts *their* colour. All fifteen light-mode captures of the
same three pages are byte-identical before and after, which is acceptance (a)'s
"light mode stays byte-identical" measured rather than argued.

`DESIGN.md`'s **Dark mail content** bullet quotes `#d0d7db` and carries one clause
of derivation plus the "both literals recomputed together" rule. Its chroma-loss
known limit (ticket 18's rider) was already present and is not duplicated.

Gates: `go build ./...`, `go vet ./...`, `go test ./internal/sanitize/
./internal/server/ -count=1`, and `go test ./... -count=1` all green.
