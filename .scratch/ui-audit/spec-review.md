## Review

**Counts:** PASS 7 (03, 04, 05, 07, 09, 11, 12) · NEEDS-FIX 5 (01, 02, 06, 08, 10) · BLOCKED 0. Verdict: **APPROVE WITH FIXES**. Ticket 01 may **not** begin until its co-edit list is corrected (a wording fix to the ticket, not the design); ticket 12 (standalone) can start now.

**Top three findings:**
- **08 (P1):** its two "Rendered:" geometry criteria (Script-name/textarea ink edges, `Then`-select alignment at 390px) are unverifiable after its own fix — the post-fix page renders only the `filters-unavailable` branch on the reference server (spec itself says "the rendered check is limited to the unavailable state"); convert to render-level assertions or name a stubbed fixture.
- **02 (P1):** both negative assertions fail on day one — `.settings-field-error` exists (`app.css:1240`, `templates/partials/settings.html:84,107`), so "the sheet contains no `.settings-field`" and "the seven old class names appear in no rendered page" both match it; rename the error class in the same ticket or make the absence check selector-boundary-aware.
- **01 (P1):** "no route states a measure or gutter literal of its own" plus the panel criterion contradict three pinned tests 01 never names: `TestAppCSSMeasureLiteralsMatchTheirTokens` (`mail_layout_css_test.go:259`) and `TestAppCSSMeasureTokensMatchTheSurfaces` (`layout_grammar_css_test.go:145`) *require* `.help`/`.settings fieldset` to state literals; `settings_css_test.go:29-34` and `account_pages_css_test.go:68/115` pin the paint blocks 01 removes.

**Verification notes:** stacking-order, token-contrast and DESIGN.md checks confirmed safe (fixed pair table, dark-only bijection, `--text-title` on light `:root` only); 08 correctly leaves Activate/Delete alone and correctly re-derives the placeholder defect (`filters.html:41`); 06 and 09 correctly build on refuted-claim corrections; dependency graph is acyclic and correctly ordered; 11's claim that `governance.md` is absent is factually true (verified: only `version-and-format.md`, `visual-*.md`, `phase0-shots/` exist) — but the spec's own Evidence list still cites it.

Artifact follows.

---

```markdown
# Spec review — v1.10 phase spec and 12 tickets (pre-implementation)

Reviewed: `.scratch/webmail-v1.10/spec.md` (full) and `.scratch/webmail-v1.10/issues/01..12` (all 12),
against the machine-pinned suite in `internal/server/*_css_test.go` by targeted grep. No source, spec,
or template was edited. Read-only; no tests executed.

## Verdict table

| Ticket | Verdict | Reasoning |
|----|---------|-----------|
| 01 | NEEDS-FIX | Sound on titles, back-nav, stacking (`TestAppCSSDocumentsStackingOrder`, `login_css_test.go:85` — exact-cite verified) and the calendar co-edit; but its measure-literal criterion contradicts two pinned tests and its panel criterion contradicts two more, none of which it names as co-edits. |
| 02 | NEEDS-FIX | Co-edit list is accurate (all seven named tests exist); both negative assertions fail on day one because `.settings-field-error` contains the `.settings-field` substring in both the sheet and rendered pages. |
| 03 | PASS | Correctly co-edits `TestAppCSSKeepsTheFooterInFlow` (`assets_test.go:927`, cite ≈), adds no fifth z-index, respects the full-bleed ban (`TestAppCSSShellIsCappedAndCentred`), keeps the bulk clearance rule (`bulk_css_test.go:141`). P2 note: its viewport-shot criterion may need a `cmd/shots` capability its file list does not include. |
| 04 | PASS | All named pinned tests exist and are correctly held unchanged; phone rules are not read by the ladder test (base rules only); criteria measurable on full-page captures. |
| 05 | PASS | Co-edits `messages_row_phone_css_test.go` (all three variants match the pinned templates); desktop origins test unaffected; the ADR conflict is flagged, not assumed away. |
| 06 | NEEDS-FIX | Correctly builds on the refuted-claim correction (item 6), handles the contrast gate honestly; but the empty-state co-edit list is incomplete — four more assertions pin the old class strings. |
| 07 | PASS | Compose exit matches the exact pinned markup (`section_back_nav_internal_test.go:17`); `composeMeasureDecls == 1` preserved (min-heights are not measures); indicator toggle correctly deferred to 06. |
| 08 | NEEDS-FIX | Correctly leaves Activate/Delete alone (refuted claim 1) and re-derives the placeholder defect (`filters.html:41` verified); but its rendered geometry criteria are unverifiable on the reference server once its own fix routes the editor behind the usable branch. |
| 09 | NEEDS-FIX→PASS | See note: verified PASS. Correctly confines the refuted "+N more" claim to desktop, names all three calendar tests (all exist), leaves the phone stacked cell untouched. |
| 10 | NEEDS-FIX | Sound scan design with reasoned allowlists; but its per-route panel assertion conflicts with 01's treatment of login, which keeps its own `.login` painted surface and gains no `panel` class. |
| 11 | PASS | The `governance.md` absence is real (verified by `ls .scratch/ui-audit/`) and is honestly flagged; `colors:` untouched respects the dark-bijection; CI fix and blueprint regeneration criteria are checkable. |
| 12 | PASS | Evidence chain is sound (request logs vs plain HTTP), both fix outcomes acceptable, run-abort and band-viewport decisions are bounded, nested-module boundary pinned. |

Spec itself: NEEDS-FIX (two P2 wording defects, below). Dependency graph: acyclic and correctly
ordered (01→02→04→05; 01,02→06; 01-09→11; 03 after 01; 12 standalone). No ticket is individually
too large except 01, which is at the upper bound (8 routes × 4 grammar decisions + new test file +
co-edits) — the co-edit additions below add no scope.

## Findings

1. **P1 — Ticket 01, measure criterion.** Problem: "no route states a measure or gutter literal of
   its own" (`01`, Design, "One content measure and inset"). Correction: `.help` and
   `.settings fieldset` are pinned to *state the literal equal to the token* by
   `TestAppCSSMeasureLiteralsMatchTheirTokens` (`mail_layout_css_test.go:259-293`) and
   `TestAppCSSMeasureTokensMatchTheSurfaces` (`layout_grammar_css_test.go:145-183`). Either scope the
   criterion to "no route states a measure literal *except the two whose literal-equality is pinned*
   (`.help`, `.settings fieldset`)" or name both tests plus `settings_css_test.go` as co-edits.
2. **P1 — Ticket 01, panel criterion.** Problem: ".settings fieldset no longer restate a
   background:/border:/border-radius: paint block" contradicts `TestAppCSSSettingsSectionPanels`
   (`settings_css_test.go:29-34`, requires `1px solid var(--border)` + `border-radius: var(--radius)`
   + `padding:` on `.settings fieldset`) and `TestAppCSSContactsComposesFormBesideTheBook` /
   `TestAppCSSFiltersComposesPanelsWithinTheMeasure` (`account_pages_css_test.go:68/115`, same paint
   block on `.contact-form`/`.contacts-list` and the filters panels). Correction: add
   `settings_css_test.go` and `account_pages_css_test.go` to 01's co-edit list (02 already names
   settings_css_test.go for the field rename; 01 must name it too, for the paint rename).
3. **P1 — Ticket 02, day-one failure.** Problem: `TestAppCSSFieldIsOnePrimitive` asserts substring
   absence of `.settings-field`, and the template seam asserts the seven old names appear in no
   rendered page — but `.settings-field-error` exists (`static/app.css:1240`;
   `templates/partials/settings.html:84,107`), so both assertions fail before the work starts.
   Correction: rename the error class in the same ticket (e.g. `.settings-error`, templates +
   `app.css`) or word both absence checks as selector-boundary matches that document
   `settings-field-error` as the known exception.
4. **P1 — Ticket 06, incomplete co-edit list.** Problem: only `search_internal_test.go:140` and
   `messages_internal_test.go:228` are named for the `class="search-empty"`/`"message-empty"` rename,
   but four more assertions pin the old strings: `search_internal_test.go:161`
   (`class="search-empty" role="status"`, exact match), `search_internal_test.go:206`,
   `messages_internal_test.go:384` (absence assertion), `messages_filter_internal_test.go:165`.
   Correction: list all six sites (or state "every occurrence of the class strings
   `search-empty`/`message-empty` in `*_internal_test.go` is co-edited").
5. **P1 — Ticket 08, unverifiable rendered criteria.** Problem: the post-fix page renders only
   `filters-unavailable` on the reference dev server (no ManageSieve on :4190; spec "Out of scope"
   and the ticket's own render test), yet the ticket requires re-captured geometry of the Script
   name input, textarea, picker and rules builder at 1440 and 390. Correction: convert the two
   "Rendered:" geometry criteria into render-level structural assertions (computed class/width rules
   on the partial), or name the fixture dev instance (ManageSieve stub) the captures are taken
   against — a maintainer sign-off, as the ticket already anticipates for `filters.go`.
6. **P2 — Ticket 10 vs 01, login.** Problem: `TestEveryRouteRendersTheShellPrimitives` requires
   `panel` on all eight routes, but 01 leaves login's `.login` surface painted by its own rule
   (`login_css_test.go:50-62`) and does not give it the class. Correction: either 01 adds
   `class="panel"` alongside `.login` (naming the duplication) or 10's route table exempts login
   with a documented reason.
7. **P2 — Spec, Evidence item 4.** Problem: the spec cites `.scratch/ui-audit/governance.md` as
   evidence artefact 4; the file does not exist in this checkout (verified: only
   `version-and-format.md`, `visual-desktop.md`, `visual-phone.md`, `phase0-shots/`). Ticket 11
   flags this correctly, but the spec still cites it as a source. Correction: qualify the citation
   ("cited in the audit, absent from this checkout") or drop it.
8. **P2 — Spec, Verification partition.** Problem: the "go test ./... (structural, required)" list
   names 01, 02, 03, 06, 10, but 01, 02 and 03 each carry rendered re-capture criteria in their own
   acceptance sections. Correction: re-word the partition so 01/02/03 read "structural + rendered
   comparison" like 04-09.
9. **P2 — Ticket 03, tooling note.** The criterion "the capture is a viewport shot, not full-page…
   say which and attach it" may require a `cmd/shots` viewport-shot mode that ticket 03's file list
   does not include. Smallest fix: state in 03 that if the tool lacks the mode, the criterion is
   met by a `cmd/shots` change recorded in `## Comments` (tooling edits land via 12's lane).

## Contradictions with pinned tests

- `TestAppCSSMeasureLiteralsMatchTheirTokens` (`mail_layout_css_test.go:259`) and
  `TestAppCSSMeasureTokensMatchTheSurfaces` (`layout_grammar_css_test.go:145`) — contradicted by
  ticket 01's "no route states a measure or gutter literal of its own".
- `TestAppCSSSettingsSectionPanels` (`settings_css_test.go:29-34`),
  `TestAppCSSContactsComposesFormBesideTheBook` and `TestAppCSSFiltersComposesPanelsWithinTheMeasure`
  (`account_pages_css_test.go:68, 115`) — contradicted by ticket 01's panel-criterion ("…no longer
  restate a background:/border:/border-radius: paint block").
- Ticket 02's own new assertions (`TestAppCSSFieldIsOnePrimitive` substring absence; template-seam
  class absence) — day-one failure via `.settings-field-error` (`app.css:1240`).
- `TestSearchNoCriteriaRendersNeutralHint` / `TestSearchStoreFailure...` /
  messages syncing/no-match tests — broken by ticket 06's class rename as written.
- Confirmed NOT contradicted: `TestAppCSSDocumentsStackingOrder` (01/03/06/08/09/10 all handle the
  exactly-four rule), `TestAppCSSTokenContrast` (fixed pair table, `decorativeTokens` =
  `--border` only — `--text-title` is safe; no ticket adds a colour token),
  `TestDesignMDMatchesAppCSS` (dark-`:root`-only bijection; 01 adds to light `:root`, 11 leaves
  `colors:` untouched), `TestAppCSSDeclaresTheLayoutGrammar` (16 literals; no ticket changes a
  pinned value; `.calendar h1 { font-size: 1.1rem }` co-edit named in 01).

## Unverifiable criteria

- `issues/08-filters-coherence.md`, both "Rendered:" criteria (1440 geometry; 390 `Then`-select
  alignment) — the editor surface does not render on the reference server after the fix.
- `issues/03-pinned-footer.md`, first "Rendered:" criterion — conditional on a viewport-shot mode in
  `cmd/shots` that today's full-page-only tool may not have (the ticket hedges; see Finding 9).
- No criterion anywhere reduces to "looks better"; 04/05/07/08/09's capture criteria are numeric and
  measurable, and 06/07's forced-state captures correctly disclaim the absent baseline.
- Reaffirmed, not a defect: reader-view and bulk-action criteria are correctly absent — no ticket
  other than 12 claims reader evidence.

## Verdict

**APPROVE WITH FIXES.** The plan is coherent, evidence-honest (refuted claims are respected in 06,
08, 09; unknowns are flagged in 01, 05, 08, 10, 11, 12), and every named co-edit target I checked
exists with the pinned content described. The five NEEDS-FIX tickets need wording fixes to their
co-edit lists and acceptance criteria — not design changes — before their implementer passes.
**Ticket 01 may not begin until Findings 1, 2 and 6 are applied to its text; ticket 12 (no
dependencies) may begin immediately.**
```