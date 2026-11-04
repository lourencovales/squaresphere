# 05: Mobile action and calendar polish

**Type:** task
**Status:** resolved
**Blocked by:** 01, 04

## Work

At narrow widths keep Reply prominent and group lower-frequency message actions behind a native disclosure without changing keyboard shortcut behavior. Establish comfortable touch targets within the existing visual language. Remove the duplicate visible calendar period label while retaining an accessible caption. Replace raw calendar colours with semantic tokens declared in both palettes; update DESIGN.md and contrast/design drift tests as required.

## Acceptance

- 390px message actions are compact, keyboard accessible, and expose every existing action.
- Desktop action layout is unchanged; no-JS disclosure works.
- Touch targets are comfortable and no page horizontal overflow is introduced.
- Calendar period appears once visually and raw component colours are gone.
- Both themes pass contrast/design tests; full Go gate passes.

## Evidence

Reviewed against commit `366eb22`; the independent reviewer returned PASS with
two report-only P2 guard notes below. **Chrome evidence:** the nested
`tools/browser-smoke` module (Chrome for Testing headless shell + chromedp) was
updated so its calendar-views probe reads the period label from the grid
`<caption>` (month/week/day) or the agenda's visible `.calendar-window`, and the
ticket-03 `KEYBOARD` probe exercises row focus and the absence of `aria-selected`
in the same Chrome run; browser smoke is outside CI by design.

**P2 guard notes (report-only):**
- The disclosure uses the browser's default `<summary>` marker, and the desktop
  flattening (`display: contents`) makes the summary `display: none` above
  `48rem` — so the disclosure is not keyboard-reachable on desktop, which is
  intended because the actions are already flat there.
- Touch-target growth (`min-height: 2.75rem`) is scoped to the phone breakpoint;
  a touch device at a wider CSS viewport keeps the original compact targets,
  matching the v1.5 width-snap behaviour rather than growing everywhere.

Focused tests (`TestMessageViewGroupsLowerFrequencyActionsInADisclosure`,
`TestAppCSSMessageActionsDisclosureFlattensOnDesktop`,
`TestAppCSSMessageActionsDisclosureFoldsOnPhone`,
`TestCalendarPeriodAppearsOnceVisually`) are green; the full Go gate passed.
