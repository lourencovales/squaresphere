package server_test

import (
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

// glyphSlot is the width --glyph-slot declares in :root, the one token the phone
// row's track list spends.
const glyphSlot = "1.25rem"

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
	if track == "var(--glyph-slot)" {
		// Resolve the one token the row's template spends, so the arithmetic
		// reads the widths a browser lays out rather than a list of names.
		track = glyphSlot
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

// TestAppCSSPhoneRowGivesTheSubjectTheWidestLane pins the v1.9 ticket 07 fix for
// F1: at 390px the row truncated the subject after three characters while the
// sender lane held 128px, because a grid grows every track with a definite
// ceiling *before* it expands the flexible one — so `minmax(5rem, 8rem)` on the
// sender was paid for out of the subject's lane. The phone override now gives the
// sender a zero floor and a 4.5rem ceiling, and the subject, as the row's only
// flexible track, takes everything left: measured in the browser at 390×844 the
// tracks went from `1.75rem 1rem 8rem 1.25rem 1.25rem 2.5rem 4.5rem` (subject
// 40px) to `1.75rem 1rem 4.5rem 1.25rem 1.25rem 6rem 4.5rem` (subject 96px).
func TestAppCSSPhoneRowGivesTheSubjectTheWidestLane(t *testing.T) {
	css := servedStylesheet(t)

	for _, tc := range []struct {
		sel      string
		template string
	}{
		{
			sel:      ".message-row",
			template: "1rem minmax(0, 4.5rem) var(--glyph-slot) var(--glyph-slot) minmax(0, 1fr) 4.5rem",
		},
		{
			sel:      ".message-rows[data-bulk] .message-row",
			template: "1.75rem 1rem minmax(0, 4.5rem) var(--glyph-slot) var(--glyph-slot) minmax(0, 1fr) 4.5rem",
		},
		{
			sel:      ".search-results .message-row",
			template: "1rem minmax(0, 4rem) var(--glyph-slot) var(--glyph-slot) minmax(0, 1fr) 6rem",
		},
	} {
		rule := cssRuleInMedia(t, css, "(max-width: 48rem)", tc.sel)
		if got := strings.Join(gridTracks(t, rule), " "); got != tc.template {
			t.Errorf("%s tracks at ≤48rem = %q, want %q", tc.sel, got, tc.template)
		}
		if !strings.Contains(rule, "column-gap: var(--space-1)") && tc.sel == ".message-row" {
			t.Errorf(".message-row declares no phone column gap:\n%s", rule)
		}

		tracks := gridTracks(t, rule)
		gaps := (len(tracks) - 1) * 4 // var(--space-1)
		fixed, flexible := 0, 0
		for _, track := range tracks {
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
		subject := phoneRowContentWidth - fixed - gaps
		// The sender is the track that starved the subject, and the time track is
		// the other fixed lane that could: the subject's share must beat them both.
		sender, _ := trackWidth(t, tracks[len(tracks)-3])
		timed, _ := trackWidth(t, tracks[len(tracks)-1])
		if subject <= sender || subject <= timed {
			t.Errorf("%s at %dpx leaves the subject %dpx against a %dpx sender and a %dpx time lane; the subject is the widest thing in the row",
				tc.sel, phoneRowContentWidth, subject, sender, timed)
		}
	}
}
