package server

import (
	"context"
	"strings"
	"unicode/utf8"

	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"

	"git.assilvestrar.club/lourenco/squaresphere/internal/mailparse"
)

// snippetRunes bounds a row's preview: the list line is one ellipsized line, so
// anything past this would never be read, and the cache column stays small.
const snippetRunes = 200

// snippetFromMessage builds the row preview for one opened message: the decoded
// plain part when there is one (ADR-0008 already prefers plain), otherwise the
// text of the HTML part. A message with neither has no snippet, and its row
// renders subject-only.
func snippetFromMessage(m *mailparse.Message) string {
	if m == nil {
		return ""
	}
	if m.Plain != "" {
		return snippetText(m.Plain)
	}
	if m.HTML != "" {
		return snippetText(htmlText(m.HTML))
	}
	return ""
}

// htmlText returns the visible text of an HTML body. Every text node is followed
// by a space, so two words either side of a tag never run together; snippetText
// collapses the runs afterwards. The head, the stylesheet and the scripts are
// markup rather than prose and are skipped, so a snippet never opens with CSS.
func htmlText(doc string) string {
	root, err := html.Parse(strings.NewReader(doc))
	if err != nil {
		return ""
	}
	var b strings.Builder
	var walk func(*html.Node)
	walk = func(n *html.Node) {
		switch n.Type {
		case html.TextNode:
			b.WriteString(n.Data)
			b.WriteByte(' ')
			return
		case html.ElementNode:
			switch n.DataAtom {
			case atom.Head, atom.Style, atom.Script, atom.Title:
				return
			}
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			walk(c)
		}
	}
	walk(root)
	return b.String()
}

// snippetText flattens a body to the one-line preview the list row renders:
// every whitespace run (newlines included) becomes a single space, a quoted
// reply tail is dropped, and the result is capped at snippetRunes runes. The cap
// counts runes, not bytes, so a multi-byte body is not cut mid-character.
func snippetText(body string) string {
	flat := unquoted(strings.Join(strings.Fields(body), " "))
	if utf8.RuneCountInString(flat) > snippetRunes {
		flat = string([]rune(flat)[:snippetRunes])
	}
	return strings.TrimRight(flat, " ")
}

// unquoted returns snippet without the quoted reply it runs into, starting at
// the line that introduces the quote ("On Fri, Nov 6, 2026 at 2:44 PM Ana
// <ana@example.com> wrote:"). It is a port of parcel's Desk.zig unquoted, whose
// rule is: find the first " wrote:", look back at most 200 bytes for the nearest
// "On " that starts a word and has a digit somewhere before the " wrote:" (a
// date, so it is the quote's header rather than the writer's own sentence), and
// keep everything before it. A snippet that is all quote stays whole: there is
// nothing left to keep.
func unquoted(snippet string) string {
	wrote := strings.Index(snippet, " wrote:")
	if wrote < 0 {
		return snippet
	}
	// first bounds the lookback, so the scan is 200 bytes rather than the whole
	// snippet no matter how long the body is.
	first := max(wrote-200, 0)
	end := wrote
	for {
		// The nearest "On " before end; an earlier one is the writer's own
		// sentence, so a rejected candidate narrows the window and is not
		// reconsidered.
		found := strings.LastIndex(snippet[first:end], "On ")
		if found < 0 {
			return snippet
		}
		at := first + found
		end = at
		if at > 0 && snippet[at-1] != ' ' {
			continue
		}
		if !strings.ContainsAny(snippet[at:wrote], "0123456789") {
			continue
		}
		kept := strings.TrimRight(snippet[:at], " ")
		if kept == "" {
			return snippet
		}
		return kept
	}
}

// storeSnippet backfills the envelope cache's preview for a message whose body
// this open has already decoded. It is opportunistic: no IMAP fetch is made for
// it, a row that is never opened keeps no snippet, and a failed write is logged
// rather than failing the message view — the list is a preview, and the next
// open writes it again.
func (s *Server) storeSnippet(ctx context.Context, userID int64, mailbox string, uid, uidValidity uint32, snippet string) {
	if s.snippets == nil || snippet == "" {
		return
	}
	// The count is not used here: an unchanged preview is the common case and a
	// successful no-op needs no log line.
	if _, err := s.snippets.SetSnippet(ctx, userID, mailbox, uidValidity, uid, snippet); err != nil {
		s.logger.WarnContext(ctx, "snippet: store",
			"request_id", RequestID(ctx), "error", err)
	}
}
