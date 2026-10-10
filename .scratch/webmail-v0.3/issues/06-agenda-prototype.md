# 06: Agenda view prototype

**Type:** prototype
**Blocked by:** none
**Status:** resolved

## Question

What should the agenda view look like and do? Build the cheapest throwaway artifact (a static mock or an htmx fragment) using the `prototype` skill, covering: the upcoming-events list (grouped by day), event rows (time, title, calendar/colour, location), the create/edit form (title, when, all-day, recurrence, notes), and the empty state. Link the artifact from this ticket and record the direction. Feeds ticket 09.

Keep it scoped to the **agenda** view — month/week/day are out of v0.3.

## Prototype (2026-10-10)

Built [`prototypes/calendar-agenda.html`](prototypes/calendar-agenda.html): a throwaway static mock of the agenda (upcoming events grouped by day, colour dot + time + title + location, a recurrence marker), a calendar **legend with visibility toggles** (multi-calendar per ticket 05), the empty state, and the event form — including the **recurrence-scope prompt** (this occurrence / whole series) from ticket 04. Layout feeds ticket 09.

**Accepted by the operator (2026-10-10):** layout is good for now; ticket 09 builds it as mocked.
