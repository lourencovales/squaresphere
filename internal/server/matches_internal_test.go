package server

import (
	"slices"
	"testing"
)

// TestMarkMatchesFindsEachTermInOrder pins the helper's contract (v1.9 ticket
// 06): every term marks the stretches of the text it occurs in, case
// insensitively, in order and apart.
func TestMarkMatchesFindsEachTermInOrder(t *testing.T) {
	for _, tc := range []struct {
		name  string
		terms []string
		text  string
		want  []span
	}{
		{
			name:  "single term",
			terms: []string{"report"},
			text:  "Quarterly report",
			want:  []span{{10, 16}},
		},
		{
			name:  "case insensitive",
			terms: []string{"REPORT"},
			text:  "Quarterly Report",
			want:  []span{{10, 16}},
		},
		{
			name:  "case insensitive beyond ASCII",
			terms: []string{"CAFÉ"},
			text:  "The café opens",
			want:  []span{{4, 9}},
		},
		{
			name:  "every occurrence of a term",
			terms: []string{"lis"},
			text:  "Lisbon and lisbon again",
			want:  []span{{0, 3}, {11, 14}},
		},
		{
			name:  "multiple terms",
			terms: []string{"lisbon", "numbers"},
			text:  "Lisbon: the numbers",
			want:  []span{{0, 6}, {12, 19}},
		},
		{
			name:  "overlapping terms, first wins",
			terms: []string{"lis", "lison"},
			text:  "Lison brunch",
			want:  []span{{0, 3}},
		},
		{
			name:  "overlapping terms, later term fills no hole",
			terms: []string{"quarter", "terly"},
			text:  "quarterly",
			want:  []span{{0, 7}},
		},
		{
			name:  "empty query marks nothing",
			terms: nil,
			text:  "Quarterly report",
			want:  nil,
		},
		{
			name:  "blank terms mark nothing",
			terms: []string{"", "   "},
			text:  "Quarterly report",
			want:  nil,
		},
		{
			name:  "empty text marks nothing",
			terms: []string{"report"},
			text:  "",
			want:  nil,
		},
		{
			name:  "term longer than the text",
			terms: []string{"a very long search term"},
			text:  "short",
			want:  nil,
		},
		{
			name:  "absent term",
			terms: []string{"absent"},
			text:  "Quarterly report",
			want:  nil,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := markMatches(tc.terms, tc.text)
			if !slices.Equal(got, tc.want) {
				t.Errorf("markMatches(%q, %q) = %v, want %v", tc.terms, tc.text, got, tc.want)
			}
		})
	}
}

// TestMarkMatchesCapsSpans pins parcel's max_marks: a one-letter term in a long
// line marks sixteen stretches and stops, so the row cannot become a field of
// marks.
func TestMarkMatchesCapsSpans(t *testing.T) {
	text := ""
	for range 40 {
		text += "a "
	}

	got := markMatches([]string{"a"}, text)

	if len(got) != maxMarks {
		t.Fatalf("markMatches marked %d spans, want the cap %d", len(got), maxMarks)
	}
	for i, s := range got {
		if s != (span{i * 2, i*2 + 1}) {
			t.Errorf("span %d = %v, want the %dth %q", i, s, i, "a")
		}
	}
}

// TestMarkMatchesKeepsCharacterBoundaries proves a match never ends inside a
// multi-byte character: a tag dropped between the bytes of one rune would
// decode as a replacement character in the browser.
func TestMarkMatchesKeepsCharacterBoundaries(t *testing.T) {
	// "café" ends in two bytes; a term matching the first of them alone is not
	// expressible, so the invariant is held by construction (matchPrefixFold
	// always accumulates whole-rune byte lengths). What this case pins is that
	// a multi-byte term's span covers the whole rune and only the rune.
	got := markMatches([]string{"café"}, "café")
	if want := []span{{0, 5}}; !slices.Equal(got, want) {
		t.Errorf("markMatches = %v, want %v", got, want)
	}
}

// TestMarkTextEscapesTheMessageAndMarksTheMatches pins the render half: the
// text is escaped by the helper itself, so a message that carries markup is
// text in the output whether or not it matched, and a term's own bytes can
// never leave the element they are wrapped in.
func TestMarkTextEscapesTheMessageAndMarksTheMatches(t *testing.T) {
	for _, tc := range []struct {
		name  string
		terms []string
		text  string
		want  string
	}{
		{
			name:  "no match is escaped text",
			terms: []string{"absent"},
			text:  `<b>bold</b> `,
			want:  `&lt;b&gt;bold&lt;/b&gt; `,
		},
		{
			name:  "no terms is escaped text",
			terms: nil,
			text:  `Quarterly & report`,
			want:  `Quarterly &amp; report`,
		},
		{
			name:  "a matched element is escaped, not parsed",
			terms: []string{"<script>"},
			text:  `alert <script> now`,
			want:  `alert <mark class="search-match">&lt;script&gt;</mark> now`,
		},
		{
			name:  "a matched quote run cannot break out of the attribute",
			terms: []string{`"><img src=x onerror=alert(1)>`},
			text:  `see "><img src=x onerror=alert(1)> here`,
			want:  `see <mark class="search-match">&#34;&gt;&lt;img src=x onerror=alert(1)&gt;</mark> here`,
		},
		{
			name:  "markup around a match is escaped too",
			terms: []string{"lisbon"},
			text:  `<i>Lisbon</i>`,
			want:  `&lt;i&gt;<mark class="search-match">Lisbon</mark>&lt;/i&gt;`,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := string(markText(tc.terms, tc.text)); got != tc.want {
				t.Errorf("markText(%q, %q) = %q, want %q", tc.terms, tc.text, got, tc.want)
			}
		})
	}
}
