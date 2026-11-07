# 03: Render the empty search query as a neutral empty state, not an error

**Status:** ready-for-agent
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
