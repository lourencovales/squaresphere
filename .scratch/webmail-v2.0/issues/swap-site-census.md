# Every swap site is censused, and the swap rule is stated once

**Status:** resolved
**Commit:** `8973ab0`
**Lane:** 2.0, after the design batch

## The problem

The templates spell their swap targets five ways and nothing said which spelling
was meant. `0df7bd6` had added a census for the message Back link's route; this
generalised it: the census lists **every** htmx site with its target, its swap,
whether the route behind it answers a fragment or a page, and the rule it must
obey.

## The rule

- a whole-page answer is carved to the region it replaces with `hx-select`;
- a fragment is not carved;
- navigation between pages is a plain link.

The answer shape is read **from the handlers**, so a route that converts changes
the census by itself, and an off-rule site fails rather than nesting a second bar
in the page it lands in.

## Checkable acceptance

- Every htmx site in `templates/` (read off the sources, not off rendered pages —
  a test server never reaches the pager or the calendar grid) appears in the
  census.
- A new, retargeted or deleted site fails until the census says so.
- A site whose route answers with a document, and which carries no `hx-select`,
  fails.

## Deferred

- The census is a snapshot of intent, not a layout proof: it says a selector is
  named, and checks the answer actually contains it, but it does not measure what
  the browser keeps (focus, caret, scroll). Those are the smoke checks'
  business.

## Files touched

`internal/server/compatibility_contract_internal_test.go` (the census and its
guards), `docs/compatibility.md`.
