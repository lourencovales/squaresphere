# 03: Render the empty search query as a neutral empty state, not an error

**Status:** resolved
**Type:** task

The v1.7-final screenshot review (part of the rank 4 finding): the dedicated
search page with an empty query shows the red `role="alert"` message "Enter a
search term." (`internal/server/search.go` sets `out.Error` when no criterion
matches). To a user this reads like a failure, not guidance, and it is
announced assertively by screen readers for what is actually the page's normal
initial state.

## Acceptance

- An empty query on the search surface renders a neutral empty/hint state
  (`role="status"`, the existing `.search-empty` styling family or an
  equivalent non-error treatment), guiding the user to enter a criterion —
  not a red alert.
- A genuine search *failure* (server error) still renders the error
  presentation with `role="alert"`; the two states are visually and
  semantically distinct.
- The same change applies to both render paths (full page and htmx fragment)
  since they share the fragment.
- Tests pin both branches: empty query → neutral state markup; failure →
  error markup. The existing test asserting the red "Enter a search term."
  branch (`internal/server/search_internal_test.go`) is updated to the new
  contract.

## Files likely touched

`internal/server/search.go`, `templates/partials/search.html`, plus tests in
`internal/server/`.

## Comments

- Implemented in commit `7e2a5d6` ("v1.8 ticket 03: render the empty search
  query as a neutral empty state") by a worker subagent (tdd, use-modern-go,
  fixing-accessibility, baseline-ui skills applied). State contract:
  `SearchPage` gained `NoCriteria bool`, set instead of the old
  `out.Error = "Enter a search term."`; `Error` is now reserved for genuine
  failures (invalid dates, bodyScopeError, missing store, store error) and
  `Empty()` excludes `NoCriteria` so the hint can't read as "no matches".
  search.html branch order Error → NoCriteria → Empty → table; the hint is
  `<p class="search-empty" role="status">Enter a search term to find
  messages.</p>`. Both render paths share the fragment. Tests:
  `TestSearchNoCriteriaRendersNeutralHint` (both paths, store.calls == 0)
  replaces the red-branch assertion; `TestSearchStoreFailureRendersError`
  strengthened. Full gate green.
- Independent review (reviewer subagent, fresh context, default model):
  **APPROVED** — all four criteria PASS with evidence; no stale callers of
  the removed string or old `Empty()` semantics; a11y practice correct
  (polite status vs assertive alert). Report-only note: house rule prefers a
  next-action link in empty states, but the form sits directly above the pane
  and every sibling empty state is equally bare text — pattern-consistent.
  The reviewer's suggested test verification was run by the parent:
  `go test ./internal/server/ -run 'TestSearch' -count=1` → ok.
- Two transient upstream 429s interrupted the worker; retried the same agent
  and brief after backoff per the working agreements.
