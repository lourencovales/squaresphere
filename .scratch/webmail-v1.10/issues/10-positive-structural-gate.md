# 10: Positive structural gate

**Status:** open
**Type:** task
**Blocked by:** 01, 02, 03, 06

Every existing `*_css_test.go` assertion is negative: it proves a rule does not
cast a shadow, does not restate a literal, does not add a track. Nothing in the
suite requires a page to *have* the shell's primitives, which is why a surface
could omit the panel, the title step or the field row and stay green — the whole
drift v1.10 fixes was invisible to the gate
([`../spec.md`](../spec.md) "The diagnosis"). This ticket adds the positive half:
after it, a surface that forgets a primitive fails `go test ./...` instead of
shipping.

Note on the file: the spec's table names a *new*
`internal/server/page_shell_css_test.go`, and 01 creates it with the grammar's
assertions. This ticket widens that file rather than adding a second one with a
near-identical name, and adds the template scan the table also names.

## Design

- **Positive shell assertions, per route.** A table of the eight routes (login,
  mail, search, compose, calendar, settings, contacts, filters), each rendered
  through `web.New(webmail.Templates())` as `TestHelpPageRendersProseContainer`
  does, asserts: the route's form surface wrapper carries `panel`; every field
  row carries `field`; the route's heading element resolves to the title token.
  A surface that re-invents one of them fails on the rendered markup, not on a
  CSS substring. **Login is the one exempt row:** it renders an anonymous centred
  card painted by `.login` — not a page-column panel — and its paint block is
  pinned by `TestAppCSSGivesLoginAPanel` (`login_css_test.go:45`), so adding
  `panel` there would double-paint the same box. The row carries the class
  assertion off and a `reason` string saying so, in the same shape as the two
  allowlists; every other row asserts `panel`.
- **Template scan for the field primitive.** Read every `templates/**/*.html`
  file through `webmail.Templates()` (`fs.Glob`, the same source
  `TestComposeTemplateKeepsTheMeasuredSection` reads) and fail on any `class`
  token containing `field` that is not `field`, `field--wide` or an entry in a
  `fieldClassAllowlist` table. Every entry carries a reason string
  (`settings-field-error` is an error message node, not a field row), and the
  test fails on an entry with an empty reason, so the allowlist cannot rot into
  a list of names.
- **Raw-length scan with a documented allowlist.** Parse each
  `/* == surface: … == */` section of the served sheet, and fail on a
  declaration whose value contains a `px` or `rem` literal unless the
  `(selector, property, value)` triple is in `rawLengthAllowlist` with a reason.
  The allowlist starts from the literals the sheet already owns (the `72ch`-era
  offsets, `999px` pill radius, `0.15rem`-scale hairline paddings, the calendar's
  `5rem` cell and `40vh` body floor) and is the only place a new literal may land
  without an argument. It does not scan `:root` (the grammar declares its
  literals there on purpose) and does not scan the media queries' own conditions.
- **Scope of the gate.** The scan covers declarations only, not values in
  `calc()` nested inside a token, and it never asserts on a rendered pixel, so it
  runs in the existing suite with no browser.
- **Flagged unknown.** How strict the allowlist should be is a product decision:
  the sheet still carries 17× `0.4rem`, 9× `8rem`, 7× `5rem`, 5× `2.75rem`, 5×
  `4.5rem` and 5× `0.6rem` ([`../spec.md`](../spec.md) "Open questions" 5), so a
  rule strict enough to bite may fail on day one. The implementer lands the scan
  with the allowlist at its measured starting size, records that number and the
  triples it excuses in `## Comments`, and does not shrink it by re-writing rules
  that other tickets own.

## Acceptance

- `internal/server/page_shell_css_test.go`:
  `TestEveryRouteRendersTheShellPrimitives` renders all eight routes and asserts
  `panel`, `field` and the title-token heading on each — `panel` everywhere but
  login, whose row exemption and reason are asserted too (the test fails if the
  exemption ever loses its reason); its red state is written first and fails on
  the current tree for at least the compose and search routes.
- `TestTemplateFieldClassesAreThePrimitive` walks the embedded templates and
  fails on a `class` token containing `field` outside the primitive or the
  allowlist; a table test proves both the pass and the fail path (an injected
  `class="compose-field"` string must be reported).
- `TestAppCSSRawLengthsAreAllowlisted` parses the surface sections of
  `servedStylesheet(t)` and fails on an unlisted `px`/`rem` literal in a
  declaration; a table test proves an injected `padding: 0.4rem` in a surface
  rule is reported and the same literal in `:root` is not.
- Every allowlist entry in both tables has a non-empty reason; the test fails on
  an empty one. The starting sizes are recorded in `## Comments`.
- The existing negative suites are not weakened: no assertion is deleted from an
  existing `*_css_test.go`, and `TestAppCSSDocumentsStackingOrder` still counts
  exactly four `z-index` values.
- `go build ./...`, `go vet ./...`, `go test ./...` green.

## Files likely touched

`internal/server/page_shell_css_test.go` (created by 01, widened here),
`internal/server/page_shell_templates_internal_test.go` (new, the template scan),
`internal/server/*_css_test.go` (only where a positive assertion needs a helper
that lives beside its negative sibling).

## Comments

- No passes yet.
