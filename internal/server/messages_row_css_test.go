package server_test

import (
	"strings"
	"testing"
)

// TestAppCSSMessageRowIsAFixedOriginGrid pins the row anatomy (v1.9 ticket 02):
// one grid row with fixed-origin tracks — the unread dot's slot, the sender lane,
// the two glyph slots, the subject's share of the width, and the time track flush
// right — instead of a four-column table whose middle was dead space. Nothing in
// the row is separated by a rule; the pitch does the dividing.
func TestAppCSSMessageRowIsAFixedOriginGrid(t *testing.T) {
	css := servedStylesheet(t)

	row := cssRule(t, css, ".message-row")
	for _, want := range []string{
		"display: grid",
		"grid-template-columns: 1rem minmax(8rem, min(14rem, 25%)) var(--glyph-slot) var(--glyph-slot) minmax(0, 1fr) 5rem",
		`grid-template-areas: "dot from flag attach subject time"`,
		"min-height: 2.75rem",
	} {
		if !strings.Contains(row, want) {
			t.Errorf(".message-row missing %q:\n%s", want, row)
		}
	}
	for _, banned := range []string{"border-bottom", "box-shadow"} {
		if strings.Contains(row, banned) {
			t.Errorf(".message-row declares %q; the flow has no row separators:\n%s", banned, row)
		}
	}

	// Every cell names its track, so a row may omit a cell (a read row has no dot,
	// a row with no attachment has no glyph) without pulling its neighbours left.
	for _, tc := range []struct{ sel, area string }{
		{".message-row .message-unread-dot", "dot"},
		{".message-row .message-from", "from"},
		{".message-row .message-glyph-flag", "flag"},
		{".message-row .message-glyph-attachment", "attach"},
		{".message-row .message-subject", "subject"},
		{".message-row .message-date", "time"},
	} {
		if rule := cssRule(t, css, tc.sel); !strings.Contains(rule, "grid-area: "+tc.area) {
			t.Errorf("%s does not sit in the %q track:\n%s", tc.sel, tc.area, rule)
		}
	}

	// The time column is metadata: small, muted, right-aligned, tabular.
	date := cssRule(t, css, ".message-row .message-date")
	for _, want := range []string{"text-align: right", "color: var(--text-muted)", "font-variant-numeric: tabular-nums"} {
		if !strings.Contains(date, want) {
			t.Errorf(".message-row .message-date missing %q:\n%s", want, date)
		}
	}
}

// TestAppCSSBulkRowsPrependTheSelectionTrack proves bulk mode keeps the checkbox
// at the row head: the row gains one leading track and nothing else moves, so the
// sender's origin is the same in both modes.
func TestAppCSSBulkRowsPrependTheSelectionTrack(t *testing.T) {
	css := servedStylesheet(t)

	rule := cssRule(t, css, ".message-rows[data-bulk] .message-row")
	for _, want := range []string{
		"grid-template-columns: 1.75rem 1rem minmax(8rem, min(14rem, 25%)) var(--glyph-slot) var(--glyph-slot) minmax(0, 1fr) 5rem",
		`grid-template-areas: "select dot from flag attach subject time"`,
	} {
		if !strings.Contains(rule, want) {
			t.Errorf("bulk row rule missing %q:\n%s", want, rule)
		}
	}
	if cell := cssRule(t, css, ".message-row .message-select"); !strings.Contains(cell, "grid-area: select") {
		t.Errorf("the selection cell has no track of its own:\n%s", cell)
	}
}

// TestAppCSSGlyphsAreAttentionInkInReservedSlots proves the flagged and
// attachment markers are glyphs, not words: each slot is a fixed 1.25rem track
// (declared on the row, above), the glyph paints at 1rem, and its ink is the
// attention role — the second chroma, spent only on starred/flagged state. The
// SVG lives in static/icons/ and is used as a mask so the sheet owns the colour.
func TestAppCSSGlyphsAreAttentionInkInReservedSlots(t *testing.T) {
	css := servedStylesheet(t)

	glyph := cssRule(t, css, ".message-row .message-glyph")
	for _, want := range []string{
		"width: 1rem",
		"height: 1rem",
		"background-color: var(--attention)",
		"-webkit-mask",
		"mask:",
	} {
		if !strings.Contains(glyph, want) {
			t.Errorf(".message-row .message-glyph missing %q:\n%s", want, glyph)
		}
	}
	for _, banned := range []string{"--accent", "--danger", "font-size"} {
		if strings.Contains(glyph, banned) {
			t.Errorf("the glyph takes %q; its ink is the attention role:\n%s", banned, glyph)
		}
	}

	for _, tc := range []struct{ sel, icon string }{
		{".message-row .message-glyph-flag", `url("/static/icons/icon-flag.svg")`},
		{".message-row .message-glyph-attachment", `url("/static/icons/icon-attachment.svg")`},
	} {
		if rule := cssRule(t, css, tc.sel); !strings.Contains(rule, tc.icon) {
			t.Errorf("%s does not mask in %s:\n%s", tc.sel, tc.icon, rule)
		}
	}
}

// TestAppCSSUnreadIsTwoSignals pins the state treatment (parcel §7.9): an unread
// row shows the accent dot *and* a bold sender in the primary ink, a read row has
// neither, and the subject keeps its weight in both states so the row never loses
// its shape. The dot's slot is a row track, so a read row is not indented
// differently.
func TestAppCSSUnreadIsTwoSignals(t *testing.T) {
	css := servedStylesheet(t)

	dot := cssRule(t, css, ".message-row .message-unread-dot")
	for _, want := range []string{"width:", "height:", "border-radius: 50%"} {
		if !strings.Contains(dot, want) {
			t.Errorf("the unread dot has no reserved size; missing %q:\n%s", want, dot)
		}
	}
	if painted := cssRule(t, css, ".message-row.unread .message-unread-dot"); !strings.Contains(painted, "background: var(--accent)") {
		t.Errorf("the unread dot is not painted in the accent:\n%s", painted)
	}
	if strings.Contains(dot, "background") {
		t.Errorf("the dot is painted on every row, so a read row is not quiet:\n%s", dot)
	}

	read := cssRule(t, css, ".message-row .message-from")
	for _, want := range []string{"color: var(--text-muted)", "font-weight: 400"} {
		if !strings.Contains(read, want) {
			t.Errorf("the read sender is not quiet; missing %q:\n%s", want, read)
		}
	}
	unread := cssRule(t, css, ".message-row.unread .message-from")
	for _, want := range []string{"color: var(--text)", "font-weight: 700"} {
		if !strings.Contains(unread, want) {
			t.Errorf("the unread sender is not bold primary ink; missing %q:\n%s", want, unread)
		}
	}

	// The subject keeps its weight in both states, so read and unread rows scan the
	// same way.
	subject := cssRule(t, css, ".message-row .message-subject")
	for _, want := range []string{"font-weight: 600", "white-space: nowrap", "text-overflow: ellipsis"} {
		if !strings.Contains(subject, want) {
			t.Errorf("the subject cell missing %q:\n%s", want, subject)
		}
	}
	if strings.Contains(css, ".message-row.unread .message-subject") {
		t.Error("the subject changes weight with the unread state; only the sender does")
	}
}

// TestAppCSSMessageRowsHaveNoTableStyling proves the table is gone: no rule in
// the sheet still addresses the list's table, its headings or its cells, so the
// old column design cannot linger as dead CSS.
func TestAppCSSMessageRowsHaveNoTableStyling(t *testing.T) {
	css := servedStylesheet(t)

	for _, banned := range []string{
		".message-table",
		".search-table",
		"message-divider td",
		"data-density=\"comfortable\"] .message-table",
	} {
		if strings.Contains(css, banned) {
			t.Errorf("app.css still styles the old message-list table (%q)", banned)
		}
	}
	// The divider is part of the row flow now, not a spanning table cell.
	divider := cssRule(t, css, ".message-divider")
	for _, want := range []string{
		"border-bottom: 1px solid var(--border)",
		"color: var(--text-muted)",
		"padding:",
		"font-size:",
	} {
		if !strings.Contains(divider, want) {
			t.Errorf(".message-divider missing %q:\n%s", want, divider)
		}
	}
	for _, banned := range []string{"box-shadow", "background"} {
		if strings.Contains(divider, banned) {
			t.Errorf(".message-divider declares %q; it is a rule and a label:\n%s", banned, divider)
		}
	}
}

// TestAppCSSSnippetIsMutedAndGappedFromTheSubject pins the preview's ink and gap
// (v1.9 ticket 03): the snippet runs on after the subject on the one line the
// cell already clamps, in muted ink and at regular weight — never bold — with a
// constant 0.75rem gap declared as a margin rather than a literal space in the
// markup, so every row gaps its pair identically.
func TestAppCSSSnippetIsMutedAndGappedFromTheSubject(t *testing.T) {
	css := servedStylesheet(t)

	snippet := cssRule(t, css, ".message-row .message-snippet")
	for _, want := range []string{
		"margin-left: var(--space-3)",
		"color: var(--text-muted)",
		"font-weight: 400",
	} {
		if !strings.Contains(snippet, want) {
			t.Errorf(".message-row .message-snippet missing %q:\n%s", want, snippet)
		}
	}
	for _, banned := range []string{"font-weight: 600", "font-weight: bold", "color: var(--text)", "--accent"} {
		if strings.Contains(snippet, banned) {
			t.Errorf("the snippet takes %q; it is muted and never bold:\n%s", banned, snippet)
		}
	}

	// The pair ellipsises as one line: the cell keeps its single-line clamp.
	subject := cssRule(t, css, ".message-row .message-subject")
	for _, want := range []string{"overflow: hidden", "white-space: nowrap", "text-overflow: ellipsis"} {
		if !strings.Contains(subject, want) {
			t.Errorf("the subject cell lost %q, so subject and snippet no longer ellipsise as one line:\n%s", want, subject)
		}
	}
}
