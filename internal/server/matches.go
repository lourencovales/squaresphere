package server

import (
	"cmp"
	"html"
	"html/template"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"
)

// maxMarks caps how many matches one field marks. Parcel takes the same cap
// (Desk.zig, max_marks): a one-letter term in a long snippet would otherwise
// paint the whole line and the row would stop reading as text.
const maxMarks = 16

// span is one byte range of a row's text that a search term matched. Offsets
// are into the raw text the row holds, before it is escaped for the browser, so
// the helper never has to know about markup.
type span struct {
	start int
	end   int
}

// markMatches returns the stretches of text that terms match, in order and
// apart: every case-insensitive occurrence of every term, first-wins where two
// overlap, at most maxMarks spans. A blank term, blank text, or a term longer
// than the text matches nothing.
func markMatches(terms []string, text string) []span {
	if text == "" {
		return nil
	}
	var found []span
	for _, term := range terms {
		term = strings.TrimSpace(term)
		if term == "" {
			continue
		}
		for at := 0; at < len(text); {
			n, ok := matchPrefixFold(text[at:], term)
			if !ok {
				_, size := utf8.DecodeRuneInString(text[at:])
				at += size
				continue
			}
			// A term whose bytes cut a character short marks the whole
			// character: a tag inserted between the bytes of one rune would
			// decode as a replacement character in the browser.
			for at+n < len(text) && !utf8.RuneStart(text[at+n]) {
				n++
			}
			found = append(found, span{start: at, end: at + n})
			at += n
		}
	}
	if len(found) == 0 {
		return nil
	}
	// Order by position, keeping the terms' order for matches that start
	// together, so "first wins" below is the leftmost span and then the first
	// term that claimed it.
	slices.SortStableFunc(found, func(a, b span) int { return cmp.Compare(a.start, b.start) })

	out := make([]span, 0, min(len(found), maxMarks))
	for _, s := range found {
		if len(out) == maxMarks {
			break
		}
		if n := len(out); n > 0 && s.start < out[n-1].end {
			continue
		}
		out = append(out, s)
	}
	return out
}

// matchPrefixFold reports whether text starts with term under Unicode simple
// case folding, and how many bytes of text the match covers.
func matchPrefixFold(text, term string) (int, bool) {
	var n int
	for _, want := range term {
		got, size := utf8.DecodeRuneInString(text[n:])
		if size == 0 || !runeMatches(got, want) {
			return 0, false
		}
		n += size
	}
	return n, true
}

// runeMatches reports whether a and b are the same letter in different cases.
// unicode.SimpleFold walks a rune's case orbit, which covers the ASCII pairs and
// the special ones (the Kelvin sign for k, the long s for s) without the byte
// length changes strings.ToLower can cause.
func runeMatches(a, b rune) bool {
	if a == b {
		return true
	}
	for r := unicode.SimpleFold(a); r != a; r = unicode.SimpleFold(r) {
		if r == b {
			return true
		}
	}
	return false
}

// markText renders one of a row's text fields: the text escaped, with the
// stretches its terms matched wrapped in <mark class="search-match">. The
// escaping happens here rather than in the template because the markup is built
// from the message itself — every byte that reaches the browser comes out of
// html.EscapeString, so a subject reading "<script>" stays text whether or not
// it matched, and the only markup added is the mark around a matched stretch.
func markText(terms []string, text string) template.HTML {
	spans := markMatches(terms, text)
	if len(spans) == 0 {
		return template.HTML(html.EscapeString(text))
	}
	var b strings.Builder
	b.Grow(len(text) + len(spans)*(len(`<mark class="search-match"></mark>`)))
	prev := 0
	for _, s := range spans {
		b.WriteString(html.EscapeString(text[prev:s.start]))
		b.WriteString(`<mark class="search-match">`)
		b.WriteString(html.EscapeString(text[s.start:s.end]))
		b.WriteString(`</mark>`)
		prev = s.end
	}
	b.WriteString(html.EscapeString(text[prev:]))
	return template.HTML(b.String()) // #nosec G203 -- every byte above is html.EscapeString output.
}

// MarkMatches renders a result row's sender, subject or snippet with the search
// terms marked. The shared message-rows partial calls it through $, so the
// search results and the quick-filtered list mark through one seam.
func (p SearchPage) MarkMatches(text string) template.HTML {
	return markText(p.matchTerms(), text)
}

// matchTerms is what a search result row marks: the free-text criteria, left
// out with the one that is set. The store matched these same fields (subject,
// sender, body), so a term always has somewhere to appear.
func (p SearchPage) matchTerms() []string {
	terms := make([]string, 0, 4)
	for _, term := range []string{p.Subject, p.From, p.To, p.Text} {
		if term = strings.TrimSpace(term); term != "" {
			terms = append(terms, term)
		}
	}
	return terms
}

// MarkMatches renders a list row's sender, subject or snippet with the quick
// filter's term marked, the way a search result row marks its query.
func (p MessagePage) MarkMatches(text string) template.HTML {
	return markText(p.matchTerms(), text)
}

// matchTerms is the quick filter's term, the one text criterion a folder list
// carries.
func (p MessagePage) matchTerms() []string {
	if p.Query == "" {
		return nil
	}
	return []string{p.Query}
}
