# 01: Focus, history, and search return

**Type:** task
**Status:** resolved

## Work

Restore sensible focus after message open/back/previous/next, list pagination, and calendar swaps whose triggers disappear. Add deliberate browser-history behavior for message open/back. Preserve search criteria and scope when opening a result, and render Back to results rather than the folder list. Use public route and browser DOM/focus tests. Avoid changing unrelated swap behavior or introducing a client router.

## Acceptance

- Opening a message focuses its heading; Back returns to the originating list/results with useful focus.
- Browser Back/Forward restores the expected list, message, and search-origin states.
- Search-opened messages preserve all search criteria and scope and offer Back to results.
- List pagination and calendar period/view changes do not drop focus to `<body>`.
- No-JS links remain valid and full-page rendering is coherent.
- Focused tests and full Go gate pass.

## Evidence

Reviewed in two passes against commit `e6e54ac`; the independent reviewer
returned PASS with no blocking findings. The change adds the
`data-focus-after-swap`/`data-focus-target` markers, the same-origin-validated
`back` parameter, `hx-push-url` on message open/prev/next, and the
`HX-History-Restore-Request` full-page path. Focused tests
(`TestMessageViewFocusesItsHeading`,
`TestMessageViewBackReturnsToTheOriginatingList`,
`TestMessageViewFromSearchOffersBackToResults`,
`TestMessageViewRejectsAForeignBackURL`,
`TestMessageViewHistoryRestoreRendersAFullPage`,
`TestHistoryRestoreGetsTheFullPage`, `TestHistoryRestoreIsNotAnHTMXSwap`,
`TestSearchHistoryRestoreRendersTheFullPage`) are green; the full Go gate passed
on the implementer's tree.
