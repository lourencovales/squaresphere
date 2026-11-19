package server_test

import (
	"slices"
	"strconv"
	"strings"
	"testing"
)

// phoneRowContentWidth is the width of a message row's content box at the
// 390×844 phone viewport the v1.9 smoke pass screenshots at: the viewport is
// 390px, the mail page insets it by 2×0.5rem and the list frame and the row's
// own 2×0.25rem padding take the rest. Measured in the browser (chromedp, 390px
// emulated viewport, seeded INBOX): `.message-row` bounding width 356px, with
// the grid's 2×4px padding leaving 348px for tracks and gaps.
const phoneRowContentWidth = 348

// glyphBox is the square .message-row .message-glyph paints at (1rem), and
// glyphGap is the var(--space-1) the phone row uses for both its column gap and
// the gap between two glyphs sharing the one glyph cell.
const (
	glyphBox = 16
	glyphGap = 4
)

// cssRuleInMedia returns the declarations of the rule whose selector is exactly
// sel inside the first `@media <query>` block that declares it. The sheet scopes
// its phone overrides that way, so a test that read the base rule would pass
// while the width a phone actually gets stayed wrong.
func cssRuleInMedia(t *testing.T, css, query, sel string) string {
	t.Helper()
	media := "@media " + query + " {"
	for rest := css; ; {
		i := strings.Index(rest, media)
		if i < 0 {
			t.Fatalf("app.css has no %q block declaring %q", media, sel)
		}
		block, tail, ok := bracedBlock(rest[i+len(media):])
		if !ok {
			t.Fatalf("%q block is not terminated", media)
		}
		if body, found := ruleIn(block, sel); found {
			return body
		}
		rest = tail
	}
}

// bracedBlock returns the body of the block opened by the current position (the
// text after its opening brace), the text after its closing brace, and whether
// the brace was found.
func bracedBlock(s string) (body, tail string, ok bool) {
	depth := 1
	for i, r := range s {
		switch r {
		case '{':
			depth++
		case '}':
			depth--
			if depth == 0 {
				return s[:i], s[i+1:], true
			}
		}
	}
	return "", "", false
}

// ruleIn returns the declaration block of sel's rule inside a media body, which
// is indented one level so a nested selector cannot answer for it.
func ruleIn(body, sel string) (string, bool) {
	head := "\n  " + sel + " {\n"
	start := strings.Index(body, head)
	if start < 0 {
		return "", false
	}
	decls := body[start+len(head):]
	end := strings.Index(decls, "\n  }")
	if end < 0 {
		return "", false
	}
	return decls[:end], true
}

// gridTracks splits a `grid-template-columns` value into its track list. A track
// can itself contain a space (`minmax(0, 1fr)`), so it opens at a length, a
// minmax() or a var() and runs up to the next one instead of splitting on
// whitespace.
func gridTracks(t *testing.T, rule string) []string {
	t.Helper()
	const key = "grid-template-columns: "
	i := strings.Index(rule, key)
	if i < 0 {
		t.Fatalf("rule declares no grid-template-columns:\n%s", rule)
	}
	value := rule[i+len(key):]
	if nl := strings.Index(value, "\n"); nl >= 0 {
		value = value[:nl]
	}
	value = strings.TrimSuffix(strings.TrimSpace(value), ";")

	var tracks []string
	for _, tok := range strings.Fields(value) {
		if n := len(tracks); n > 0 && openParen(tracks[n-1]) {
			tracks[n-1] += " " + tok
			continue
		}
		tracks = append(tracks, tok)
	}
	return tracks
}

// openParen reports whether a track is still inside a minmax() argument list.
func openParen(track string) bool {
	return strings.Count(track, "(") > strings.Count(track, ")")
}

// trackWidth parses the one length a track declares, in px at the 16px root the
// sheet is written against, and whether the track is the flexible lane.
func trackWidth(t *testing.T, track string) (px int, flexible bool) {
	t.Helper()
	if track == "minmax(0, 1fr)" {
		return 0, true
	}
	if inner, ok := strings.CutPrefix(track, "minmax("); ok {
		// minmax(<min>, <max>): the max bounds the width this lane can reach.
		inner = strings.TrimSuffix(inner, ")")
		_, maxv, _ := strings.Cut(inner, ", ")
		track = maxv
	}
	for _, tc := range []struct {
		suffix string
		factor int
	}{{"rem", 16}, {"px", 1}} {
		if v, ok := strings.CutSuffix(track, tc.suffix); ok {
			n, err := strconv.ParseFloat(v, 64)
			if err != nil {
				t.Fatalf("cannot parse track length %q: %v", track, err)
			}
			return int(n * float64(tc.factor)), false
		}
	}
	t.Fatalf("unrecognised track %q", track)
	return 0, false
}

// TestAppCSSPhoneRowGivesTheSubjectTheWidestLane pins the phone row's lane split
// (v1.10 ticket 05). The v1.9 row reserved two 1.25rem glyph tracks at every
// width, so at 390px the two empty slots and their gaps cost 54px of the 348px
// content box and the subject ellipsised after ~96px of ink — measured on
// mail-390x844-light.png as "Fixture me…". The phone now spends one `auto` glyph
// cell that holds both glyphs and costs nothing when the row carries neither but
// the two gaps it sits between (8px):
// ADR-0018's fixed reservation keeps its place on the wide grid, where it was
// decided, and yields to legibility at 390px (recorded in the ticket).
//
// The sender lane widens from 4.5rem to 5.5rem because the sender is half of the
// identifying pair; the time lane keeps its 4.5rem because the oldest label the
// list prints ("Jan 2, 2006") already fills it.
//
// The floor is measured on the row the audit's 50 rows were: no state glyph, so
// `auto` resolves to zero. 150px is the ticket's threshold and the rule meets it
// at 156px. The worst case — flag and attachment, 2×1rem plus one gap — takes
// 36px of that, leaving 120px, which is above the 96px the audit complained
// about, so it is pinned at 116px (a floor that keeps it from getting worse).
//
// The bulk row is the rule the app actually lays out (`ViewList.Bulk = s.bulk !=
// nil` is always true), and since v1.10 backlog item 5 it states the same five
// tracks as the plain rule: the selection column's 1.75rem track and its gap are
// gone below 48rem (`TestAppCSSPhoneRowSpendsNoTrackOnSelection`), which moved
// this row's subject lane from 120px to 156px and its both-glyph case from 88px
// to 120px.
func TestAppCSSPhoneRowGivesTheSubjectTheWidestLane(t *testing.T) {
	css := servedStylesheet(t)

	for _, tc := range []struct {
		sel      string
		template string
		// minSubject is the floor the lane must hold on a row with no state glyph —
		// the shape of every row whose message carries no attachment, and the case
		// the audit's double ellipsis was about. A result row pays 1.5rem more for
		// the folder label than the mail list's rows do; the bulk row no longer
		// pays anything for the selection column below 48rem.
		minSubject int
		// minSubjectBoth is the floor on a row carrying both a flag and an
		// attachment, which spends the glyph cell's 36px (2×1rem plus one gap) out
		// of the subject's share. It is a keep-it-from-regressing floor, not a
		// target: 120px is the current truth on the rendered rows. Zero pins
		// nothing.
		minSubjectBoth int
	}{
		{
			sel:        ".message-row",
			template:   "1rem minmax(0, 5.5rem) auto minmax(0, 1fr) 4.5rem",
			minSubject: 150,
		},
		{
			sel:            ".message-rows[data-bulk] .message-row",
			template:       "1rem minmax(0, 5.5rem) auto minmax(0, 1fr) 4.5rem",
			minSubject:     150,
			minSubjectBoth: 116,
		},
		{
			sel:        ".search-results .message-row",
			template:   "1rem minmax(0, 4.5rem) auto minmax(0, 1fr) 6rem",
			minSubject: 140,
		},
	} {
		rule := cssRuleInMedia(t, css, "(max-width: 48rem)", tc.sel)
		if got := strings.Join(gridTracks(t, rule), " "); got != tc.template {
			t.Errorf("%s tracks at ≤48rem = %q, want %q", tc.sel, got, tc.template)
		}
		if strings.Contains(rule, "var(--glyph-slot)") {
			t.Errorf("%s still reserves a --glyph-slot track at ≤48rem; the slot is the subject's width to spend:\n%s", tc.sel, rule)
		}
		if !strings.Contains(rule, "column-gap: var(--space-1)") && tc.sel == ".message-row" {
			t.Errorf(".message-row declares no phone column gap:\n%s", rule)
		}

		tracks := gridTracks(t, rule)
		gaps := (len(tracks) - 1) * glyphGap
		fixed, flexible, glyphTracks := 0, 0, 0
		for _, track := range tracks {
			if track == "auto" {
				// The one glyph cell: sized by the glyphs it holds, and by nothing
				// when the row holds none.
				glyphTracks++
				continue
			}
			px, flex := trackWidth(t, track)
			if flex {
				flexible++
				continue
			}
			fixed += px
		}
		if flexible != 1 {
			t.Fatalf("%s has %d flexible tracks; the row has one, the subject's", tc.sel, flexible)
		}
		if glyphTracks != 1 {
			t.Fatalf("%s has %d auto glyph tracks at ≤48rem; the row has one cell holding both glyphs", tc.sel, glyphTracks)
		}

		subject := phoneRowContentWidth - fixed - gaps
		// The sender is the lane just before the glyph cell — the track that
		// starved the subject — and the time track is the other fixed lane that
		// could: the subject's share must beat them both.
		senderAt := slices.Index(tracks, "auto") - 1
		sender, _ := trackWidth(t, tracks[senderAt])
		timed, _ := trackWidth(t, tracks[len(tracks)-1])
		if subject <= sender || subject <= timed {
			t.Errorf("%s at %dpx leaves the subject %dpx against a %dpx sender and a %dpx time lane; the subject is the widest thing in the row",
				tc.sel, phoneRowContentWidth, subject, sender, timed)
		}

		bothGlyphs := 2*glyphBox + glyphGap
		subjectBoth := subject - bothGlyphs
		t.Logf("%s at %dpx: subject %dpx with no glyph, %dpx with both", tc.sel, phoneRowContentWidth, subject, subjectBoth)
		if subject < tc.minSubject {
			t.Errorf("%s at %dpx leaves the subject %dpx on a row with no state glyph, under the %dpx the phone row owes it",
				tc.sel, phoneRowContentWidth, subject, tc.minSubject)
		}
		if tc.minSubjectBoth > 0 && subjectBoth < tc.minSubjectBoth {
			t.Errorf("%s at %dpx leaves the subject %dpx on a row carrying both a flag and an attachment, under the %dpx it holds today; the glyph cell may not grow at the subject's expense",
				tc.sel, phoneRowContentWidth, subjectBoth, tc.minSubjectBoth)
		}
	}
}

// TestAppCSSPhoneRowsAreSeparated proves adjacent phone rows are divided by a
// rule: the wide grid is scored by its pitch and its fixed origins, but at 390px
// the rows are 44px apart with one line of text each, so nothing but the text
// told one row from the next (visual-phone.md, "Not in the list" item 1). The
// rule is the border token, drawn between siblings only, so the first row of a
// page has no leading line and the wide grid keeps its separator-free anatomy.
func TestAppCSSPhoneRowsAreSeparated(t *testing.T) {
	css := servedStylesheet(t)

	sep := cssRuleInMedia(t, css, "(max-width: 48rem)", ".message-row + .message-row")
	if !strings.Contains(sep, "border-top: 1px solid var(--border)") {
		t.Errorf("phone rows are not separated; the adjacent-sibling rule reads:\n%s", sep)
	}
	for _, banned := range []string{"background", "--accent", "--attention", "--danger", "box-shadow"} {
		if strings.Contains(sep, banned) {
			t.Errorf("the row separator declares %q; it is a hairline in the border token:\n%s", banned, sep)
		}
	}
	if base := cssRule(t, css, ".message-row"); strings.Contains(base, "border") {
		t.Errorf("the wide row grew a border; the desktop anatomy is pinned without one:\n%s", base)
	}
}

// TestAppCSSPhoneRowDistinctionsSurviveGreyscale proves nothing that tells one
// row from the next depends on hue: the separator is a hairline in the border
// token (lightness, not chroma) and the unread state is carried by a weight
// change and by a filled mark that is present or absent, not by the accent's hue
// alone. Printed, photocopied or seen through a colour-blind eye, an unread row
// still reads differently from a read one.
func TestAppCSSPhoneRowDistinctionsSurviveGreyscale(t *testing.T) {
	css := servedStylesheet(t)

	sep := cssRuleInMedia(t, css, "(max-width: 48rem)", ".message-row + .message-row")
	for _, banned := range []string{"--accent", "--attention", "--danger", "background"} {
		if strings.Contains(sep, banned) {
			t.Errorf("the row boundary takes %q; a boundary drawn in a hue vanishes in greyscale:\n%s", banned, sep)
		}
	}
	if !strings.Contains(sep, "border-top: 1px solid var(--border)") {
		t.Errorf("the phone row boundary is not the border token:\n%s", sep)
	}

	// The unread signals that survive greyscale: weight (400 → 700) and the
	// presence of a filled 0.5rem disc, which a read row does not render at all.
	read := cssRule(t, css, ".message-row .message-from")
	unread := cssRule(t, css, ".message-row.unread .message-from")
	if !strings.Contains(read, "font-weight: 400") || !strings.Contains(unread, "font-weight: 700") {
		t.Errorf("the unread state has no weight signal; read says %q, unread %q", read, unread)
	}
	dot := cssRule(t, css, ".message-row .message-unread-dot")
	for _, want := range []string{"width: 0.5rem", "height: 0.5rem", "border-radius: 50%"} {
		if !strings.Contains(dot, want) {
			t.Errorf("the unread dot is not a fixed disc; missing %q:\n%s", want, dot)
		}
	}
	if strings.Contains(dot, "background") {
		t.Errorf("every row paints the dot, so its presence stops carrying the state:\n%s", dot)
	}
}

// TestAppCSSPhoneRowSpendsNoTrackOnSelection pins the selection column out of
// the phone row (v1.10 backlog item 5, lever (a)). The list wires the selection
// checkbox whenever the store supports bulk actions, which is always, so every
// rendered phone row paid 28px of the 348px content box — plus a 4px gap — on a
// control a phone has no way to reach: 8% of the row, taken from the subject, for
// an action most sessions never use. Below 48rem the row is now the five tracks
// the wide bulk row's extra track was never worth.
//
// Hiding the column is not hiding a control: the checkbox takes `display: none`,
// which leaves the tab order and the accessibility tree, so a phone never lands
// focus on a box it cannot see. The trade — bulk selection is unavailable at
// phone width — is recorded in DESIGN.md's message-row grammar.
func TestAppCSSPhoneRowSpendsNoTrackOnSelection(t *testing.T) {
	css := servedStylesheet(t)

	// Desktop does not change: the selection column is still the wide row's
	// leading 1.75rem track, and its checkbox is still rendered.
	desktop := cssRule(t, css, ".message-rows[data-bulk] .message-row")
	if tracks := gridTracks(t, desktop); tracks[0] != "1.75rem" {
		t.Errorf("the wide bulk row's leading track = %q, want the 1.75rem selection column", tracks[0])
	}
	if areas := cssValue(t, desktop, "grid-template-areas"); !strings.Contains(areas, "select") {
		t.Errorf("the wide bulk row names no select area: %q", areas)
	}
	if base := cssRule(t, css, ".message-row .message-select"); strings.Contains(base, "display") {
		t.Errorf("the wide row's checkbox declares a display, so the phone override is no longer the only thing hiding it:\n%s", base)
	}
	// The plain and the bulk row are the same row at phone width: with the
	// selection column gone, the attribute has nothing left to add.
	const phoneTracks = "1rem minmax(0, 5.5rem) auto minmax(0, 1fr) 4.5rem"
	for _, sel := range []string{".message-row", ".message-rows[data-bulk] .message-row"} {
		rule := cssRuleInMedia(t, css, "(max-width: 48rem)", sel)
		if got, want := strings.Join(gridTracks(t, rule), " "), phoneTracks; got != want {
			t.Errorf("%s tracks at ≤48rem = %q, want %q; the selection column costs 28px of the 348px content box at a width that has no room to spare",
				sel, got, want)
		}
		if areas := cssValue(t, rule, "grid-template-areas"); strings.Contains(areas, "select") {
			t.Errorf("%s at ≤48rem still names a select area: %q", sel, areas)
		}
	}

	// The checkbox leaves the tab order by being unrendered, not by being empty:
	// a focusable box with nothing drawn is worse than no box.
	selectCell := cssRuleInMedia(t, css, "(max-width: 48rem)", ".message-row .message-select")
	if got := strings.TrimSuffix(cssValue(t, selectCell, "display"), ";"); got != "none" {
		t.Errorf(".message-row .message-select display at ≤48rem = %q, want none; a hidden checkbox that keeps focus is a trap", got)
	}

}
