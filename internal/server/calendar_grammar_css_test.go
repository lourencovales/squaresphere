package server_test

import (
	"strings"
	"testing"
)

// calendarCSSSection returns the served stylesheet's calendar section: from its
// surface banner up to the next banner, the way composeCSSSection bounds the
// compose section, so an assertion cannot pass on a rule from a neighbour.
func calendarCSSSection(t *testing.T, css string) string {
	t.Helper()
	banner := strings.Index(css, "/* == surface: calendar == */")
	if banner < 0 {
		t.Fatalf("app.css has no /* == surface: calendar == */ banner")
	}
	section := css[banner:]
	if next := strings.Index(section[1:], "/* == "); next >= 0 {
		section = section[:next+1]
	}
	return section
}

// TestAppCSSCalendarFieldsTakeTheFormMeasure proves the event form is a form
// surface: it stops at --measure-form instead of running its rows across a wide
// pane, and its rows are the shared .field primitive rather than a label column
// of their own, so every label sits above its control the way it does on every
// other form.
func TestAppCSSCalendarFieldsTakeTheFormMeasure(t *testing.T) {
	css := servedStylesheet(t)
	form := cssRule(t, css, ".calendar-form")
	if want := "max-width: var(--measure-form)"; !strings.Contains(form, want) {
		t.Errorf(".calendar-form does not state the form measure; missing %q:\n%s", want, form)
	}

	// The form's rows are the primitive, so the surface states no row of its own
	// and no label column: nothing here can drift from the compose or settings
	// rows the way a second field implementation would.
	section := calendarCSSSection(t, css)
	if sectionStatesLength(section, "7rem") {
		t.Errorf("the calendar section still states a label column width:\n%s", section)
	}
	for _, sel := range []string{".calendar-field", ".calendar-field-wide"} {
		if strings.Contains(section, sel) {
			t.Errorf("the calendar section still carries %s; its rows are .field rows", sel)
		}
	}
}

// TestAppCSSCalendarAgendaKeepsTheProseMeasure proves the reading surfaces of
// the calendar — a day's heading and its event rows — keep --measure-prose, and
// that the day view's single hour column does too: one day left at the pane's
// width reads as an empty field rather than a day. The week grid keeps the
// width, because seven columns is what the width is for.
func TestAppCSSCalendarAgendaKeepsTheProseMeasure(t *testing.T) {
	css := servedStylesheet(t)
	for _, sel := range []string{".calendar-events", ".calendar-day"} {
		if rule := cssRule(t, css, sel); !strings.Contains(rule, "max-width: var(--measure-prose)") {
			t.Errorf("%s runs the full pane width instead of the prose measure:\n%s", sel, rule)
		}
	}
	day := cssRule(t, css, `.calendar-hourgrid[data-single-day="1"]`)
	if !strings.Contains(day, "max-width: var(--measure-prose)") {
		t.Errorf("the day view's hour grid is uncapped:\n%s", day)
	}
	if week := cssRule(t, css, ".calendar-hourgrid"); strings.Contains(week, "max-width") {
		t.Errorf("the week hour grid is capped, so seven columns lose their width:\n%s", week)
	}
}

// TestAppCSSCalendarIsInsetWithoutDoublePadding proves the calendar owes the
// page an inset where it is the page's only surface and none where an htmx swap
// has already put it inside the padded mail pane, and that the delete
// confirmation — a dialog panel with its own padding — is not caught by either
// rule.
func TestAppCSSCalendarIsInsetWithoutDoublePadding(t *testing.T) {
	css := servedStylesheet(t)
	page := cssRule(t, css, ".calendar:not(.confirm-delete)")
	if !strings.Contains(page, "padding: var(--space-3)") {
		t.Errorf("the calendar page states no inset:\n%s", page)
	}
	pane := cssRule(t, css, ".mail-pane > .calendar:not(.confirm-delete)")
	if !strings.Contains(pane, "padding: 0") {
		t.Errorf("the in-pane calendar pads a panel that is already padded:\n%s", pane)
	}
	if strings.Contains(page, "confirm-delete:not") || strings.Contains(pane, "confirm-delete:not") {
		t.Error("the page-inset selectors no longer exclude the delete confirmation panel")
	}

	// The confirmation is a panel with its own padding, so it takes the page
	// inset as a margin and gives it back inside the pane.
	confirm := cssRule(t, css, ".calendar.confirm-delete")
	if !strings.Contains(confirm, "margin: var(--space-3)") {
		t.Errorf("the delete confirmation is not inset as a page-level panel:\n%s", confirm)
	}
	inPane := cssRule(t, css, ".mail-pane > .calendar.confirm-delete")
	if !strings.Contains(inPane, "margin: 0") {
		t.Errorf("the in-pane delete confirmation moves out of its v1.6 placement:\n%s", inPane)
	}

	// As the page's only surface it is the page column, capped at two form
	// measures and the pane gap and centred in the shell, so its heading starts on
	// the same left edge as the account pages'.
	column := cssRule(t, css, "#main > .calendar:not(.confirm-delete)")
	for _, want := range []string{
		"max-width: calc(var(--measure-form) * 2 + var(--pane-gap))",
		"margin-inline: auto",
	} {
		if !strings.Contains(column, want) {
			t.Errorf("the calendar page is not the page column; missing %q:\n%s", want, column)
		}
	}

	// On a phone every page takes the one small inset, so the calendar's heading
	// edges agree with the account pages' there too.
	phone := phoneRule(t, css, "#main > .calendar:not(.confirm-delete)")
	if !strings.Contains(phone, "padding: var(--space-2)") {
		t.Errorf("the phone calendar page does not take the phone's one inset:\n%s", phone)
	}

	// The heading is the surface's only larger-than-body text, at the one step
	// the typography scale has for it — the shared title token, so the calendar
	// reads at the size settings, contacts, filters, search and compose do.
	heading := cssRule(t, css, ".calendar h1")
	if !strings.Contains(heading, "font-size: var(--text-title)") {
		t.Errorf(".calendar h1 is not the surface heading step:\n%s", heading)
	}
}

// TestAppCSSCalendarPanesAndRhythmComeFromTheGrammar proves the calendar's
// structural gaps are rungs of the spacing ladder rather than fresh numbers, so
// its panels and control rows align with every other surface.
func TestAppCSSCalendarPanesAndRhythmComeFromTheGrammar(t *testing.T) {
	css := servedStylesheet(t)
	for sel, wants := range map[string][]string{
		".calendar-toolbar":               {"gap: var(--space-2) var(--space-4)", "margin-bottom: var(--space-2)"},
		".calendar-legend":                {"gap: var(--space-2) var(--space-4)", "margin: 0 0 var(--space-2)"},
		".calendar-nav,\n.calendar-views": {"gap: var(--space-2)"},
		".calendar-form .actions":         {"gap: var(--space-2)", "margin-top: var(--space-3)"},
	} {
		rule := cssRule(t, css, sel)
		for _, want := range wants {
			if !strings.Contains(rule, want) {
				t.Errorf("%s does not state the ladder's %q:\n%s", sel, want, rule)
			}
		}
	}

	// The phone's toolbar is the same grid in two deliberate rows, at the
	// ladder's small steps.
	phone := phoneRule(t, css, ".calendar-toolbar")
	if !strings.Contains(phone, "gap: var(--space-1) var(--space-2)") {
		t.Errorf("the phone calendar toolbar restates its own gaps:\n%s", phone)
	}
}
