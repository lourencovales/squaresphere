# UI design direction: everforest, dark first

The UI review of v1.0 (`38ba903`) found that the interface's problem is not its colours —
the text pairs all pass WCAG — but that the design system was documented only after it was
built, so hierarchy, mobile behaviour and interaction state accumulated behind a "correct"
palette. The evidence was a measured capture set rather than a code read: 24 rendered pages
across both themes at desktop and phone widths, described under *Context*; the review's own
text is in git history. This ADR records the direction that comes out of that review —
adopt **everforest** as the design language, ship **dark first**, and take the palette
change as the first bite rather than the whole meal.

