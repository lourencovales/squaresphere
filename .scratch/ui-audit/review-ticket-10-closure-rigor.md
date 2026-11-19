All verification done. Here is the artifact and the reply.

---

# Ticket 10 — rigour closure check

Scope: only the findings in `review-ticket-10-rigor.md` and their fix in `ticket-10-followup.md`. Files read: `internal/server/compose_css_test.go`, `internal/server/page_shell_css_test.go`, `static/app.css` (the relevant rules). Nothing run; judged from source.

| Item | Status | Notes / exact remaining problem |
|---|---|---|
| P1 longhand regression | **CLOSED** | `declaredVerticalMargin` (compose_css_test.go:222) reads exactly `margin`, `margin-block`, `margin-block-start`, `margin-block-end`, `margin-top`, `margin-bottom` and returns the spelling found (`verticalMarginProperties`, :213–217). `zeroesVerticalMargins` (:235) requires the shorthand or block form to read `"0"`, so a `margin-top: 0` reset fails too. Child loop (:192) fails any child stating a non-zero vertical margin: `margin-top: var(--space-1)` → `ok && margin != "0"` → error (P30 probe message matches the format string at :193). `margin: 0`, `margin-block: 0`, and no-margin-at-all each pass the child loop correctly, and the no-margin pass is justified: the reset `#compose-status > * { margin: 0 }` exists in the sheet (app.css:3366–3368) and the reset assertion (:179) checks it. |
| P1 empty table | **CLOSED** | page_shell_css_test.go:895–902: `const wantRoutes = 10`, `len(routes) == 0` → `t.Fatal`, `len(routes) != wantRoutes` → `t.Errorf`. `shellRoutes()` (:782) contains exactly 10 rows (login, mail, search, compose, calendar, settings, contacts, filters, help, error), so the pin is right. Adding a row without bumping the count fails, and deleting one fails both the count and the count-vs-table shape. `templateClassTokens` fails when both globs match nothing (:1104–1107, `t.Fatal` on `len(names) == 0`; P26 message matches). |
| P2 inventory rot / vacuous parse | **CLOSED** | Raw-length ratchet: `if len(served) == 0 { t.Fatal(...) }` and the reverse loop building a `stated` set from `cssDeclarations(servedStylesheet(t))` and erroring on every `rawLengthAllowlist` key not stated (page_shell_css_test.go:1219–1242; P28 message matches). `:root` inventory: `len(declarations) == 0` fatal (:1391) plus the identical reverse loop over `rootDeclarationAllowlist` (:1395–1402; P29 message matches). Both would fail loudly on a stale key and on an empty parse. The reverse loop covers every key because it iterates the map and looks each key up in `stated`. |
| P2 symmetry | **CLOSED** | `checkFieldRows` (:958): `case r.fields && r.noFields != "": t.Fatalf("%s both claims field rows and explains why it has none; one of the two is stale", r.name)` — mirrors `checkPanel`'s both-claims case (:929) and the P25 probe message matches. |
| No new weakness | **PARTIALLY CLOSED** | No assertion was loosened: `declaredValue` is untouched, `TestAppCSSTitlesShareOneStep`/`TestTemplateFieldClassesAreThePrimitive` were extended, and the six earlier red probes' code paths (declaredValue, checkPanel limits, field-class corpus test) read unchanged. `margin-inline` is correctly *not* treated as vertical (absent from `verticalMarginProperties`), and `margin: 0 0 var(--space-1)` correctly fails the child loop. Remaining problem: `margin: 0 auto` does **not** pass — the child loop requires the value to equal `"0"` exactly (:192), so a horizontal-auto shorthand false-fails (fail-closed; pre-existing shape, not a loosening). See New weaknesses. |

## New weaknesses

- **P2 (fail-open, latent) — `declaredVerticalMargin` returns the first spelling in *candidate-list* order, not the effective value.** `compose_css_test.go:222–229` iterates `verticalMarginProperties` and returns on the first hit, and `declaredValue` (page_shell_css_test.go:1535) likewise returns the first matching line. A child rule stating both `margin: 0; margin-top: var(--space-1)` resolves to `("margin", "0")` → the child loop passes while CSS gives the child a non-zero top margin — the slot grows. The same shape defeats `zeroesVerticalMargins` for a reset written `margin: 0; margin-top: 1rem`. Not a regression (the old `declaredValue(decls, "margin")` form passed the same block), and no served rule uses it today (app.css 3330–3374, 1417–1424 checked), but it is a fail-open hole in exactly the guard the fix strengthened. Smallest fix: in the child loop, check *every* vertical margin spelling in the block and fail if any is non-zero (collect all matches instead of returning the first), and for the reset require every stated vertical margin to zero both sides.
- **P2 (report-only) — shorthand forms other than the bare `0` false-fail a child rule.** `margin: 0 auto` (vertical zeros, horizontal auto) returns `"0 auto" != "0"` and is flagged, as would `margin: 0px` be. Fail-closed, so it cannot grow the slot; it only bites a future rule the sheet does not contain. Fix with the same loop as above: treat a shorthand as zeroing when every space-separated component is `0` (auto included).

Red probes: plausible. P22/P23 match the literals at :898/:901; P25 matches :959; P26 matches :1105; P28/P29 match the reverse-loop messages; P30 matches :193 (`%q gives a child of a reserved slot the vertical margin %s: %q, which grows the slot`); P31 matches :180 with `verticalMarginName` naming `margin-top`; P17–P21 match :1029, :1025, :1018; P27 matches the `:root` violation message at :1386. All format strings and argument orders line up.

## Verdict

**APPROVE WITH FIXES** — both P1s and both workable P2s are closed with live, message-matching checks; the two remaining items are a latent fail-open combined-spelling evasion and a fail-closed false positive on non-bare-zero shorthands, both one-loop fixes in `declaredVerticalMargin`'s consumers and neither reachable by any declaration the sheet states today.

---

**Reply:**

Verdict: APPROVE WITH FIXES.
1. P1 longhand regression — CLOSED.
2. P1 empty table — CLOSED (wantRoutes=10 is correct; templateClassTokens zero-match guard present).
3. P2 inventory rot / vacuous parse — CLOSED (reverse loop + zero-length guard on both raw-length and `:root` inventories).
4. P2 symmetry — CLOSED (`fields`+`noFields` both-set case fails).
5. No new weakness — PARTIALLY CLOSED: no assertion loosened; `margin-inline` correctly not vertical; `margin: 0 0 var(--space-1)` fails; but `margin: 0 auto` false-fails (fail-closed, pre-existing) and a new latent fail-open: `margin: 0; margin-top: var(--space-1)` passes because `declaredVerticalMargin` returns the first spelling in candidate order, not the effective value (P2, no served rule uses it today).
Red probes: plausible — every quoted message matches a live format string.
Artifact: `/home/claude/webmail/.scratch/ui-audit/review-ticket-10-closure-rigor.md` (full content above; runtime persists it).