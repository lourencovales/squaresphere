# Design decision 5: contacts is one stacked column

**Status:** resolved
**Lane:** 2.0 design pass
**Ruling:** triage §Decisions 5 (findings §4.1), committed `cb7f5b3`
**Commit:** `b399666`

## The problem

Two columns, the right one holding only "No contacts." — a long form balanced
against one line. The search row also read "Search [input] [Search]".

## The ruling

One stacked column at full width: the search row, then the form, then the list
beneath it. **Rejected:** keeping two columns with a better empty state (dresses
the unbalanced shape); keeping the current order (the list is what the page is
about).

## What landed

`b399666` (`contacts: stack the page as one column`). The page already had the
column it needed: `.page` — the account pages' one measured column (two form
measures and a pane gap, centred, children a `--pane-gap` apart, stacked) — and
contacts was the only surface that left it for a bespoke width. So the surface's
composition rule is deleted rather than rewritten: contacts takes `.page` as it
stands, and `--measure-contacts` (82rem) and the two-track grid go with it. The
search row loses its duplicated label and keeps its button, with the field's name
moved to `aria-label`.

Layout only: the caret-preserving swap on `#contacts-query`
(`hx-get`/`hx-select`/`hx-target`/`hx-swap`), the `#contacts-list` region boundary
and the guild's `hx-*` targets are unchanged, and the test asserts each is still
there.

Red proof, before the change:

```
--- FAIL: TestAppCSSContactsStacksUnderThePageColumn
    app.css still gives the contacts page a composition of its own, which is
    where the second column lived:
      display: grid;
      grid-template-columns: minmax(0, var(--measure-form)) minmax(0, 1fr);
```

## Checkable acceptance

- One column: search, form, list, in that order, with no `.contacts.page` rule.
- The field has an accessible name and no visible label beside the button.
- The caret-preserving swap and the `#contacts-list` region are untouched.

## Measurement, and its limit

This is a **sheet-text test**, because nothing in `go test` lays out CSS. The
rendered proof is the geometry baseline in `tools/browser-smoke`, which is
outside CI by design, and this ticket adds no geometry key — so no browser
measured the stack for this ruling. Later work did measure the panel and its
fields (`7aa9b97` item 4b: panel 948px holding 480px fields → panel 480px, fields
454px), which is the closest thing to a browser check of this decision.

## Deferred

- The empty state's wording ("No contacts.") — §4.2's redundant "Back to mail"
  went at `acc6726`; the empty state itself was not rewritten, because the ruling
  rejected improving it as a way of keeping two columns and nobody replaced it.

## Files touched

`templates/partials/contacts.html`, `static/app.css`,
`internal/server/account_pages_css_test.go`,
`internal/server/page_shell_css_test.go`.
