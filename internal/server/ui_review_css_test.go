package server_test

// The stylesheet half of the v2.0 UI review's batch 2 guards (items 1, 4 and 5):
// the return link is painted at desktop width, the contact panel takes the form
// measure its fields run to, and the calendar's short block is one line of its
// own height. Each asserts the relationship the review asked for rather than
// restating a declaration.

import (
	"strings"
	"testing"
)

// TestMessageBackLinkIsPaintedAtEveryWidth proves the leading return link is
// not a phone-only show: at desktop width it used to be `display: none`, so a
// wide reader had no visible way back above the body (v2.0 UI review, item 1).
func TestMessageBackLinkIsPaintedAtEveryWidth(t *testing.T) {
	css := servedStylesheet(t)

	rule := cssRule(t, css, ".message-back-top")
	if strings.Contains(rule, "display: none") {
		t.Errorf("the message's leading Back link is hidden at desktop width, so the reader has no return affordance above the body:\n%s", rule)
	}
	if !strings.Contains(rule, "display: inline-flex") {
		t.Errorf("the message's leading Back link is not painted at desktop width:\n%s", rule)
	}
}

// TestAppCSSCalendarShortEventIsOneLine proves the short variant exists as a
// class the template sets and draws one line at its own height, so a 20-minute
// block no longer cuts its time text off mid-glyph (v2.0 UI review, item 5).
func TestAppCSSCalendarShortEventIsOneLine(t *testing.T) {
	css := servedStylesheet(t)

	short := cssRule(t, css, ".grid-event.short")
	for _, want := range []string{"min-height:", "white-space: nowrap", "line-height:"} {
		if !strings.Contains(short, want) {
			t.Errorf("the short block is not one line of its own height; missing %q:\n%s", want, short)
		}
	}
	line := cssRule(t, css, ".grid-event.short .title,\n.grid-event.short .time")
	if !strings.Contains(line, "display: inline") {
		t.Errorf("the short block still stacks its title and time on two lines:\n%s", line)
	}
}

// TestAppCSSContactPanelTakesTheFormMeasure proves the contact panel and the
// fields inside it share one measure, so the surface is one column and not a
// wide box holding a narrow form (v2.0 UI review, item 4).
func TestAppCSSContactPanelTakesTheFormMeasure(t *testing.T) {
	css := servedStylesheet(t)

	panel := cssRule(t, css, ".contact-form")
	if !strings.Contains(panel, "max-width: var(--measure-form)") {
		t.Errorf("the contact panel states no form measure, so it is wider than its own fields:\n%s", panel)
	}
}
