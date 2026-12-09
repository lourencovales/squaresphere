package server

import (
	"context"
	"errors"
	"strings"
	"testing"

	"git.assilvestrar.club/lourenco/squaresphere/internal/mailparse"
)

// TestUnquotedDropsTheQuotedTail pins the port of parcel's `unquoted` with
// parcel's own cases: a plain sentence keeps its whole text, a "On … wrote:"
// tail is cut from the "On " that starts it, a writer's own "On Monday" is not
// mistaken for a quote header (no date in between), and a snippet that is
// nothing but quote stays whole because there is nothing left to keep.
func TestUnquotedDropsTheQuotedTail(t *testing.T) {
	tests := []struct {
		name    string
		snippet string
		want    string
	}{
		{
			name:    "plain snippet is untouched",
			snippet: "awesome, i will wait eagerly.",
			want:    "awesome, i will wait eagerly.",
		},
		{
			name:    "quote header takes the tail with it",
			snippet: "awesome, i will wait eagerly. On Fri, Nov 6, 2026 at 2:44 PM Quinn <q@example.com> wrote: Hey there",
			want:    "awesome, i will wait eagerly.",
		},
		{
			name:    "an earlier On with a date in between stays the writer's sentence",
			snippet: "On second thought, yes. On Tue, Nov 3, 2026 at 12:57 PM Matt <m@example.com> wrote: The order",
			want:    "On second thought, yes.",
		},
		{
			name:    "no date means the writer's own words",
			snippet: "Sure. On Monday we wrote: the plan, and it held",
			want:    "Sure. On Monday we wrote: the plan, and it held",
		},
		{
			name:    "an all-quote snippet stays whole",
			snippet: "On Fri, Nov 6, 2026 at 2:44 PM Ana <a@example.com> wrote: Hi",
			want:    "On Fri, Nov 6, 2026 at 2:44 PM Ana <a@example.com> wrote: Hi",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := unquoted(tt.snippet); got != tt.want {
				t.Errorf("unquoted(%q) = %q, want %q", tt.snippet, got, tt.want)
			}
		})
	}
}

// TestUnquotedLooksBackOnlyTwoHundredBytes pins the bound: the "On " that starts
// the quote header has to be within 200 bytes of the " wrote:" it introduces, so
// a header further back is not mistaken for one.
func TestUnquotedLooksBackOnlyTwoHundredBytes(t *testing.T) {
	const wrote = " wrote: quoted text"
	nearby := "hello On Fri, 1 Jan 2026 " + strings.Repeat("a", 150) + wrote
	if got, want := unquoted(nearby), "hello"; got != want {
		t.Errorf("unquoted(nearby) = %q, want %q", got, want)
	}

	farAway := "hello On Fri, 1 Jan 2026 " + strings.Repeat("a", 250) + wrote
	if got := unquoted(farAway); got != farAway {
		t.Errorf("unquoted(far away) = %q, want the snippet unchanged", got)
	}
}

// TestSnippetTextFlattensToOneLine pins the preview the row renders: whitespace
// runs (newlines included) become single spaces, the quote tail is dropped, and
// the result is capped at snippetRunes runes rather than bytes, so a multi-byte
// body is never cut mid-character.
func TestSnippetTextFlattensToOneLine(t *testing.T) {
	tests := []struct {
		name string
		body string
		want string
	}{
		{"plain", "Hello there", "Hello there"},
		{"newlines and runs", "Hello\n\n  there\t\tfriend \n", "Hello there friend"},
		{
			name: "quote dropped before the cap",
			body: "Sounds good. On Fri, Nov 6, 2026 at 2:44 PM Ana <a@example.com> wrote:\n> old text",
			want: "Sounds good.",
		},
		{"blank", " \n\t ", ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := snippetText(tt.body); got != tt.want {
				t.Errorf("snippetText(%q) = %q, want %q", tt.body, got, tt.want)
			}
		})
	}

	t.Run("capped at 200 runes", func(t *testing.T) {
		// A rune that encodes to four bytes: a byte-based cap would cut it.
		body := strings.Repeat("é", snippetRunes+50)
		got := snippetText(body)
		if n := len([]rune(got)); n != snippetRunes {
			t.Errorf("snippetText length = %d runes, want %d", n, snippetRunes)
		}
		if !strings.HasPrefix(body, got) {
			t.Errorf("snippetText is not a prefix of the body: %q", got)
		}
	})
}

// TestMessageViewStoresTheSnippetFromTheDecodedBody pins the write-back: the
// message-open path stores a preview built from the body it has already decoded,
// so the list gains a snippet without any extra fetch.
func TestMessageViewStoresTheSnippetFromTheDecodedBody(t *testing.T) {
	tests := []struct {
		name string
		msg  *mailparse.Message
		want string
	}{
		{
			name: "plain body",
			msg:  &mailparse.Message{Plain: "Hello\n\n  there   friend"},
			want: "Hello there friend",
		},
		{
			name: "html-only body",
			msg:  &mailparse.Message{HTML: "<p>Plain <b>as</b> headings</p>"},
			want: "Plain as headings",
		},
		{
			name: "quoted tail dropped",
			msg: &mailparse.Message{
				Plain: "Sounds good. On Fri, Nov 6, 2026 at 2:44 PM Ana <a@example.test> wrote:\n> old",
			},
			want: "Sounds good.",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			snippets := &fakeSnippetStore{}
			src := &fakeMessageSource{opened: &OpenedMessage{UID: 2, UIDValidity: 9, Message: tt.msg}}
			s := messageViewServer(t, &fakeMessageStore{}, src, WithSnippetStore(snippets))

			renderMessageView(t, s, "/mail/message?folder=INBOX&uid=2")

			if len(snippets.writes) != 1 {
				t.Fatalf("snippet writes = %d, want 1: %+v", len(snippets.writes), snippets.writes)
			}
			got := snippets.writes[0]
			if got.Mailbox != "INBOX" || got.UID != 2 || got.UIDValidity != 9 || got.Text != tt.want {
				t.Errorf("snippet write = %+v, want INBOX/9/2 %q", got, tt.want)
			}
		})
	}
}

// TestMessageViewWritesNoSnippetWithoutABody pins the other half of
// "opportunistic": a message with no body has nothing to preview, so the row
// stays subject-only and the cache takes no write at all.
func TestMessageViewWritesNoSnippetWithoutABody(t *testing.T) {
	snippets := &fakeSnippetStore{}
	src := &fakeMessageSource{opened: &OpenedMessage{UID: 2, Message: &mailparse.Message{
		Header: mailparse.Header{Subject: "Headers only"},
	}}}
	s := messageViewServer(t, &fakeMessageStore{}, src, WithSnippetStore(snippets))

	renderMessageView(t, s, "/mail/message?folder=INBOX&uid=2")

	if len(snippets.writes) != 0 {
		t.Errorf("snippet writes = %+v, want none for a message with no body", snippets.writes)
	}
}

// TestMessageViewSurvivesASnippetWriteFailure pins the failure contract: the
// preview is a cache backfill, so a store error is logged and the message still
// renders.
func TestMessageViewSurvivesASnippetWriteFailure(t *testing.T) {
	snippets := &fakeSnippetStore{err: errors.New("store down")}
	src := &fakeMessageSource{opened: &OpenedMessage{UID: 2, Message: &mailparse.Message{Plain: "Hello"}}}
	s := messageViewServer(t, &fakeMessageStore{}, src, WithSnippetStore(snippets))

	body := renderMessageView(t, s, "/mail/message?folder=INBOX&uid=2")

	if !strings.Contains(body, `class="message-view"`) {
		t.Errorf("a failed snippet write broke the message view:\n%s", body)
	}
}

// fakeSnippetStore records the preview write-backs the message-open path makes.
type fakeSnippetStore struct {
	writes []fakeSnippet
	err    error
}

func (f *fakeSnippetStore) SetSnippet(_ context.Context, _ int64, mailbox string, uidValidity, uid uint32, snippet string) (int64, error) {
	f.writes = append(f.writes, fakeSnippet{Mailbox: mailbox, UIDValidity: uidValidity, UID: uid, Text: snippet})
	return 1, f.err
}
