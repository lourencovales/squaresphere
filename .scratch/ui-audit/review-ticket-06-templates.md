All checks verified against the diff, the sheet, and the tests. Final artifact and reply below.

```markdown
# Review — ticket 06, Angle A: templates, tests, accessibility

Reviewed: `git diff 719c032 -- templates internal/server` (via working-tree delta; no commit exists yet),
`internal/server/state_css_test.go` (untracked, read in full), `static/app.css` read **only** to answer
check 2 (`text-decoration: none` inventory) and check 4 (`.panel` vs `.empty-state` padding). No file
edited; no shell run.

## Verdict table

| # | Check | Verdict |
|---|-------|---------|
| 1 | Six empty-state co-edit sites handled | **PASS** |
| 2 | Anchor hover dead on anchors with no underline | **FAIL** (P1) |
| 3 | `aria-current` migration complete and correct | **PASS** |
| 4 | `.panel empty-state` double padding | **PASS** (not additive) |
| 5 | A11y of empty state and indicator | **PASS** (note) |
| 6 | Disabled semantics (real `disabled` attribute) | **PASS** |
| 7 | Unused/dangling hooks | **PASS** (two P2 notes) |
| 8 | Test quality (revert-red, no weakening) | **PASS** (one justified rewrite) |

PASS 7 · FAIL 1 · NOT VERIFIED 0. **Verdict: CHANGES REQUESTED** (one P1).

## Findings

1. **P1 — Four anchor selectors are left with no hover feedback by the new `a:hover` idiom.**
   `a:hover { text-decoration-thickness: 2px }` (`app.css:148-151`) only answers where an underline
   exists. Full enumeration of every anchor that sets `text-decoration: none` in the sheet (8 sites):
   - `.search-match` (`:569`) — a `<mark>`, not an anchor (`matches.go:124`). No hover needed. OK.
   - `.folder-link` (`:637`) — hover fill via the shared row rule (`:248`). Covered. (Minor: on the
     *current* folder, `.folder-link[aria-current="page"]` (`:647`) wins the equal-specificity tie by
     order, so hover changes nothing there — intended per the sheet's own comment.)
   - `.message-link` (`:839`) — the row is the affordance; `.message-row:hover` covers it. OK.
   - `.message-reply` group (`:1212-1224`) — mixed: `.message-reply` carries `btn-primary`
     (`message.html:34`) → `.btn-primary:hover` covers it; `.message-delete` carries `btn-danger`
     (`message.html:64`) → covered; `.message-flag` is a `<button>` → covered. **`.message-reply-all`
     (`message.html:38`) and `.message-forward` (`message.html:39`) are bare anchors with a
     `border: 1px solid var(--border-control)` box and no `btn-*` class → they match none of
     `button:hover` / `.btn-secondary:hover` / `.btn-danger:hover` / `.btn-primary:hover`, and
     thickness is a no-op. Boxed controls that answer nothing to the pointer — the exact defect class
     the primary-button exception was created to kill.**
   - `.calendar-cell .cell-date` (`:2385-2390`) — `<a class="cell-date" aria-label="New event on …">`
     (`calendar.html:124`): the per-day create affordance. **No hover feedback.**
   - `.hourgrid-day .cell-date` (`:2595-2602`) — same anchor (`calendar.html:68`). **No hover feedback.**
   - `.grid-event .title` (`:2617-2624`) — `<a class="title">` event-edit link (`calendar.html:80`)
     inside a `cursor: grab` block; no hover rule exists for `.grid-event` or its title. **No hover feedback.**
   - `.compose a.btn-primary, .compose a.btn-secondary` (`:3154-3165`) — carry the `btn-*` classes →
     covered by the primary/secondary hover rules. OK.
   Smallest fix: add `.message-reply-all:hover, .message-forward:hover` to the boxed hover group (same
   declaration), and one hover step for the calendar create/edit anchors (edge or fill), then pin all
   four in `TestAppCSSHoverIsTwoIdioms` so they cannot silently die again — the test currently pins the
   two idioms without noticing these dead sites.

2. **P2 — browser-smoke probe reads a retired selector.** `tools/browser-smoke/cmd/smoke/main.go:1190`
   still does `document.querySelector('.search-empty')` (comment at `:1170` too). Not wired into CI, so
   nothing fails, but the empty-search probe reads `""` forever. Out of this ticket's scope (correctly
   excluded); needs a follow-up ticket or co-edit in ticket 12's lane.

3. **P2 — `.message-no-matches` is a hook nothing reads.** `templates/partials/message-list.html:36`
   emits it; the sheet has no rule (grep: only `.search-error` matched nearby), no test, no JS reads
   it. Pre-existing, not caused by this diff — note only, in case a sweep of hook classes follows.

4. **P2 — nested panel consequence, accepted as stated.** `class="panel empty-state"` paints a bordered
   box inside containers that already paint one (search results pane, mail pane, contacts list). The
   implementer measured and disclosed it (`ticket-06-pass.md` "Visible consequence"); it is what the
   ticket specifies and matches the `.compose.panel`-inside-`.mail-pane` idiom. Recorded, not a defect;
   a future ticket may drop `panel` where the container already paints one.

## Check detail

1. **Six co-edit sites — all handled.** Diff confirms: `search_internal_test.go:140` and `:161`
   (exact match preserved verbatim, `class="panel empty-state" role="status"`, matching
   `templates/partials/search.html:5-6` which keeps `role="status"`), `:206` (absence);
   `messages_internal_test.go:228` and `:384` (absence); `messages_filter_internal_test.go:165` prose
   → "the empty-folder notice". No `*_internal_test.go` file still asserts a retired class string
   (grep over the tree: retired names survive only in scratch/ticket prose, the absence list in
   `state_css_test.go:30`, and browser-smoke). No stale exact-match.
2. See Finding 1 (P1).
3. **aria-current — PASS.** No template hardcodes `class="… selected"` (grep hits are all
   `<option selected>` attributes and the literal text "0 selected" in `bulk-actions.html:11`).
   `templates/partials/folder-list.html:13` emits `aria-current="{{.AriaCurrent}}"`, and
   `folders.go:52-57` (unchanged by this diff) returns `"page"`/`"false"` — the correct page marker,
   not `aria-current="true"`. The calendar view links already emitted `aria-current="page"`
   (`calendar.html:33-36`, unchanged). The Go side still emits the `selected` class as a hook
   (`folders.go:44`) and `folders_internal_test.go:117,152,158,177,180` still assert it — but the state
   is styled by `.folder-link[aria-current="page"]`, so it is not an unstyled state; the pass report
   documents the hook deliberately. The sheet's `.folder-link.selected` and
   `.calendar-views a[aria-current="page"]` rules are deleted (app.css diff confirmed).
4. **Padding — PASS, not doubled.** `.panel` declares `padding: var(--space-3)` (`app.css:221-227`);
   `.empty-state` declares `padding: var(--space-3)` (`app.css:237-241`). Padding is not additive:
   both declarations resolve to the same token, so the element gets one 12px inset, matching the
   implementer's measured 48px box arithmetic. The declarations are redundant, not cumulative.
5. **A11y — PASS.** The search empty states keep `role="status"` on both branches
   (`search.html:5-6`), asserted exactly at `search_internal_test.go:161`. Both indicators keep
   `role="status"` (`compose.html:68`, `message-list.html:18`; render tests at
   `compose_internal_test.go:138` / `messages_internal_test.go:245` untouched and green). While idle,
   `visibility: hidden` removes the text from the accessibility tree — the same profile as the old
   `display: none`. When `.htmx-request` flips it to `visible`, the text is re-exposed; whether a
   live region announces un-hidden content is implementation-dependent across screen readers, but that
   behaviour is identical to the old `display: none → block` toggle, so nothing regressed. The change
   is strictly about layout, not announcement.
6. **Disabled — PASS.** The genuinely disabled controls render the real attribute:
   `filters.html:27` `<button type="submit" disabled>Activate</button>`,
   `filters.html:30` `<button type="button" disabled>Delete</button>`; no template anywhere emits
   `aria-disabled` (grep: zero hits), so every disabled control matches the new `:disabled` rules.
7. **Hooks — PASS** with Findings 2 and 3 above. No template emits any of the six retired classes;
   no test names one except the deliberate absence list in `state_css_test.go:30`.
8. **Test quality — PASS.** All five tests in `state_css_test.go` assert positive declarations plus
   absences that revert to the old sheet would break (e.g. `.htmx-indicator` carried `display: none`
   before; `.empty-state`, `a:hover`, the disabled group and the `aria-current` rule did not exist).
   `mode_bar_css_test.go:117-127` was rewritten: the old premise ("the button hover paints a fill")
   no longer holds after defect 6's fix; the new form still rejects any `.mode-hint:hover {` rule and
   pins the label's ink step (rule exists at `app.css:2909`). Not a weakening. No existing assertion
   was removed anywhere in the diff; the six renamed assertions keep their direction (presence stays
   presence, absence stays absence).

## Verdict

**CHANGES REQUESTED.** One P1: the new anchor hover idiom is a no-op on four underline-less anchor
selectors (`.message-reply-all`, `.message-forward`, `.cell-date` ×2, `.grid-event .title`), the same
defect class the ticket exists to eliminate and the same one that forced the primary-button exception.
Everything else — the six co-edit sites, the aria-current migration, padding, indicator/disabled
semantics and test quality — verifies clean.
```

---

Verdict: **CHANGES REQUESTED** — checks PASS 7 / FAIL 1 / NOT VERIFIED 0; one P1.
All six co-edit sites handled: yes — `search_internal_test.go:140/161/206`, `messages_internal_test.go:228/384`, `messages_filter_internal_test.go:165` (prose); no stale retired-class assertion remains.
Anchors with `text-decoration: none` and **no** hover feedback: `.message-reply-all` (`message.html:38`, `app.css:1212-1224`), `.message-forward` (`message.html:39`), `.calendar-cell .cell-date` (`calendar.html:124`, `app.css:2385`), `.hourgrid-day .cell-date` (`calendar.html:68`, `app.css:2597`), `.grid-event .title` (`calendar.html:80`, `app.css:2620`).
`.selected` remains: no template emits it directly; Go still emits it as a hook (`folders.go:44`) but the state is styled by `a[aria-current="page"]` / `.folder-link[aria-current="page"]` — not an unstyled state.
Empty-state padding: not doubled — `.panel` and `.empty-state` both declare `padding: var(--space-3)`; non-additive, one 12px inset.
Three most serious findings: (P1) dead pointer feedback on the five anchor kinds listed above — same defect class as the primary button's dead hover, unpinned by `TestAppCSSHoverIsTwoIdioms`; (P2) `browser-smoke/cmd/smoke/main.go:1190` still probes the retired `.search-empty` (out of CI, needs a follow-up); (P2) `.message-no-matches` is a hook no rule, test or JS reads (pre-existing).
Artifact: `/home/claude/webmail/.scratch/ui-audit/review-ticket-06-templates.md` (returned above in full for persistence).