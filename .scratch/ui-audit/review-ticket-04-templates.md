## Reply (summary for the parent, ≤18 lines)

- **Verdict: CHANGES REQUESTED.** Checks: 7 PASS, 2 FAIL, 1 NOT VERIFIED (see table).
- **No-JS honesty: PASS.** Ticket comment (mail.html:53–57) and ticket Pass paragraph both state a phone whose script never runs keeps the criteria open ("today's density, the harmless direction"). Honestly recorded.
- **Flash/layout shift: FAIL (P2, unrecorded).** `nav.js` loads `<head>` + `defer` (base.html:18); deferred scripts run after parsing and do not block first paint, so every phone load paints the open block (~307px chrome, pass measurements) then collapses to ~200px — a ~105px shift. The mechanism is the sheet's pre-existing pattern, but the ticket records the no-JS direction only, not the shift.
- **A11y: PASS.** Native `<details>/<summary>` (keyboard-operable, announced, no ARIA to desync); desktop `display:none` summary is out of the a11y tree and not focusable, no focusables inside a closed details; "Filter" is a meaningful label; touch target `--control-height-touch` = 2.75rem = 44px (app.css:79).
- **Three most serious findings:** (P1) rotation trap — portrait load → script closes the disclosure → rotate to landscape (844px > 48rem breakpoint) → summary is `display:none` above the breakpoint, so the whole quick-filter surface is unreachable until a header-replacing swap or reload; nav.js has no `matchMedia` change listener. (P2) `.search-filters` is dead — no template renders it (a test bans it, messages_filter_internal_test.go:314), yet nav.js, the ticket Pass comment and nav.js's new header comment present it as working precedent. (P2) unrecorded phone load shift, above.
- **Artifact:** `.scratch/ui-audit/review-ticket-04-templates.md` (full content below — runtime to persist it there).

---

# Review — ticket 04, Angle A: templates, nav.js, Go tests, accessibility

Reviewed the uncommitted working tree against `ff1efef` (equivalent of `git diff ff1efef -- templates static/nav.js internal/server`; `app.css` read only for the summary rules and the touch-height token, which Angle A's a11y check needs — the CSS design itself is Reviewer B's lane). Read: the ticket, the implementer's pass notes, `templates/partials/mail.html`, `templates/partials/base.html`, `templates/partials/message-list.html`, `templates/partials/search-page.html`, `static/nav.js`, the four test files touched, and the CSS hunks for `.list-filters`. Nothing was executed (no shell, no browser).

## Verdict table

| Check | Result | Evidence |
| --- | --- | --- |
| 1a. No-JS behaviour stated honestly | PASS | Ticket comment in `mail.html:53–57` ("a phone whose script never runs keeps the criteria too") and the ticket Pass paragraph's explicit trade-off ("with JavaScript off, the phone shows the criteria open — today's density, the harmless direction"). |
| 1b. Flash of open content / layout shift on phone load | **FAIL** | Finding 3 (P2). `nav.js` is `<script defer>` in `<head>` (`base.html:18`); deferred scripts execute after parsing and do not block first paint, so a phone first paints the `open` criteria (~307px chrome per the pass measurements) and then collapses to ~200px — ~105px of shift on every phone load. Recorded nowhere. |
| 1c. No unreachable state from the JS-only collapse | **FAIL** | Finding 1 (P1): the rotation trap — closed disclosure above the breakpoint has no visible summary and no way back. |
| 2. JS minimal and safe | PASS | Whole file is 53 lines; `collapse()` null-guards (`if (!details) return`); `htmx:after:settle` is the repo's established event name (`selection.js:168`, `ui.js:151`); listener registration needs no htmx load order; re-runs after swaps so a folder-switch's fresh `open` markup gets re-narrowed (nav.js:51–52). See Finding 4 (P2) for the `scrollIntoView` side effect of the settle hook. |
| 3. `data-filter-active` consumed | PASS | Rendered by the server on `.Messages.Filtering` (`mail.html:58`; `messages.go:496` `Filtering: filter.active()`); consumed in `collapse()` (`nav.js:23` `details.hasAttribute("data-filter-active")`); pinned by `TestMailHeaderMarksTheFilterDisclosureWhileFiltering`. |
| 4. Accessibility | PASS | Native summary: keyboard-operable (Enter/Space), announced as a disclosure with expanded state, no ARIA to keep in sync. Base `.list-filters > summary { display: none }` (app.css ~1005) removes the desktop summary from the a11y tree and from the tab order — no orphaned disclosure affordance; the details itself is `open`, so the criteria are rendered and reachable. With the details closed nothing inside is focusable (closed-details content is not rendered). Label "Filter" names the control. Touch target at 390px: `min-height: var(--control-height-touch)` = `2.75rem` = 44px (`app.css:79`). |
| 5. Form unaltered | PASS | The template diff adds only the wrapper comment, `<details>`, `<summary>`, and `</details>`; not one form attribute line changed. The pre-existing `TestMailPageHeaderRendersTheQuickFilter` (`messages_filter_internal_test.go:245–301`) is untouched and still pins `method="get" action="/mail"`, `hx-get="/mail/messages"`, `hx-target="#message-list"`, `hx-swap="outerHTML"`, `hx-trigger="input delay:250ms, search, change"`, `hx-indicator`, both hidden fields, all three chips, and the labels. |
| 6. Pinned assertions weakened | PASS | Exactly one existing assertion was touched, and only its locator: `phoneControlRule` (`layout_grammar_css_test.go:165–169`) now finds the phone control block by its `.bulk-actions button` child instead of the first `min-height: var(--control-height-touch)`. Every assertion that uses it is unchanged; the change is a necessary consequence of the title card and summary legitimately stating the same scale step. |
| 7. Test quality (fails on revert?) | PASS | `TestMailHeaderFoldsTheQuickFilterBehindADisclosure` pins order (details → summary → form → `</details>`) and rendered `open`, and that an unfiltered page carries no marker; `TestMailHeaderMarksTheFilterDisclosureWhileFiltering` pins `open data-filter-active` on a filtered render; `TestNavScriptClosesTheFilterDisclosureOnAPhone` pins the served nav.js's query, `.list-filters`, `open = false`, `data-filter-active`, `htmx:after:settle`; `TestAppCSSPhoneCollapsesTheFilterCriteria` pins the base `display: none` (the "desktop has no summary" guarantee) and the phone control row. All would fail on revert. Known limitation, honestly declared in the pass notes: the settle/user-open paths are source-shape only, no browser exercise. |
| Rendered-capture acceptance (fold numbers) | NOT VERIFIED | Cannot run captures from this review. Pass notes report 13 rows fully inside the footer-bounded fold and the 14th clipped 5px, where the ticket acceptance text says "≥ 14 rows fully inside the 844px fold" — a recorded divergence that needs the parent's ruling, not mine. |

PASS 7 · FAIL 2 · NOT VERIFIED 1

## Findings

**F1 — P1 — A closed disclosure is unreachable above the breakpoint (rotation trap).**
`static/nav.js` (whole file; base rule `static/app.css` `.list-filters > summary { display: none }`, applied at every width ≥ 48rem).
Evidence chain, all from source: the markup renders `open` (`mail.html:58`); `adjust()` closes `.list-filters` when `(max-width: 48rem)` matches (`nav.js:28–31`); nav.js has no `matchMedia` change listener — it runs once at load and again only on `htmx:after:settle` (`nav.js:51–52`); above the breakpoint the summary is `display: none`. A phone loaded in portrait (390px) gets the disclosure script-closed; rotating to landscape puts an iPhone at 844px viewport width, past the 768px breakpoint, where `adjust()` early-returns on any later settle — the criteria are then closed with no visible summary: the whole quick-filter surface (field, chips, noscript button) is gone until a swap replaces the list header or the page is reloaded. This is the first reachable instance of the trap: the old `.search-filters` target never rendered (F2).
Smallest fix, in `static/nav.js`: watch the query and restore the wide shape when it stops matching —

```js
var mql = window.matchMedia(NARROW);
mql.addEventListener("change", function (e) {
  if (e.matches) return;
  document.querySelectorAll(".list-filters").forEach(function (d) {
    delete d.dataset.openByUser;
    d.open = true; // the wide summary is display:none; closed there is unreachable by design
  });
});
```

This cannot fight a user: at wide width the summary is hidden, so the user cannot close it there. (Do not broaden it to `.search-filters` — see F2.)

**F2 — P2 — `.search-filters` is dead code, and the ticket/pass notes cite it as working precedent.**
`static/nav.js:30` and `:45`; ticket Pass paragraph; nav.js header comment.
Evidence: no template in the repo renders `class="search-filters"` (repo-wide grep: only `nav.js` and the *banning* assertion `messages_filter_internal_test.go:314`, which forbids the retired form since ticket 09). The pre-diff nav.js query was therefore already a no-op; the ticket's "which already closes `.search-filters`" and nav.js's new comment "the search filters and the quick filter render `<details open>`" are factually wrong — the search page's disclosure is `.search-more` (`search-page.html:18`), which nav.js does not manage. Functionally harmless (the null guard covers it), but the record presents dead code as the precedent that justifies this ticket's mechanism.
Smallest fix: drop `.search-filters` from the `querySelector` on `nav.js:30` and from the `matches` list on `:45`, correct the nav.js header comment to name only the quick filter, and correct the ticket/pass-note wording in the follow-up worker pass.

**F3 — P2 — Every phone load shifts ~105px when the script closes the block, and the trade is not recorded.**
`templates/partials/base.html:18` (`<script src="/static/nav.js" defer>` in `<head>`); `mail.html:58` (`open` in markup).
Mechanism, quantified from code: deferred scripts execute after HTML parsing and do not block first paint, so the phone's first paint contains the open criteria; the pass's own measurements put the open block at 307px chrome and the closed state at 200px, i.e. a ~105px layout shift on every phone load before the collapse. The ticket honestly records the no-JS direction ("today's density, the harmless direction") but never names this shift. The mechanism is the sheet's pre-existing pattern (nav.js has collapsed a phone disclosure at load since before this ticket), so this is a record-keeping gap, not a new design decision.
Smallest fix: one sentence in the ticket's trade-off paragraph ("on a phone with script, first paint shows the open block and nav.js then collapses it — ~105px of shift, accepted as the cost of the JS-only collapse"). Mitigation (e.g. rendering a narrower phone default) is not required.

**F4 — P2 — `adjust()` on every settle re-centers the folder strip.**
`static/nav.js:52` (new `htmx:after:settle` hook) together with the `scrollIntoView({ block: "nearest", inline: "center" })` call inside `adjust()`.
The hook exists so a folder switch cannot hand the phone back the open block — correct — but `adjust()` also re-runs the folder-strip centering on every settle, including quick-filter refinements that do not touch `#folder-list`. A user who scrolled the strip sideways (selected chip out of view) gets it snapped back to center on each keystroke-settled refinement. `ui.js:151` already shows the repo pattern for scoping a settle handler to what was actually inserted (`event.detail.newContent`).
Smallest fix: run the `scrollIntoView` only on initial load, or gate it on the settle actually having replaced `#folder-list`.

**Not a finding, flagged for Reviewer B:** the phone summary is styled `display: flex` (app.css, ticket-04 hunk), which replaces the summary's default `list-item` marker; whether a disclosure chevron survives (or is styled) is unverified from here — no test asserts one. Cosmetic only; not asserted by any test and not verifiable without a browser.

**Also NOT VERIFIED (parent decision needed):** the acceptance text "rows fully inside the 844px fold must be ≥ 14" vs. the pass notes' measured 13 fully visible + a 14th clipped 5px by the pinned footer band. The implementer documented the re-derivation (811px usable fold) transparently; whether the letter of the acceptance is met is the parent's ruling, not verifiable from code.

## Verdict

**CHANGES REQUESTED** — one P1 (F1, rotation trap: closed disclosure unreachable above the breakpoint; smallest fix is a `matchMedia` change listener in `nav.js` that restores the wide shape), plus three P2 corrections (F2 dead `.search-filters` precedent, F3 record the phone load shift, F4 settle-hook strip re-centering). Everything else — the wrapper markup, the untouched form, the `data-filter-active` path, the accessibility of the native disclosure, and the new/co-edited tests — is correct and revert-sensitive.