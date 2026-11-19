# The design rules move into DESIGN.md

Two maintainer decisions, taken in one pass after `webmail-v1.10` closed: the
prescriptive UI rules move out of the gitignored skill and into `DESIGN.md`
(backlog item 2, option (a)), and tagging v1.8/v1.9/v1.10 is declined for now
(backlog item 3).

## What moved, and where it landed

`DESIGN.md` was already the source for the palette, the type scale, the layout
grammar, the primitives and the state rules. The skill held the *gates* around
those facts and the enumerations that had rotted. Eleven rules moved; each states
the test that enforces it wherever one exists, so a gate reads differently from a
wish.

| Rule | Where in `DESIGN.md` | Enforced by |
| --- | --- | --- |
| Token-only: no literal where a token exists | `## Layout` → "Rhythm" | `TestAppCSSRawLengthsAreAllowlisted` |
| No token invented on `:root` | `## Layout` → "Rhythm" | `TestAppCSSRootDeclarationsAreInventoried` |
| No `box-shadow`, `blur()`, gradient or `backdrop-filter` | `## Elevation & Depth` | per-rule bans (`TestAppCSSMessageRowIsAFixedOriginGrid`, `TestAppCSSActionBarIsStickyUnderTheHeader`, `TestAppCSSDrawsTheModeBarAsAPlainBand`) — no sheet-wide test, and the text says so |
| No `transition`, no `@keyframes`; motion arrives with its `prefers-reduced-motion` branch | new `## Motion` | reading rule (the sheet declares none today) |
| Motion: compositor properties only, under `200ms` | `## Motion` | reading rule |
| Exactly four `z-index` values (`2`, `5`, `10`, `100`) | `## Layout` → "Layering" | `TestAppCSSDocumentsStackingOrder` |
| No hand-set `letter-spacing` | `## Typography` | `TestAppCSSCalendarMicroLabelsDropLetterSpacing` |
| One empty-state idiom (`panel empty-state`), no per-surface class | `## Components` → "Empty state" | `TestAppCSSEmptyStateIsOneRule` |
| `.calendar-unavailable` / `.filters-unavailable` are separate slots | `## Components` → "Unavailable state" (new bullet) | `TestFiltersRendersOneState` (template side) |
| Compose from `.panel` / `.field` / `.empty-state`, don't invent a class | `## Do's and Don'ts` | `TestAppCSSPanelIsOneRule`, `TestAppCSSFieldIsOnePrimitive`, `TestTemplateFieldClassesAreThePrimitive` |

Six rules the skill restated were already stated in `DESIGN.md` and were left
alone rather than repeated: the one corner radius with its documented shape
exceptions (`## Shapes`), the type scale (`## Typography`), the spacing ladder
and control heights (`## Layout` → "Rhythm"/"Controls", plus
`TestAppCSSDeclaresTheLayoutGrammar` and `TestAppCSSControlsComeFromTheScale`),
one accent per view (`## Colors`), the one hover idiom and the one `:disabled`
treatment (`## Components` → "Hover and disabled state"), and the global
`aria-current` rule (`## Components` → "Folder link", `TestAppCSSStylesAriaCurrentOnce`).

The `colors:` frontmatter block and `## Colors` were not touched, so
`TestDesignMDMatchesAppCSS`'s value-exact bijection is intact.

## The skill is now a pointer

`.pi/skills/design/baseline-ui/SKILL.md` (51 lines, down from an enumeration of
classes, sizes, spacings and layers) says: the rules are in `DESIGN.md`; read
`DESIGN.md` and the `:root` block before touching a template or the stylesheet;
these tests are gates rather than preferences. It carries no measurement, no
class name and no size — verified by grepping it for every step of the type scale,
the retired empty-state classes, the radius and measure literals.

The file stays gitignored (`.gitignore:30`) and is **not** force-added: that is
the point of the move.

## Backlog

- Item 2 is marked **resolved**, naming the `DESIGN.md` sections each rule landed
  in and the fact that the skill now holds no enumeration.
- Item 3 records the decision: tagging is declined for now because a phase close
  is not a release, with the operational warning kept — `release.yaml` extracts
  the `## [vX.Y.Z]` section as the release body, so whoever tags later must write
  the changelog sections first or publish an empty release.

## Validation

- `go test -count=1 ./internal/server/ -run 'TestDesignMDMatchesAppCSS|TestAppCSSTokenContrast'` — exit 0, both `PASS`.
- `go test -count=1 ./internal/server/ -run 'TestAppCSS|TestDesignMD|TestPageShell|TestTemplate|TestEveryRoute'` — exit 0.
- `gofmt -l .` — no output, exit 0.
- `CGO_ENABLED=0 go build ./...` — exit 0.
- Root `go test ./...` was deliberately not run: it expunges `test1`'s INBOX
  (backlog item 1).
