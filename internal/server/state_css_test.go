package server_test

import (
	"strings"
	"testing"
)

// TestAppCSSEmptyStateIsOneRule proves the app has one empty-state primitive
// instead of five bare paragraphs. The notice is the panel's box (the markup
// names .panel beside it) with one inset on all four sides: as a bare paragraph
// it inherited the browser's 1em margins and no padding, so it sat ~10px from
// the panel's left border against ~25px above and below it (visual-desktop.md,
// "Empty states", refuted as stated and corrected).
func TestAppCSSEmptyStateIsOneRule(t *testing.T) {
	css := servedStylesheet(t)

	rule := cssRule(t, css, ".empty-state")
	for _, want := range []string{
		"margin: 0",
		"padding: var(--space-3)",
		"color: var(--text-muted)",
	} {
		if !strings.Contains(rule, want) {
			t.Errorf(".empty-state missing %q:\n%s", want, rule)
		}
	}

	// The retired classes are gone as whole class tokens: a leftover rule would
	// restate the inset the primitive now owns.
	for _, retired := range []string{".search-empty", ".message-empty", ".folder-empty", ".contacts-empty", ".calendar-empty", ".message-no-matches"} {
		if strings.Contains(css, retired) {
			t.Errorf("app.css still paints the retired empty-state class %q", retired)
		}
	}
}

// TestAppCSSDisabledControlsHaveOneIdiom proves a disabled control looks
// disabled: one grouped rule over the four control elements, and one for the
// boxed-control classes, which carry a fill of their own and so override the
// element rule. The state is not colour alone: the cell also takes a pointer
// cursor that says the control will not answer. No opacity and no new colour
// token are used, so nothing here escapes the contrast table.
func TestAppCSSDisabledControlsHaveOneIdiom(t *testing.T) {
	css := servedStylesheet(t)

	controls := cssRule(t, css, "button:disabled,\ninput:disabled,\nselect:disabled,\ntextarea:disabled")
	for _, want := range []string{
		"color: var(--text-muted)",
		"border-color: var(--border)",
		"cursor: not-allowed",
	} {
		if !strings.Contains(controls, want) {
			t.Errorf("the disabled-control rule missing %q:\n%s", want, controls)
		}
	}
	if strings.Contains(controls, "opacity") {
		t.Errorf("the disabled-control rule dims with opacity, which the contrast gate cannot measure:\n%s", controls)
	}

	boxed := cssRule(t, css, ".btn-primary:disabled,\n.btn-secondary:disabled,\n.btn-danger:disabled")
	for _, want := range []string{
		"background: var(--surface-muted)",
		"border-color: var(--border)",
		"color: var(--text-muted)",
		"cursor: not-allowed",
	} {
		if !strings.Contains(boxed, want) {
			t.Errorf("the disabled boxed-control rule missing %q:\n%s", want, boxed)
		}
	}
}

// TestAppCSSHoverIsTwoIdioms proves the sheet answers the pointer in two
// languages and no more: an anchor thickens its underline and keeps its ink, a
// boxed control takes the accent edge and keeps its fill. Every list row shares
// one fill. The reader's Reply all, Forward and dark-mail toggle actions wear the
// shared box but carry no btn- class, so they are named in the boxed group itself
// rather than given a rule of their own; the group is pinned whole here because a hover that
// is not in it answers nothing to the pointer. The primary cannot take the
// accent edge — its rest edge is already the accent (see the .btn-primary rule) —
// so it takes --bg, the palette token that clears 3:1 against the accent fill
// (4.35:1 light, 6.70:1 dark) where --border-control reached only 1.40:1; that
// exception is pinned here so the primary's hover cannot become a no-op again.
func TestAppCSSHoverIsTwoIdioms(t *testing.T) {
	css := servedStylesheet(t)

	anchors := cssRule(t, css, "a:hover")
	if strings.TrimSpace(anchors) != "text-decoration-thickness: 2px;" {
		t.Errorf("a:hover is not the sheet's one anchor idiom:\n%s", anchors)
	}

	boxed := cssRule(t, css, "button:hover,\n.btn-secondary:hover,\n.btn-danger:hover,\n.message-reply-all:hover,\n.message-forward:hover,\n.message-dark-toggle:hover")
	if !strings.Contains(boxed, "border-color: var(--accent)") {
		t.Errorf("the boxed-control hover does not take the accent edge:\n%s", boxed)
	}

	primary := cssRule(t, css, ".btn-primary:hover")
	if !strings.Contains(primary, "border-color: var(--bg)") {
		t.Errorf("the primary's hover is a no-op against its own accent edge:\n%s", primary)
	}

	rows := cssRule(t, css, ".message-row:hover")
	if !strings.Contains(rows, "background: var(--surface-muted)") {
		t.Errorf(".message-row:hover does not paint the row fill:\n%s", rows)
	}
	if !strings.Contains(css, ".contact-row:hover,") {
		t.Error(".contact-row does not share the row hover")
	}
	for _, own := range []string{"\n.folder-link:hover {", "\n.calendar-event:hover {"} {
		if strings.Contains(css, own) {
			t.Errorf("app.css restates the row hover in its own rule (%q) instead of sharing one", own)
		}
	}

	if strings.Contains(css, "filter: brightness(") {
		t.Error("app.css still darkens a control with a brightness filter")
	}
	if strings.Contains(css, "button:hover {\n  background:") {
		t.Error("app.css still answers a button hover with a fill swap")
	}
}

// TestAppCSSHoverReachesTheUnderlineLessAnchors proves the anchor idiom reaches
// the links that switch their underline off. `a:hover` only thickens an
// underline, so every anchor that sets `text-decoration: none` was answering
// nothing to the pointer: the calendar's per-day create link (month grid and
// hour grid) and the event-edit title. They take the calendar's own idiom — the
// inset accent ring `.calendar-cell.today` already draws — so the step is the
// ring's presence, it stays one property family, and being inset it is not
// clipped by the event block's `overflow: hidden`. The hour grid's event block is
// the group's one non-anchor: a div with tabindex="0" and a grab cursor, it had
// no pointer step of its own, and its --surface-muted fill means a row-style
// fill would be the same colour, so the ring is what it takes.
func TestAppCSSHoverReachesTheUnderlineLessAnchors(t *testing.T) {
	css := servedStylesheet(t)

	// The rest state is why the global rule cannot reach them.
	for _, rest := range []string{
		".calendar-cell .cell-date",
		".hourgrid-day .cell-date",
		".grid-event .title",
	} {
		if !strings.Contains(cssRule(t, css, rest), "text-decoration: none") {
			t.Errorf("%s no longer switches its underline off; the hover rule below may be stale", rest)
		}
	}

	hover := cssRule(t, css, ".calendar-cell .cell-date:hover,\n.hourgrid-day .cell-date:hover,\n.grid-event .title:hover,\n.grid-event:hover")
	for _, want := range []string{
		"outline: 2px solid var(--accent)",
		"outline-offset: -2px",
	} {
		if !strings.Contains(hover, want) {
			t.Errorf("the calendar anchor hover missing %q:\n%s", want, hover)
		}
	}
}

// TestAppCSSIndicatorReservesItsLine proves the htmx indicator owns a line
// whether or not a request is in flight: it is hidden by visibility, which keeps
// its box in the flow, so the text appearing cannot push the rows or the compose
// actions below it. `display: none` is what used to collapse the box and shift
// the content the indicator reports on.
func TestAppCSSIndicatorReservesItsLine(t *testing.T) {
	css := servedStylesheet(t)

	rule := cssRule(t, css, ".htmx-indicator")
	for _, want := range []string{
		"visibility: hidden",
		"min-height: var(--space-4)",
		"margin: 0",
	} {
		if !strings.Contains(rule, want) {
			t.Errorf(".htmx-indicator missing %q:\n%s", want, rule)
		}
	}
	if strings.Contains(rule, "display:") {
		t.Errorf(".htmx-indicator still toggles layout:\n%s", rule)
	}

	inFlight := cssRule(t, css, ".htmx-request .htmx-indicator,\n.htmx-request.htmx-indicator")
	if !strings.Contains(inFlight, "visibility: visible") {
		t.Errorf("the request state does not reveal the indicator:\n%s", inFlight)
	}
}

// TestAppCSSStylesAriaCurrentOnce proves the current item is one global rule.
// The folder links emit aria-current="page" exactly as the calendar's view links
// do, so the sidebar's current folder no longer depends on a second class the
// markup has to keep in step.
func TestAppCSSStylesAriaCurrentOnce(t *testing.T) {
	css := servedStylesheet(t)

	rule := cssRule(t, css, `a[aria-current="page"]`)
	for _, want := range []string{"font-weight: 600", "text-decoration: underline"} {
		if !strings.Contains(rule, want) {
			t.Errorf(`a[aria-current="page"] missing %q:`+"\n%s", want, rule)
		}
	}

	if strings.Contains(css, ".folder-link.selected") {
		t.Error("the folder link still paints its current state from a class instead of aria-current")
	}
	// The state itself is global; a surface may still paint its own fill for the
	// current item, but not its own weight or underline.
	if strings.Contains(css, ".calendar-views a[aria-current") {
		t.Error("the calendar scopes the aria-current state to its own view row; the rule is global")
	}
	if strings.Contains(cssRule(t, css, `.folder-link[aria-current="page"]`), "text-decoration") {
		t.Error("the folder link restates the aria-current state instead of taking the global rule")
	}
}
