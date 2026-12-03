package server_test

import (
	"strconv"
	"strings"
	"testing"
)

// TestAppCSSPhoneFilterFieldSharesItsRowWithTheDisclosure proves the phone's
// control row is two rows of a grid rather than one wrapped flex line: the two
// 44px glyph buttons take the first row, and the filter's field takes the second
// row with the toggles' summary at its trailing end.
//
// The assertion is the relationship between the four items' declared rows, read
// from their grid-area placements, and not a list of literals: the field and the
// disclosure are on one row, and neither glyph button is on it.
func TestAppCSSPhoneFilterFieldSharesItsRowWithTheDisclosure(t *testing.T) {
	css := servedStylesheet(t)

	row := phoneRule(t, css, ".list-controls")
	if !strings.Contains(row, "display: grid") {
		t.Fatalf("the phone's control row is not a grid, so the field cannot take a row of its own:\n%s", row)
	}

	fieldRow := gridRowOf(t, css, ".quick-filter-text")
	toggleRow := gridRowOf(t, css, ".list-filters")
	if fieldRow != toggleRow {
		t.Errorf("the field is on row %d and the toggles' summary on row %d; they share one row", fieldRow, toggleRow)
	}
	for _, button := range []string{".mail-compose", ".mail-search-link"} {
		if got := gridRowOf(t, css, button); got == fieldRow {
			t.Errorf("%s is on row %d, the row the filter's field takes; the two glyph buttons lead the row above it", button, got)
		}
	}

	// The disclosure is placed after the field rather than under it: their rows
	// are equal and the disclosure's column starts where the field's ends.
	fieldCols := gridAreaOf(t, css, ".quick-filter-text")
	toggleCols := gridAreaOf(t, css, ".list-filters")
	if toggleCols[1] <= fieldCols[2] {
		t.Errorf("the disclosure starts at column %d while the field runs to column %d; it does not sit at the field's trailing end", toggleCols[1], fieldCols[2])
	}
}

// gridAreaOf returns a rule's grid-area as row-start, column-start, row-end,
// column-end, which is the shorthand's order.
func gridAreaOf(t *testing.T, css, sel string) [4]int {
	t.Helper()
	rule := phoneRule(t, css, sel)
	for line := range strings.SplitSeq(rule, "\n") {
		_, value, ok := strings.Cut(strings.TrimSpace(line), "grid-area: ")
		if !ok {
			continue
		}
		parts := strings.Split(strings.TrimSuffix(value, ";"), "/")
		if len(parts) != 4 {
			t.Fatalf("%s states grid-area %q, not four line numbers", sel, value)
		}
		var out [4]int
		for i, part := range parts {
			n, err := strconv.Atoi(strings.TrimSpace(part))
			if err != nil {
				t.Fatalf("%s states grid-area %q, which is not four line numbers", sel, value)
			}
			out[i] = n
		}
		return out
	}
	t.Fatalf("%s states no grid-area, so nothing places it on the phone's control row:\n%s", sel, rule)
	return [4]int{}
}

// gridRowOf returns the row a rule's grid-area starts on.
func gridRowOf(t *testing.T, css, sel string) int {
	t.Helper()
	return gridAreaOf(t, css, sel)[0]
}
