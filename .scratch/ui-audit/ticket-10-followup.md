# Ticket 10 — follow-up pass (adversarial + rigour reviews)

Working tree: `internal/server/page_shell_css_test.go`, `internal/server/compose_css_test.go`,
`static/app.css`, the ticket file. No template was edited. No commit, push, tag or stash; nothing
staged; `:8080` untouched.

## 1. The P1: `/help`'s h1 rendered at the browser default — verified, then fixed

Verified from source, claim by claim (the reviewer's `/help` line number is off by ten):

| Claim | Verdict | Evidence |
|---|---|---|
| `/help` is a registered full-page route | **confirmed** | `internal/server/routes.go:103` `GET /help` → `requireAuth(handleHelp)`; `internal/server/help.go:25` calls `r.render.Render(w, r, "help", …)`, and `internal/server/web/render.go` wraps every non-htmx response in `{{define "base"}}`. (Reviewer cited line 115; that is `/calendar`.) |
| its wrapper is `class="help"`, not `.page` | **confirmed, mechanism corrected** | `templates/partials/help.html:2` `<section class="help" …>`. `templates/base.html` wraps `{{.Body}}` in a bare `<main id="main">`, so there is **no `.page` element in the layout at all** — each surface supplies its own `page` class. The page is not "nested wrong"; it has no page column. |
| no `.help h1` rule anywhere in `app.css` | **confirmed** | the only `.help` rule is `app.css:290` (`max-width: 72ch; margin: 2rem auto; padding: 0 1rem`); `.page h1` (`app.css:1579`) needs a `.page` ancestor and cannot match it. `cssRule(".help h1")` did not exist. |
| `partials/error.html` is a second such page | **confirmed as a page, corrected as a route** | it is not in `routes.go`; it is rendered by `renderError`/`Recover` (`internal/server/middleware.go:99`) into `#main`, and as the htmx fragment swapped into a pane. Same defect: `<section class="error" role="alert"><h1>…`, no `.error` rule, no `.error h1` rule. |

Live consequence: the UA sheet's `h1 { font-size: 2em }` resolved against the 15px `body` size →
**30px title** where every other page title is `--text-title: 1.1rem` = **17.6px**. The title was 1.7×
too large, i.e. exactly the drift ticket 01 exists to stop, on a page no gate item could see.

### The fix

`static/app.css` gains, in the prose section:

```css
.help h1 { margin: 0 0 var(--space-3); font-size: var(--text-title); }
```

and, under a new `/* == surface: error == */` banner, `.error h1` with the same two declarations.
Both selectors join `TestAppCSSTitlesShareOneStep`'s pinned list.

**Why this shape and not the `.page` wrapper.** The grammar already answers this exact case four
times — `.login h1`, `.mail-toolbar h1`, `.search-toolbar h1`, `.calendar h1` are surfaces that are
not the page column and name the step directly. Giving `/help` the `page` class was tried and
rejected on evidence: (a) `TestHelpPageRendersProseContainer` pins the literal `class="help"`, so
`class="help page"` fails an assertion neither reviewer faulted; (b) `.page` (line 1567) states
`max-width: calc(var(--measure-form) * 2 + var(--pane-gap))` **after** `.help` in the sheet with the
same specificity, so the page column would silently override the `72ch` prose measure that
`TestAppCSSLimitsProseMeasure` pins — every pin stays green while the rendered page loses the
measure they describe. `error.html` cannot take the page column either: the same template is the
fragment swapped into a pane, where a centred page column is a box inside a box. Recorded here
because the task preferred the wrapper, and the wrapper is the one option that makes two live pins
lie.

## 2. The two new route rows

`shellRoutes()` is ten rows, and the count is pinned (`const wantRoutes = 10`).

| name | panel | fields | heading | titleRule | back link |
|---|---|---|---|---|---|
| `help` | exempt: "a prose column with no form surface… the 72ch measure … is its container" | `noFields` | `<h1 id="help-title">` | `.help h1` | none (reached from the mode-bar keymap and the help dialog) |
| `error` | exempt: "one alert section with no form; rendered into `#main` as a page and into a pane as a fragment, so a panel would paint a box inside a box" | `noFields` | `<h1>Something went wrong</h1>` | `.error h1` | none (a failed request has nowhere to return to) |

Neither exemption is silence: both carry a printed reason, and `checkPanel` asserts the wrapper
wears no `panel` token.

## 3. The adversarial hardenings

1. **Headings counted** — `checkHeading` counts the declared heading string (exactly once) and, when
   the title is an `<h1>`, counts `<h1` in the template (exactly once). Compose's `<h2>` sub-view
   title is held to the exact-string count only (its second `<h2>` is a panel heading).
2. **Field check per route** — `checkFieldRows` runs `fieldClassViolations` over
   `routeTemplates(route.template)` (the route template plus its `{{template}}` includes,
   transitively), so a per-surface row class is reported against the page that renders it. The
   corpus-wide `TestTemplateFieldClassesAreThePrimitive` stays. Stated limit: a wrapper whose class
   does not contain "field" (`settings-row`) is still invisible — the reviewer's P2, unchanged.
3. **`:root` frozen** — `cssDeclarations` is now a filter over `parseDeclarations`, and
   `rootDeclarations` returns what it used to skip. `rootDeclarationAllowlist` freezes **55**
   declarations (`color-scheme`, 36 light tokens, 17 dark redeclarations, `--bulk-bar-height` from
   the width query), each with a family argument. `TestAppCSSRootDeclarationsAreInventoried` fails on
   an unlisted `:root` declaration, on a blank reason, on a non-`:root` selector, and on a stale
   entry; `TestRootDeclarationScanReportsWhatItClaims` proves the report both ways.
4. **Honest strength** — the `rawLengthAllowlist` doc comment now says plainly: a tripwire against a
   careless literal, not a defence against a determined author (reasons are only machine-checked for
   non-emptiness, two are general enough to copy, vh/`ch`/% unread, and no frozen value is thereby
   good), plus the `:root` route out is now closed.

## 4. The rigour findings

- **P1 longhand regression** — `declaredValue(decls, "margin")` is gone from the compose pin.
  `declaredVerticalMargin` reads `margin`, `margin-block`, `margin-block-start`, `margin-block-end`,
  `margin-top`, `margin-bottom` and returns the property it found; `zeroesVerticalMargins` requires
  the reset to zero both sides (shorthand or block form reading `0`), so `margin-top: 0` as the
  reset fails too.
- **P1 empty table** — `len(shellRoutes()) == 0` is fatal and the count is pinned at 10.
  `templateClassTokens` fails when both globs match nothing.
- **P2 inventory rot / vacuous parse** — the reverse loop (every key must match a served declaration)
  in both `TestAppCSSRawLengthsAreAllowlisted` and `TestAppCSSRootDeclarationsAreInventoried`, plus a
  guard on a zero-length served declaration list.
- **P2 mirror** — `checkFieldRows` fails a row that sets both `fields: true` and `noFields`.
- **P2 report-only** — `checkPanel`'s known limit (first element line, first class attribute; a
  two-line wrapper tag would evade it) is now a comment on the function.
- **Cosmetic** — `checkBackLink`'s placement case is guarded on the heading existing, so a missing
  heading no longer prints a spurious ordering error.

## 5. The help page, measured

`help` is **not** a capture page — `tools/browser-smoke/cmd/shots/main.go` `pages` is login, mail,
search, compose, calendar, settings, contacts, filters plus four variant rows, so `-pages help` does
not exist and no chromedp probe was run.

Served instead from a build of this tree on `:8082` (nothing on `:8080` touched; the process was
killed afterwards): seeded `test1`, logged in as `test1` with a cookie jar, then

- `GET /help` → **200**, body contains `class="help"` and `<h1 id="help-title">Keyboard shortcuts</h1>`;
- `GET /static/app.css` → serves `.help h1 { margin: 0 0 var(--space-3); font-size: var(--text-title); }`
  and `.error h1 { … }`.

Size from the sheet's arithmetic: `--text-title: 1.1rem` × 16px default root = **17.6px** (cap height
≈ 0.72em ≈ **12.7px**), which lands on the 13–14px ink band ticket 01 measured for the other five
pages. Before: UA `h1` at `2em` of the 15px body = **30px** (cap ≈ 21.6px). **30px → 17.6px**, i.e.
1.7× too large before, on the shared step now.

## 6. Red probes (each mutated, watched, restored)

| # | Mutation | Message that fired |
|---|---|---|
| P17 | `.help h1` loses `font-size` | `help's heading is not sized by the shared title step: .help h1 does not consume --text-title, so the page reads at a size of its own` |
| P18 | `.error h1` loses `font-size` | `error's heading is not sized by the shared title step: .error h1 does not consume --text-title…` |
| P19 | second `<h1>` with a different id in help.html | `help renders 2 <h1> elements, want exactly one: a page has one top-level heading, and a second one titles the page twice without appearing in the table` |
| P20 | the same `<h1 id="help-title">` twice | `help renders its heading <h1 id="help-title"> 2 times, want exactly one: a second copy titles the page twice and a missing one leaves it untitled` |
| P21 | error heading deleted | `error renders its heading <h1>Something went wrong</h1> 0 times, want exactly one…` |
| P22 | `shellRoutes()` returns nil | `the shell route table is empty; the positive gate would pass without asserting a single page` |
| P23 | help row deleted | `the shell route table lists 9 routes, want 10: a route that leaves the table leaves the gate, so adding a page means adding its row` |
| P24 | `class="compose-field"` injected in compose.html | `compose builds its form from the class token(s) [compose-field]; a field row is .field, and a per-surface row class is how the seven label placements this phase removed came back` |
| P25 | help row given `fields: true` | `help both claims field rows and explains why it has none; one of the two is stale` |
| P26 | the globs made to match nothing | `the template scan matched no files; an empty walk would pass every field-class assertion without reading a template` |
| P27 | `--anything: 3rem` on `:root`, consumed by `.help h1` | `:root { --anything: 3rem } is a grammar decision the inventory does not list: add it with the argument for it, or take an existing token` **and** `.help h1 does not consume the shared title step` |
| P28 | stale raw-length entry `{".nothing","padding","9rem"}` | `.nothing { padding: 9rem } is inventoried but the served sheet states no such declaration; a stale entry is an argument for a literal nobody chose` |
| P29 | stale `:root` entry `{":root","--gone","2rem"}` | `:root { --gone: 2rem } is inventoried but the served block states no such declaration…` |
| P30 | `#compose-status .saved { margin-top: var(--space-1) }` | `"#compose-status .saved" gives a child of a reserved slot the vertical margin margin-top: "var(--space-1)", which grows the slot` |
| P31 | reset written as `margin-top: 0` | `"#compose-status > *" does not zero the child's margin (margin-top), so a swapped-in paragraph's UA margin collapses through the slot and grows the reserved track` |
| P32 | filters' heading deleted | only the two heading messages; no spurious back-link ordering error (the cosmetic guard) |

All mutations were restored (backups in `/tmp`, `git status` re-checked).

## 7. Gate

| Command | Exit |
|---|---|
| `go test -count=1 ./internal/server/` | **0** (`ok … 4.8s`) |
| `gofmt -l .` | **0** (no files listed) |
| `CGO_ENABLED=0 go build ./...` | **0** |
| `go vet ./...` | **0** |
| `go test -count=1 ./...` | **0** (incl. `tests/integration`, 48.5s) |
| `scripts/seed-mail.sh test1` | `test1: appended 50 fixture messages` |
| IMAP `SELECT INBOX` (implicit TLS, :993) | `OK 50` — non-zero |

No existing assertion deleted or weakened: `TestHelpPageRendersProseContainer`,
`TestAppCSSLimitsProseMeasure`, `TestAppCSSFieldIsOnePrimitive`, `TestAppCSSDocumentsStackingOrder`
(still four `z-index` values), the three `class="error"` assertions in
`error_responses_internal_test.go` and `declaredValue` are untouched; `TestAppCSSTitlesShareOneStep`
and `TestTemplateFieldClassesAreThePrimitive` were extended (two selectors, one guard).

## 8. Residual / open

- `error`'s heading has no `id` and no `aria-labelledby` on its section; only the size was in scope.
- `checkPanel` still reads only the first element line and its first class attribute (commented).
- The field gate still cannot see a row wrapper whose class does not say "field".
- Heading, back-link and marker checks remain template-source matches: conditional markup passes
  unconditionally, and no route is rendered (the reason is unchanged from pass 1 — the field rows sit
  behind handler data).
- The `:root` inventory freezes the grammar as it stands; it audits nothing. `reasonRootPalette` and
  `reasonRootMeasure` are general enough to excuse a new token with a copy, exactly as the doc
  comment says of the raw-length reasons.
