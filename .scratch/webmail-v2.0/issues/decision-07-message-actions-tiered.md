# Design decision 7: the message action row is tiered, Delete outside the disclosure

**Status:** resolved
**Lane:** 2.0 design pass
**Ruling:** triage §Decisions 7 ("Message view at 1440×900" 2-3), committed `cb7f5b3`
**Commit:** `279110a`

## The problem

Eight actions in one flat line, of which only Reply / Reply all / Forward carried
glyphs — it read as three buttons followed by five things of a different kind.

## The ruling

Reply, Reply all and Forward stay visible with their glyphs; Flag, Reply later,
Set aside and Lighten this message move behind a `More` disclosure; Delete stays
outside the disclosure at the far right, because hiding a destructive action is
worse than showing it slightly prominently. **Rejected:** hiding Delete with the
secondary actions — a destructive action that must be hunted for is the one an
impatient reader mis-clicks.

## What landed

`279110a` (`mail: tier the message action row, with Delete outside the
disclosure`): built from the `<details>`/`<summary>` pattern the filter row and
the account menu already use, so it works with JavaScript off and its summary is
keyboard operable. The folded items keep their URLs, names, CSRF fields and `hx-*`
contract exactly. Delete sits outside at the far right (`margin-left: auto`).
The disclosure's desktop flattening (`display: contents` on the details, its
`::details-content` box and body) is **gone**: it is a real disclosure at every
width, with the phone block keeping only its touch sizing.

The `MESSAGE-ACTIONS` smoke check asserted the old shape ("8 actions painted in
one flat row with no summary") and is rewritten to the new relationships: at 1280
the row paints exactly Reply, Reply all, Forward and Delete, each reply action
carries its glyph, the `More` summary is painted and Delete sits outside it; at
390 the summary takes focus, the row does not overflow before or after the
toggle, and opening it paints exactly the four folded actions.

## Checkable acceptance

- Four controls painted at desktop: three reply actions with glyphs, plus a
  `More` summary, plus Delete outside it.
- The folded actions are reachable with JavaScript off and by keyboard.
- Their requests are byte-identical to before the move.

## Deferred

- No pixel metric was added for the row; the smoke check is the guard.
- `page_shell_css_test.go` gained one raw-length allowlist entry for the summary's
  padding (it matches the other action controls), and a block that was already
  unformatted on `main` was re-aligned by `gofmt` in the same commit.

## Files touched

`templates/partials/message.html`, `static/app.css`,
`internal/server/message_internal_test.go`,
`internal/server/message_view_css_test.go`,
`internal/server/page_shell_css_test.go`,
`tools/browser-smoke/cmd/smoke/main.go`.
