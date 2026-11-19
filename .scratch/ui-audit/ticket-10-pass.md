# Ticket 10 pass — the positive structural gate

**Status:** implemented, `**Status:**` left `open` for the reviewer.
**Files:** `internal/server/page_shell_css_test.go` (widened, +869), `internal/server/compose_css_test.go` (ticket 07's reserved-slot pin, 16 lines changed). No `static/app.css`, no template, no handler was edited to make an assertion pass.

## Where each gate item landed

| Item | Test / helper | Notes |
|---|---|---|
| 1. Every form surface carries `panel`, exemptions asserted with a reason | `TestEveryRouteRendersTheShellPrimitives` + `shellRoutes()` table, `(*shellRoute).checkPanel` | 8 rows. **Five** carry `panel` (search, compose, settings, contacts, filters); **three** are exempt with a printed reason: login (`.login` paints it; `panel` would double-paint), mail (the mailbox *is* the shell — its surfaces are the two panes), calendar (its event form is a sub-view; the fieldset paints nothing). The test fails on an exemption with an empty reason, on a row that both carries and exempts, and on a wrapper that carries `panel` while claiming the exemption. |
| 2. Every field row uses `.field`; templates scanned for the retired classes as whole class tokens | `TestTemplateFieldClassesAreThePrimitive`, `templateClassTokens`, `classAttributes`, `fieldClassViolations`, `fieldClassAllowlist` | Reads `*.html` + `partials/*.html` from `webmail.Templates()` via `fs.Glob`, extracts `class="…"` values only (so `<fieldset>` and the words "hidden fields" are never read), and fails on any class token containing `field` that is not `field`/`field--wide`/allowlisted. One allowlist entry (`settings-field-error`, "an error message node … not a field row"); empty reasons fail. `TestAppCSSFieldIsOnePrimitive`/`fieldClassSelector` are untouched and not duplicated — the sheet half stays there, this is the template half. |
| 3. Frozen inventory of raw `px`/`rem` literals — a ratchet | `TestAppCSSRawLengthsAreAllowlisted`, `rawLengthAllowlist`, `cssDeclarations`, `rawLengthViolations`, `statesRawLength`, `structuralLengths` | **163 triples**, grouped by reason (54 `reasonRung`, 46 `reasonTypeStep`, 12 `reasonGlyphSquare`, 9 `reasonRing`, 9 `reasonCalendarGeometry`, 6 `reasonRowTrack`, 4 `reasonPill`, 4 `reasonTouch`, 3 `reasonFlexFloor`, 3 `reasonOuterMargin`, 2 `reasonDensity`, 2 `reasonClearance`, and 8 one-offs). Every entry carries a reason const that *argues*, and an empty reason fails the test. The doc comment says plainly what the ratchet is and is not: it stops growth, it does not reduce the existing count. |
| 4. Every page template renders the shell markers, per route | `shellRoutes()` + `checkHeading` / `checkBackLink` / `checkFieldRows` | Per route: the heading element (id and all) and the sheet rule that sizes it consumes `--text-title`; `.section-back` renders exactly once, in the declared shape, before the heading. Nine routes' markers, one table. |
| 5. Close ticket 07's substring hole | `declaredValue` (new, in `page_shell_css_test.go`) used by `TestAppCSSComposeReservedSlotsPinTheirChildren` | The three `strings.Contains(decls, "margin: 0")` checks now parse the declaration and compare the value to `0`. Red-probed: `margin: 0 0 var(--space-1)` is now reported (see P12). |
| 6. State what the gate does not cover | comment on `rawLengthAllowlist` | Declarations only (a length inside a `calc()` in a `:root` token is not seen); no percentages/viewport units/`ch`; nothing about rendered pixels — rhythm, alignment and overflow are the shots harness's job; hover and focus are covered structurally only. |

### The inventory: size and how it is justified

Measured from the served sheet, not the file: 1227 declarations outside `:root`, 163 of them state a non-structural `px`/`rem` length. It is grouped by reason so the table reads as ~21 arguments rather than 163 numbers:

- `reasonRung` (54) — insets and small caps below the ladder's first rung (0.25rem). The ladder is the *gap* scale; moving these onto it is a spacing pass, not this ratchet's job.
- `reasonTypeStep` (46) — the small-text scale (0.7–1.15rem) below the title step ticket 01 tokenised. Folding it into `:root` is a typography pass.
- `reasonGlyphSquare` (12) — the drawn square of one state glyph (`--glyph-slot` reserves 1.25rem).
- `reasonRing` (9) — the 2px ring and its inward offset.
- `reasonCalendarGeometry` (9) — month-cell 5rem, hourgrid 24rem/3.5rem, time column 7.5rem, resize 6px, depth bar 3px.
- `reasonRowTrack` (6), `reasonPill` (4, `999px`), `reasonTouch` (4, the 44px step), `reasonFlexFloor` (3), `reasonOuterMargin` (3), `reasonDensity` (2), `reasonClearance` (2), plus 8 one-offs (body `15px`, the underline's 2px, `-9999px` skip-link parking, the `-1px` clip offset, `kbd` 4px, the dialog inset, the login card width, the pinned `30rem` measure literal).

Structural values are a documented rule, not silence: `1px` (the hairline edge step) is exempt by `structuralLengths`; `0` needs no entry because it is written without a unit; `%`, `vh`/`dvh`, `ch` and `fr` resolve against the box, the window or the font and are outside the scan; `:root` blocks are skipped by design (the grammar declares its literals there) as is any at-rule prelude, so `@media (max-width: 48rem)` is never read as a value.

## Red probes — every assertion was made to fail

Each row: what was mutated, the message that printed, then restored (`git checkout --` for the sheet/templates, backup copy for the test file). Nothing is left mutated; `git status` shows only the two test files.

| # | Probe | Message printed |
|---|---|---|
| P1 | dropped `panel` from search-page's form | `search does not render class="search-form panel", so its form surface paints itself with rules of its own and drifts from the other pages:` |
| P2 | added `panel` to login's wrapper | `login's wrapper carries .panel as well as its exemption (login is the anonymous centred card: .login paints it, …), so the box is painted twice:` |
| P3 | blanked calendar's `exempt` | `calendar carries no .panel and no reason; an exemption with no argument is the drift the panel exists to stop` |
| P4 | renamed every `.field` row in compose.html | `compose renders no .field row, so its labels and controls are placed by markup the grammar cannot see:` |
| P5 | login `h1` → `h2` | `login does not render its heading <h1 id="login-title">, so the page has no title for assistive technology or for the title step` |
| P6 | `.page h1` font-size → `1.2rem` | `settings's heading is not sized by the shared title step: .page h1 does not consume --text-title, so the page reads at a size of its own:` (also contacts, filters) |
| P7a | deleted filters' back link | `filters renders no .section-back link, so the page offers no way back to the mailbox` |
| P7b | moved filters' back link below the `h1` | `filters places its back link after its heading, so the headings push the way back out of first position in the tab order` |
| P8 | injected `class="field contact-field"` into contacts.html | `partials/contacts.html states the class token(s) [contact-field]; a field row is .field, and a per-surface row class is how the seven label placements this phase removed came back:` |
| P9 | blanked the field allowlist's reason | `the field allowlist lets "settings-field-error" through with no reason; an entry with no argument is a name, not a decision` |
| P10 | injected `padding: 0.4rem` into `.search-form` | `.search-form { padding: 0.4rem } states a raw length no grammar token provides and the inventory does not excuse: take a token, or add {.search-form padding 0.4rem} with the argument for it` |
| P11 | blanked an inventory reason (`kbd` 4px) | `kbd { border-radius: 4px } is excused with no reason; a literal without an argument is the drift the ratchet stops` |
| P12 | `#compose-status > *` margin → `0 0 var(--space-1)` | `"#compose-status > *" does not zero the child's margin, so a swapped-in paragraph's UA margin collapses through the slot and grows the reserved track:` — and, from the loop, `gives a child of a reserved slot the margin "0 0 var(--space-1)", which grows the slot:` |
| P13 | added a `.field` row to mail.html | `mail renders a .field row although its row claims no form of its own (the mailbox's only forms are the sign-out and compose buttons, …)` |
| P14 | added a `.section-back` to mail.html | `mail renders a .section-back link although the table gives it none, so a page outside the mailbox has a way back the table does not describe` |
| P15 | duplicated filters' back link | `filters renders 2 .section-back links, want exactly one` |
| P16 | gave contacts both `panel` and an exemption | `contacts both carries class="contact-form panel" and claims an exemption; one of the two is stale` |

The scan's own table (`TestRawLengthScanReportsWhatItClaims`) also proves the pass path, so the ratchet cannot pass by reporting everything: `:root` literals, unitless zero, `1px`, `50%`/`100dvh`/`72ch`, a width query's condition, an already-inventoried triple and one-literal-read-once (`999px`, not `99px`) are all *not* reported, while an injected `padding: 0.4rem`, an unlisted `999px` pill and `outline-offset: -2px` are.

## Findings (reported, not worked around)

1. **Ticket text vs the landed tree — panel exemptions.** This ticket's Design and Acceptance say `panel` on all eight routes but login. Ticket 01 landed a wider decision, pinned by `TestPageShellTemplatesNameThePanel` (`page_shell_css_test.go`): the mailbox has no form surface of its own and the calendar's event form is a sub-view, so neither takes `panel`. Asserting `panel` on those two would have forced a template/CSS change, which this ticket may not make. The gate therefore carries **three** exemption rows, each with its printed reason, and its own test asserts the reason exists. If the reviewer wants the ticket's narrower statement instead, the change belongs to a template ticket, not here.
2. **The ticket's day-one red state no longer exists.** Acceptance says the red state "fails on the current tree for at least the compose and search routes". It does not: tickets 01–09 already landed the primitives, so all eight rows pass on `HEAD`. The red state is proven by probes instead (P1–P16 above), each of which fires the specific message.
3. **Not a render, a template scan.** The ticket asks for the routes to be *rendered* through `web.New(webmail.Templates())`. The eight routes need the handler fixtures (`settingsServer`, `contactsTestServer`, `filtersTestServer`, `calendarTestServer`, `identityTestStore`), which all live in `package server` (`*_internal_test.go`), not in `server_test`; and the field rows on five routes sit behind data conditionals, so a zero-data render would assert on markup the template skips — a green test that proves nothing. The gate reads the template source per route instead, which is the same markup the browser receives, and asserts the panel token, the field rows, the heading, the title rule and the back-link placement/shape on each. Flagged as a deliberate deviation for the reviewer.

## Assertions deliberately not added

- **No "every template file is in the route table" test.** The template set contains 20+ fragments (message bodies, list rows, dialogs), and nothing structural distinguishes a "page" from a fragment; a test that guessed would either be vacuous or block legitimate fragments. A new route therefore joins the table by hand — stated rather than papered over.
- **No rendered-pixel assertions.** Rhythm, alignment and overflow are not testable here (item 6's comment says so); the shots harness owns them.
- **No assertion that the inventory shrinks over time.** The ticket explicitly forbids demanding the existing literals be converted; the table comment tells the next author to delete an entry in the same change that removes the literal.
- **No duplicate of `TestAppCSSFieldIsOnePrimitive` / `fieldClassSelector`.** The sheet-side retired-class scan stays where ticket 02 put it; this pass adds only the template side.

## Gate

| Command | Exit |
|---|---|
| `go test -count=1 ./internal/server/` | 0 |
| `gofmt -l .` (no output) | 0 |
| `CGO_ENABLED=0 go build ./...` | 0 |
| `go vet ./...` | 0 |
| `go test -count=1 ./...` (incl. `tests/integration`, 48.9s) | 0 |

Post-seed check: `scripts/seed-mail.sh test1` → `test1: appended 50 fixture messages`; IMAP `SELECT INBOX` over implicit TLS against `mail.assilvestrar.club:993` → `OK MESSAGES = 50` (non-zero). `/mail` was not curled.

No existing assertion was deleted or weakened. One changed shape, named here: `TestAppCSSComposeReservedSlotsPinTheirChildren`'s three `margin: 0` substring checks now parse the declaration (`declaredValue`) and compare the value to `0`; a child rule that states *no* margin now passes, because it inherits the `#compose-status > *` reset — that is the property the substring form was reaching for, and the new form additionally catches `margin: 0 0 var(--space-1)` (P12), which the old one passed.

`TestAppCSSDocumentsStackingOrder` is untouched and still counts exactly four `z-index` values. No commit, push, tag, stash; nothing staged; `:8080` untouched.
