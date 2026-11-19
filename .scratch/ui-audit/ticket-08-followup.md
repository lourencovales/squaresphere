# Ticket 08 — follow-up pass: review findings closed

Review inputs: `review-ticket-08-handler.md` (1 P1 + 5 P2) and
`review-ticket-08-css.md` (notes only). Tree left uncommitted; nothing staged,
no commit, no push, no stash. `**Status:**` stays `open`.

## 1. The P1: the submitted script can no longer be dropped

**Policy.** A write never renders a page without the text the user submitted,
and it never reports a write outcome it could not have learned.

1. `beginFilterWrite` echoes the submitted `content` into `filtersPage.Script`
   and sets a new `Submitted` flag (and, when the load failed, echoes the
   submitted `name` into `.Selected`).
2. When its `Load` failed it **stops before dialing the write**. The render is
   the load error (`role="alert"`), the boxed **Retry**, a `role="status"` note,
   and the submitted name + script in a `.filters-draft` form whose submit
   button re-POSTs to `/filters/save` ("Save again"). Both recoveries are real
   links/forms: they work with no JS.

**Why this shape.** With no readable list the page cannot state a script's fate
truthfully — it does not know whether the script exists, what it compiled
against, or what the list looks like afterwards — so the honest state is "we
could not read the server; nothing was checked or saved; here is your text".
It keeps the ticket's one-truthful-state rule: the draft branch renders no
picker, no `(no scripts yet)`, no `placeholder="vacation"`, no `Server SIEVE:`
cap and no builder, so it cannot claim "no scripts exist" while showing a
script. The text is a real, editable `<textarea>`, so the user can select/copy
it even if every recovery fails.

Rendered shape (measured from the handler, `require ["fileinto"];\nkeep;\n`
submitted with `Load` failing):

```
<p class="filters-error" role="alert">The filter server could not be reached. Please try again.</p>
<p class="filters-retry"><a class="btn-secondary" href="/filters" …>Retry</a></p>
<p class="filters-hint" role="status">Your submitted script is kept below. …</p>
<form class="filters-form filters-draft" method="post" action="/filters/save"> … </form>
```

## 2. The five P2s, and where each landed

| # | Finding | Landing |
| --- | --- | --- |
| 1 | Stale "could not be reached" survives a successful write | `reloadFilters`' success branch clears `page.Error` (`filters.go`, with the invariant stated in a comment). The reviewer's safety claim — "every path that sets a write error renders without calling `reloadFilters`" — was **verified by reading**: save (name-nil, store error), check (store error), activate/delete (store error) and build (generate/unknown action) each render and `return` before any reload. Pinned by `TestReloadFiltersClearsAStaleError` and the new assertions in `TestFilterActivateAndDelete`. |
| 2 | A dead store costs two dials per write | **Short-circuited** (the preferred option): `beginFilterWrite` returns `false` with the load error rendered, so a dead store costs **one** dial per write (`loadCalls == 1` asserted). Trade-off stated for the record: a store that recovers mid-request is not saved through that request; the user clicks "Save again", which cannot lose the text. |
| 3 | Dead `page.Error = "Filter editing is unavailable."` at four sites | **Deleted** from save/check/activate/delete. `filters-unavailable` is the only no-store message. A `true` return from `beginFilterWrite` now implies a wired store and a loaded list — documented on the function, which is what makes the nil guards unreachable. |
| 4 | Test gaps (a) write path never sets `loadErr`; (b) `unavailable` subtest asserts no absences; (c) nothing pins the stale-error reset | (a) `TestFilterWritesKeepTheSubmittedScriptWithAnUnreadableStore` (save/check/build subtests): text, draft form, `role="alert"`, `>Retry<`, the six editor-fragment absences, `loadCalls == 1`, and no store write. (b) the `unavailable` subtest now asserts `filters-error` and `>Retry<` are absent. (c) `TestReloadFiltersClearsAStaleError` (stale error cleared **and** the fresh list installed) plus the activate-render assertions. `fakeFilterStore` gained `loadCalls`. |
| 5 | `ticket-08-shots/index.md` omits the fixture PNGs | Added a "Static fixtures (not served pages)" section with both `filters-usable-fixture-*.png` and a note on why the usable branch cannot be served here. |

## 3. CSS: `.filters-delete` measured by capture — it was bare

Harness: a static fixture of the handler's **own usable-branch render** (real
markup, real `app.css`, app scripts stripped) served on `127.0.0.1:8099`,
captured with `chrome-headless-shell` at 1440×2200 and 390×3400, measuring
`getBoundingClientRect` for each control. Probe and fixture live in `/tmp`, not
in the repo.

| Element | Before | After |
| --- | --- | --- |
| Activate (`button`) | 90 × 36, y 176.4 | 90 × 36, y 176.4 |
| Delete (`a.filters-delete`) | **45.7 × 22.5, y 183.1** | **71.7 × 36, y 176.4** |
| @390 Delete | wraps to line 2 | 71.7 × 44, still line 2 |

So the CSS reviewer was right and the phase-0 "identically boxed" reading does
not hold for this tree: Delete has been an anchor since the
delete-confirmation work, and it was a bare, baseline-shifted link beside the
boxed Activate. **Boxed from the same tokens** — the anchor now carries
`class="filters-delete btn-secondary"`, boxed by the existing
`.filters a.btn-secondary` rule (the Revert/Retry mechanism): no new colour, no
new radius, no new selector. Pinned by
`TestFiltersActionsAndRowsShareOneControlColumn`.

Other CSS notes:

- `.filters-activate { display: inline-block }` — **deleted** (inert on a flex
  item; no test referenced it).
- `.filters-picker { flex-wrap: wrap }` — **deleted**, after measuring both
  ways: the full rect set is byte-identical with and without it at 390
  (picker 250 × 44, select 162.9) and 1440 (picker 744.3 × 36, select 657.1),
  because `min-width: 0` + `flex: 1` shrink the select instead of wrapping.
  Vestigial.
- `width: var(--control-height)` and `flex: 1 1 8rem` — left as reviewed.
- Ticket wins re-measured after the change: name input / textarea **922 / 922**
  at x 259 @1440 and **348 / 348** at x 21 @390; If/Then control columns both
  **x 82** @390 (0px); Check & save / Check / Revert all **36px** high @1440 and
  44px @390; boxed Retry present in the error branch; `(no scripts yet)` and
  `placeholder="vacation"` only inside the loaded branch.

## 4. Red probes (each named, run by restoring the reviewed handler/template
over this pass's files, then putting them back)

1. `TestFilterWritesKeepTheSubmittedScriptWithAnUnreadableStore` — all three
   subtests fail on the old code: `Your submitted script is kept below`,
   `action="/filters/save"`, `value="work"`, `keep;\nstop;\n` and `>Save again<`
   all missing; `load called 2 times, want 1`; `a write reached the unreadable
   store: saves=1`. That is the P1 exactly: the text gone from the render.
2. `TestReloadFiltersClearsAStaleError` — fails with "the stale error survived a
   successful load: \"The filter server could not be reached…\"".
3. `TestFiltersActionsAndRowsShareOneControlColumn` — fails with "Delete is a
   bare link beside the boxed Activate".
4. The new `unavailable` absences **cannot go red** against the previous markup
   (that branch already rendered neither `filters-error` nor `Retry`); it is a
   tightened assertion, not a behaviour change. Stated rather than claimed.

## 5. Gate (required order)

| Step | Exit |
| --- | --- |
| `go test -count=1 ./internal/server/` | **0** |
| `gofmt -l .` (no output) | **0** |
| `CGO_ENABLED=0 go build ./...` | **0** |
| `go vet ./...` | **0** |
| `go test -count=1 ./...` (30 packages, `tests/integration` included, 49.1s) | **0** |

Immediately after: `scripts/seed-mail.sh test1` → "test1: appended 50 fixture
messages"; IMAP `SELECT INBOX` → **50 EXISTS**.

## 6. NOT MEASURED

- The new draft branch in a browser: it needs a failing `Load` **and** a
  submitted form, which neither the served app (no ManageSieve on `:4190`) nor
  the fixture can produce. Its markup is pinned by tests; its pixels are not.
- The usable branch on a live server (same reason — fixture only).
- The dark usable branch; hover/focus states; any htmx swap.
- A cross-browser check of `formaction` on the "Save again" button: it carries a
  single plain `action`, so nothing depends on `formaction` here.

## 7. Files

- `internal/server/filters.go` — `Submitted`, echo + fail-fast in
  `beginFilterWrite`, stale-error reset in `reloadFilters`, four dead error
  assignments deleted.
- `templates/partials/filters.html` — draft branch, Delete `btn-secondary`.
- `static/app.css` — draft textarea width, `.filters-activate` and the
  picker's `flex-wrap` removed, comments corrected.
- `internal/server/filters_internal_test.go` — 2 new tests, 3 tightened, a
  `loadCalls` counter.
- `.scratch/ui-audit/ticket-08-shots/index.md` — fixture section.
- `.scratch/webmail-v1.10/issues/08-filters-coherence.md` — comment appended.
- `internal/server/account_pages_css_test.go` was already modified by the
  ticket-08 pass; this pass did not touch it.
