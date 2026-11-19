# 10: Positive structural gate

**Status:** resolved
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

- **Pass 1 (implemented, awaiting review).** Tests only: `internal/server/page_shell_css_test.go`
  (+869) and `internal/server/compose_css_test.go`. No `static/app.css`, template, handler, script
  or doc was edited. Full evidence: `.scratch/ui-audit/ticket-10-pass.md`.

- **Gate item 1 — panel per route.** `TestEveryRouteRendersTheShellPrimitives` over the new
  `shellRoutes()` table; panel assertion in `(*shellRoute).checkPanel`. Five rows assert `panel`
  (search, compose, settings, contacts, filters). **Three** rows are exempt with a printed reason:
  login (`.login` paints the card; `panel` would double-paint the same box), mail (the mailbox is the
  shell; it has no form surface of its own) and calendar (its event form is a sub-view; the fieldset
  paints nothing). Finding: this ticket's "panel everywhere but login" conflicts with ticket 01's
  landed, pinned decision (`TestPageShellTemplatesNameThePanel`); asserting `panel` on mail/calendar
  would force a template change, which this ticket may not make. The gate follows the tree and
  asserts each exemption's reason (empty reason, a row that both carries and exempts, and a wrapper
  carrying `panel` while claiming the exemption all fail).

- **Gate item 2 — field rows.** `TestTemplateFieldClassesAreThePrimitive` walks `*.html` and
  `partials/*.html` from `webmail.Templates()` (`fs.Glob`), reads `class="…"` values only (so a
  `<fieldset>` element and the words "hidden fields" are never read), and fails on any class token
  containing `field` that is not `field`, `field--wide` or an allowlisted node. One entry:
  `settings-field-error` ("an error message node …, not a field row"); an empty reason fails. The
  sheet half (`TestAppCSSFieldIsOnePrimitive`, `fieldClassSelector`) is untouched and not duplicated.
  Both paths are proved by a table: injected `class="compose-field"` reports `[contact-field]`-style
  output; the primitive, the variant and the error node report nothing.

- **Gate item 3 — raw-length ratchet.** `TestAppCSSRawLengthsAreAllowlisted` parses the served sheet
  (`cssDeclarations`) and fails on a `px`/`rem` literal whose `(selector, property, value)` triple is
  not in `rawLengthAllowlist`. **Inventory size: 163 triples**, taken from the served bytes (1227
  declarations outside `:root`, 163 with a non-structural length) — grouped by reason:
  54 `reasonRung`, 46 `reasonTypeStep`, 12 `reasonGlyphSquare`, 9 `reasonRing`, 9
  `reasonCalendarGeometry`, 6 `reasonRowTrack`, 4 `reasonPill`, 4 `reasonTouch`, 3 `reasonFlexFloor`,
  3 `reasonOuterMargin`, 2 `reasonDensity`, 2 `reasonClearance`, 8 one-offs (body `15px`, the hover
  underline's 2px, `-9999px` skip-link parking, the `-1px` clip offset, `kbd` 4px, the dialog inset,
  the login card width, the pinned `30rem` measure literal). Each entry carries a reason const that
  argues; an empty reason fails the test. Structural values are a documented rule, not silence: `1px`
  (hairline edge step) is exempt via `structuralLengths`, `0` is written without a unit, and
  percentages/viewport units/`ch`/`fr` resolve against the box, window or font so the scan does not
  read them; `:root` blocks and at-rule preludes are skipped (`@media (max-width: 48rem)` is never a
  value). The doc comment states the ratchet's limits: it stops growth, it does not reduce the count,
  it reads declarations only, and it says nothing about rendered pixels.

- **Gate item 4 — shell markers per route.** Same table: each route's heading element (id and all),
  the sheet rule that must consume `--text-title` for it, `.section-back` exactly once, in the
  declared shape (`shellSectionBack` mirrors the pin in `section_back_nav_internal_test.go`; search's
  is its document link `{{.BackURL}}`), and before the heading.

- **Gate item 5 — ticket 07's hole closed.** `declaredValue` parses a declaration out of a rule block
  and `TestAppCSSComposeReservedSlotsPinTheirChildren` now compares the `margin` value to `0` instead
  of grepping the substring. Shape change, named: a child rule that states no margin now passes
  (it inherits the `#compose-status > *` reset), which is the property the substring form was after,
  and `margin: 0 0 var(--space-1)` now fails where it passed.

- **Gate item 6 — coverage statement.** Comment on `rawLengthAllowlist`: declarations only, no
  `calc()` inside a `:root` token, no percentages/viewport units/`ch`, no rendered outcome (rhythm,
  alignment, overflow are the shots harness's), and hover/focus are structural only.

- **Red probes (all fired, all restored).** P1 search panel removed → "search does not render
  class="search-form panel", so its form surface paints itself with rules of its own…". P2 login
  gains `panel` → "login's wrapper carries .panel as well as its exemption … so the box is painted
  twice". P3 calendar `exempt` blanked → "calendar carries no .panel and no reason; an exemption with
  no argument is the drift the panel exists to stop". P4 compose field rows renamed → "compose
  renders no .field row, so its labels and controls are placed by markup the grammar cannot see".
  P5 login `h1`→`h2` → "login does not render its heading <h1 id="login-title">, so the page has no
  title…". P6 `.page h1` set to `1.2rem` → "settings's heading is not sized by the shared title step:
  .page h1 does not consume --text-title…" (settings, contacts, filters). P7a filters back link
  deleted → "filters renders no .section-back link, so the page offers no way back to the mailbox".
  P7b moved below the heading → "filters places its back link after its heading, so the headings push
  the way back out of first position in the tab order". P8 `class="field contact-field"` injected →
  "partials/contacts.html states the class token(s) [contact-field]; a field row is .field…".
  P9 allowlist reason blanked → "the field allowlist lets "settings-field-error" through with no
  reason; an entry with no argument is a name, not a decision". P10 `padding: 0.4rem` injected into
  `.search-form` → ".search-form { padding: 0.4rem } states a raw length no grammar token provides
  and the inventory does not excuse…". P11 inventory reason blanked → "kbd { border-radius: 4px } is
  excused with no reason; a literal without an argument is the drift the ratchet stops". P12
  `#compose-status > *` margin set to `0 0 var(--space-1)` → ""#compose-status > *" does not zero
  the child's margin, so a swapped-in paragraph's UA margin collapses through the slot and grows the
  reserved track". P13 `.field` row added to mail → "mail renders a .field row although its row
  claims no form of its own". P14 `.section-back` added to mail → "mail renders a .section-back link
  although the table gives it none". P15 filters' back link duplicated → "filters renders 2
  .section-back links, want exactly one". P16 contacts given both a panel and an exemption →
  "contacts both carries class="contact-form panel" and claims an exemption; one of the two is
  stale".

- **Assertions not added, and why.** (a) No rendered-route test: the eight routes need handler
  fixtures that live in `package server` (`*_internal_test.go`), unreachable from `server_test`, and
  five routes' field rows sit behind data conditionals, so a zero-data render would assert on markup
  the template skips — green and meaningless. The gate reads the template source per route instead,
  and this deviation is flagged for the reviewer. (b) No "every template is in the route table" test:
  nothing structural separates a page from a fragment, so it would be vacuous or block legitimate
  fragments. (c) No assertion that the inventory shrinks: the ticket forbids demanding conversion.

- **Second finding.** The ticket's "its red state … fails on the current tree for at least the
  compose and search routes" is no longer true — tickets 01–09 landed the primitives, so all eight
  rows pass on `HEAD`; the red state is evidenced by the probes above instead.

- **Gate exit codes.** `go test -count=1 ./internal/server/` 0 · `gofmt -l .` 0 (no files) ·
  `CGO_ENABLED=0 go build ./...` 0 · `go vet ./...` 0 · `go test -count=1 ./...` 0 (includes
  `tests/integration`, 48.9s). No existing assertion deleted or weakened; `TestAppCSSDocumentsStackingOrder`
  untouched (still exactly four `z-index` values).

- **Post-seed IMAP count.** Immediately after the runs: `scripts/seed-mail.sh test1` →
  "test1: appended 50 fixture messages"; IMAP implicit-TLS `SELECT INBOX` on
  `mail.assilvestrar.club:993` → `OK MESSAGES = 50` (non-zero). `/mail` was not curled.

- `**Status:**` left `open`; no commit, push, tag or stash; nothing staged; `:8080` untouched.

- **Pass 2 (follow-up: the adversarial + rigour reviews). Full evidence:
  `.scratch/ui-audit/ticket-10-followup.md`.**

- **P1 verified from source — three of the reviewer's four claims hold, one is imprecise.**
  (a) `/help` is a registered authenticated page route — `routes.go:103` (`GET /help`,
  `requireAuth`), not 115; handler `help.go:25` renders `"help"` through `Render`, so no-htmx
  requests get the base layout. (b) Its wrapper is `<section class="help" …>`, **not** a `.page`
  element: `templates/base.html` wraps `{{.Body}}` in a bare `<main id="main">`, so there is no
  `.page` ancestor to inherit from — the reviewer's nesting inference was right, the mechanism is
  "no wrapper at all". (c) `static/app.css` has exactly one `.help` rule (`max-width: 72ch;
  margin: 2rem auto; padding: 0 1rem`) and **no** `.help h1`, and `.page h1` cannot match an
  element with no `.page` ancestor. (d) `partials/error.html` is a second such page, but it is not
  a *route*: it is rendered by `renderError`/`Recover` into `#main` (and, for htmx, into a pane),
  which the new row states.

- **The fix, in the grammar's terms, and why not the page wrapper.** The sheet gains
  `.help h1 { margin: 0 0 var(--space-3); font-size: var(--text-title) }` and, under a new
  `/* == surface: error == */` banner, `.error h1` with the same two declarations; both selectors
  join `TestAppCSSTitlesShareOneStep`'s pinned list. This is the grammar's existing shape for a
  surface that is not the page column — `.login h1`, `.mail-toolbar h1`, `.search-toolbar h1`,
  `.calendar h1` all name the step directly — rather than a new special case. Giving the section a
  `page` class was rejected with evidence: `TestHelpPageRendersProseContainer` pins the literal
  `class="help"` (so `class="help page"` fails it), and `.page { max-width: calc(var(--measure-form)
  * 2 + var(--pane-gap)) }` sits later in the sheet, so it would override the `72ch` measure that
  `TestAppCSSLimitsProseMeasure` pins — the pins would stay green while the rendered page lost its
  reading measure. `error.html` cannot carry the page column either: the same template is the htmx
  fragment swapped into a pane, where a centred page column is a box inside a box.

- **Two new route rows.** `shellRoutes()` is now **ten** rows. `help`: no panel (exempt — a prose
  column with no form surface), `noFields` set, heading `<h1 id="help-title">`, `titleRule: ".help
  h1"`, no back link (the mode-bar keymap and the help dialog are how it is reached). `error`: no
  panel (exempt — one alert section, page *and* pane fragment), `noFields` set, heading `<h1>Something
  went wrong</h1>`, `titleRule: ".error h1"`, no back link (a failed request has nowhere to return
  to). The table's own count is pinned at 10, so a deleted row fails as loudly as an emptied table.

- **Adversarial hardening 1 — headings are counted.** `checkHeading` now counts the declared
  heading string (exactly once) and, for an `<h1>` title, counts `<h1` elements in the template
  (exactly once). Compose's `<h2>` sub-view title is held only to the exact-string count, because a
  second `<h2>` there is a panel heading.

- **Adversarial hardening 2 — the field check is per route.** `checkFieldRows` now walks the
  templates the route is *built from* (`routeTemplates`: the route template plus its `{{template}}`
  includes, transitively) through `fieldClassViolations`, so a per-surface row class is reported
  against the page that renders it, not against the concatenated corpus. The corpus-wide scan stays.
  Limit stated rather than hidden: a row wrapper whose class does not contain "field" (a
  `settings-row`) is still invisible to it — that remains the reviewer's P2.

- **Adversarial hardening 3 — the `:root` inventory.** `cssDeclarations` is now a filter over a new
  `parseDeclarations`, and `rootDeclarations` returns the declarations it used to skip.
  `rootDeclarationAllowlist` freezes all **55** (`color-scheme`, 36 light tokens, 17 dark
  redeclarations, and `--bulk-bar-height` from the width query), each with a family argument
  (`reasonRootColorScheme`/`Palette`/`GlyphSlot`/`Radius`/`Measure`/`SpaceRung`/`Control`/`Pane`/
  `TitleStep`/`BulkBar`). `TestAppCSSRootDeclarationsAreInventoried` fails on an unlisted `:root`
  declaration, on an entry with no reason or a non-`:root` selector, and on a stale entry; a
  four-case table proves the scan reports an invented token and not the grammar's own.

- **Adversarial hardening 4 — the ratchet states its own strength.** The `rawLengthAllowlist` doc
  comment now says what it is (a tripwire against a careless literal — the surface that invents a
  number because the vocabulary had no word for it) and what it is not (a defence against a
  determined author: reasons are only machine-checked for non-emptiness, two are general enough to
  copy, vh/`ch`/% are unread, and none of the frozen values is thereby good). Also added: a
  **reverse check** — every inventory key must still match a declaration in the served sheet — which
  kills both stale-entry rot and a vacuous pass if the parse ever returns nothing, plus a
  non-empty-served-declarations guard.

- **Rigour P1 — the longhand margin regression is fixed.** `declaredValue(decls, "margin")` is gone
  from the compose pin. `declaredVerticalMargin` reads the shorthand, `margin-block`,
  `margin-block-start`, `margin-block-end`, `margin-top` and `margin-bottom` and returns the property
  it found, so `margin-top: var(--space-1)` is caught; `zeroesVerticalMargins` requires the reset to
  zero *both* sides (the shorthand or the block form reading `0`), so `#compose-status > * {
  margin-top: 0 }` now fails where it would have passed.

- **Rigour P1 — the empty-table guard.** Pinned count 10 + a fatal on an empty table (see above).
  `templateClassTokens` fails when its two globs match nothing. `checkBackLink`'s placement case is
  guarded on the heading existing, so a missing heading no longer prints a spurious ordering error.

- **Rigour P2 mirror + report-only limit.** `checkFieldRows` fails a row that sets both `fields:
  true` and `noFields`, mirroring `checkPanel`. `checkPanel`'s known limit (it reads the first
  element line and its first class attribute, so a two-line wrapper tag would evade the
  panel+exemption check) is now stated in a comment on the function rather than left implicit.

- **Help page measured.** `help` is **not** a capture page in `tools/browser-smoke/cmd/shots` (the
  table is login, mail, search, compose, calendar, settings, contacts, filters + variants), so it was
  not screenshotted. Served instead from a build of this tree on `:8082` (seeded `test1`, logged in as
  `test1`): `GET /help` → 200 with `class="help"` and `<h1 id="help-title">Keyboard shortcuts</h1>`,
  and the served `/static/app.css` carries both new rules. Sheet arithmetic: `--text-title: 1.1rem`
  against the default 16px root = **17.6px** (cap height ≈ 0.72em ≈ **12.7px**), i.e. the same 13–14px
  ink band ticket 01 measured on the other pages; before the fix the UA `h1 { font-size: 2em }`
  resolved against the 15px body size = **30px** (cap ≈ 21.6px), so the title was 1.7× too large.
  `:8080` was never touched; the `:8082` process was killed.

- **Red probes (all fired, all restored).** P17 `.help h1` loses `font-size` → "help's heading is not
  sized by the shared title step: .help h1 does not consume --text-title…". P18 `.error h1` loses it →
  "error's heading is not sized by the shared title step…". P19 help heading duplicated with a
  different id → "help renders 2 `<h1>` elements, want exactly one…". P20 the *same* heading twice →
  "help renders its heading `<h1 id="help-title">` 2 times, want exactly one…". P21 error heading
  deleted → "error renders its heading `<h1>Something went wrong</h1>` 0 times…". P22 `shellRoutes()`
  emptied → "the shell route table is empty; the positive gate would pass without asserting a single
  page". P23 help row deleted → "the shell route table lists 9 routes, want 10…". P24
  `class="compose-field"` injected in compose.html → "compose builds its form from the class token(s)
  [compose-field]…". P25 help row given `fields: true` → "help both claims field rows and explains why
  it has none…". P26 the globs made to match nothing → "the template scan matched no files…". P27
  `--anything: 3rem` added to `:root` (and consumed by `.help h1`) → ":root { --anything: 3rem } is a
  grammar decision the inventory does not list…" **and** ".help h1 does not consume the shared title
  step". P28 stale raw-length entry → ".nothing { padding: 9rem } is inventoried but the served sheet
  states no such declaration…". P29 stale `:root` entry → ":root { --gone: 2rem } is inventoried but
  the served block states no such declaration…". P30 `#compose-status .saved { margin-top:
  var(--space-1) }` → ""#compose-status .saved" gives a child of a reserved slot the vertical margin
  margin-top: "var(--space-1)", which grows the slot". P31 the reset as `margin-top: 0` →
  ""#compose-status > *" does not zero the child's margin (margin-top)…". P32 filters' heading deleted
  → the two heading messages only, no spurious back-link ordering error.

- **Gate exit codes (pass 2).** `go test -count=1 ./internal/server/` 0 · `gofmt -l .` 0 (no files) ·
  `CGO_ENABLED=0 go build ./...` 0 · `go vet ./...` 0 · `go test -count=1 ./...` 0 (includes
  `tests/integration`, 48.5s). No existing assertion deleted or weakened:
  `TestHelpPageRendersProseContainer`, the three `class="error"` assertions in
  `error_responses_internal_test.go`, `TestAppCSSLimitsProseMeasure`, `TestAppCSSFieldIsOnePrimitive`,
  `TestAppCSSDocumentsStackingOrder` (still four `z-index` values) and `declaredValue` are untouched;
  `TestAppCSSTitlesShareOneStep` and `TestTemplateFieldClassesAreThePrimitive` were *extended*.

- **Post-seed IMAP count (pass 2).** Immediately after the runs: `scripts/seed-mail.sh test1` →
  "test1: appended 50 fixture messages"; IMAP implicit-TLS `SELECT INBOX` on
  `mail.assilvestrar.club:993` → `OK MESSAGES = 50` (non-zero). `/mail` was not curled.

- `**Status:**` left `open`; `static/app.css` is the only product file changed (no template edit was
  needed); no commit, push, tag or stash; nothing staged; `:8080` untouched.

- **Close-out (2026-10-06) — resolved.** Both closure reviews are in, every finding they raised is
  closed, and the last three one-loop fixes landed in the same change.

  *Artifacts and verdicts.* `ticket-10-pass.md` (pass 1) → CHANGES REQUESTED;
  `ticket-10-followup.md` (the fix pass) → re-reviewed; `review-ticket-10-rigor.md` → CHANGES
  REQUESTED; `review-ticket-10-adversarial.md` → CHANGES REQUESTED; then the closure pair,
  `review-ticket-10-closure-rigor.md` → **APPROVE WITH FIXES** and
  `review-ticket-10-closure-adversarial.md` → **APPROVE WITH FIXES**. The fixes those two closure
  reviews prescribed are the three below; nothing either marked CLOSED was touched (the route table
  and its pinned count, the `/help` and `.error` title rules, the per-route field scan, the `:root`
  inventory, the reverse loops and the honesty comment all read as reviewed).

  *The P1 the gate found by existing.* `/help` is a registered page route (`routes.go:103`) that was
  never in the grammar: no `.page` wrapper, no `.help h1` rule, so its heading rendered at the UA
  default **30px against every other page's 17.6px** — an eight-page gate that had been asserting
  over seven pages plus one it never looked at. Fixed by adding `.help h1` and `.error h1` consuming
  `var(--text-title)`, which the reviewer judged the grammar's own solution — the fifth and sixth
  instance of the existing "a surface that is not the page column names the step directly" pattern
  (`.login h1`, `.mail-toolbar h1`, `.search-toolbar h1`, `.calendar h1`) — and not a special case.
  Giving the help page the `page` class was rejected on live evidence: it fails
  `TestHelpPageRendersProseContainer`, which pins the literal `class="help"`, and `.page` sits later
  in the sheet at equal specificity, so its measure rule would silently override the `72ch` measure
  `TestAppCSSLimitsProseMeasure` pins — two live pins lying while the rendered page lost the measure
  they describe.

  *The route table.* Now **10** rows (login, mail, search, compose, calendar, settings, contacts,
  filters, help, error) with the count pinned at `wantRoutes = 10`, so a new page cannot be added
  without updating the table, and an emptied table fails instead of running zero subtests.

  *The ratchet.* 163 raw-length triples plus a 55-entry `:root` inventory, each entry carrying a
  reason, both with reverse loops so a stale entry fails the build; joined by the honesty comment
  stating that this is a tripwire against a careless literal and not a defence against a determined
  author, and naming the actual holes (reasons machine-checked only for non-emptiness,
  `reasonTypeStep`/`reasonRung` copyable, `vh`/`ch`/`%` unread, frozen values not thereby good).

  *Rigour findings closed.* The longhand regression (`declaredVerticalMargin` now reads all six
  vertical spellings), the empty-table guard, the reverse inventory loops, and the
  `fields`+`noFields` symmetry.

  *The three final fixes.* (1) Fail-open: the reserved-slot pin returned the **first** spelling it
  found, so a child stating `margin: 0; margin-top: var(--space-1)` resolved to `("margin", "0")` and
  passed while CSS gave it a top margin. The scan now collects every vertical margin the block
  states (`declaredVerticalMargins`, over `declaredValues`) and fails if **any** is non-zero. Probe:
  that child added to the compose section → ""#compose-status .error" gives a child of a reserved
  slot the vertical margin margin-top: "var(--space-1)", which grows the slot". (2) Fail-closed: the
  check demanded the bare value `"0"`, rejecting `margin: 0 auto` even though its vertical components
  are zero. `verticalSides` now expands the shorthand as CSS does (one value is all four sides, two
  are vertical then horizontal, three put the second on the inline axis, four run top/right/bottom/
  left) and the reset is held to a declaration that covers both sides with zero. Probes: `margin: 0
  auto` and `margin: 0 auto 0 auto` **pass**; `margin: 0 0 var(--space-1)` and `margin: auto`
  **fail** — ""#compose-status .saved" gives a child of a reserved slot the vertical margin margin:
  "0 0 var(--space-1)", which grows the slot" and the same for `margin: "auto"`. A value whose own
  parts hold spaces (a `calc`) is read as its space-separated parts and so fails closed. (3) The
  second-`<h1>` guard was skipped for the `error` row: `strings.Cut(<h1>Something went wrong</h1>,
  " ")` yielded `<h1>Something`, which is not `<h1`, so the element count silently did nothing for
  that route. The tag now comes from `headingTag`, a prefix test for `<h1 ` / `<h1>`. Probe: a second
  `<h1>Or maybe not</h1>` injected into `error.html` → "error renders 2 `<h1>` elements, want exactly
  one: a page has one top-level heading, and a second one titles the page twice without appearing in
  the table"; injecting the same into each of the other eight `<h1>` routes fires the identical
  message, so the count runs on all nine `<h1>` rows. Compose is the tenth row and stays out by
  design, not by accident: its declared heading is an `<h2 id="compose-title">` sub-view of the
  mailbox, and `TestHeadingTagReadsEveryDeclaredHeading` pins exactly that split. Both new tests are
  kept, not just probed: `TestDeclaredVerticalMarginsReadEverySpelling` (nine cases, both directions)
  and `TestHeadingTagReadsEveryDeclaredHeading`.

  *What the gate cannot cover, recorded as a limit rather than a gap.* Rendered pixels — rhythm,
  alignment, overflow — belong to the shots harness; hover and focus are checked structurally only;
  and a new route joins the table by hand, because the table is the gate's whole input and a scan of
  `routes.go` would be a different, weaker test.

  *Gate exit codes (final pass).* `go test -count=1 ./internal/server/` 0 · `gofmt -l .` 0 (no files) ·
  `CGO_ENABLED=0 go build ./...` 0 · `go vet ./...` 0 · `go test -count=1 ./...` 0 (includes
  `tests/integration`, 48.7s). Immediately after: `scripts/seed-mail.sh test1` → "test1: appended 50
  fixture messages"; IMAP implicit-TLS `SELECT INBOX` → `OK MESSAGES 50` (non-zero). `/mail` was not
  curled.

  *Commit.* One commit, `v1.10: positive structural gate (ticket 10)`. No push, tag, amend, rebase,
  reset or stash; `:8080` untouched.
