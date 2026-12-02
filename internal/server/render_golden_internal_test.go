package server

import (
	"bytes"
	"flag"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// updateRenderBaseline rewrites the baselines instead of comparing against them.
// It exists because a change to a rendered page is sometimes the point (v2.0's
// tickets 04-08 each change one), and it must then be a deliberate, reviewable
// edit rather than a silent drift.
var updateRenderBaseline = flag.Bool("update-render-baseline", false,
	"rewrite the plain-GET render baselines under testdata/golden")

// plainGETBaselines is the document a page load must render, pinned byte for
// byte: the mailbox and the calendar, the two surfaces v2.0 ticket 03 promised
// not to move while it replaced the layout's view model, and the mailbox list
// route, whose page v2.0 ticket 04 converted from a bare list.
//
// This is a golden, not a substring check, on purpose: ticket 03's whole risk
// was that restructuring the renderer shifted markup nobody was looking at. A
// change here means a rendered page changed, which is a layout change and
// belongs to its own ticket with its own baseline commit.
func TestPlainGETRendersTheBaseline(t *testing.T) {
	for _, tc := range []struct {
		name    string
		target  string
		server  func(*testing.T) *Server
		handler func(*Server) http.HandlerFunc
	}{
		{
			name:    "mail",
			server:  func(t *testing.T) *Server { return messageTestServer(t, &fakeMessageStore{}) },
			handler: func(s *Server) http.HandlerFunc { return s.handleMail },
		},
		{
			name:    "mail-messages",
			target:  "/mail/messages?folder=INBOX",
			server:  func(t *testing.T) *Server { return messageTestServer(t, &fakeMessageStore{}) },
			handler: func(s *Server) http.HandlerFunc { return s.handleMailMessages },
		},
		{
			name:    "calendar",
			server:  func(t *testing.T) *Server { return calendarTestServer(t, nil, nil) },
			handler: func(s *Server) http.HandlerFunc { return s.handleCalendar },
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			target := tc.target
			if target == "" {
				target = "/" + tc.name
			}
			rec := httptest.NewRecorder()
			tc.handler(tc.server(t))(rec, messageRequest(t, target))
			if rec.Code != http.StatusOK {
				t.Fatalf("a plain GET %s returned %d, want 200:\n%s", target, rec.Code, rec.Body.String())
			}
			got := rec.Body.Bytes()
			path := filepath.Join("testdata", "golden", tc.name+".html")

			if *updateRenderBaseline {
				if err := os.WriteFile(path, got, 0o600); err != nil {
					t.Fatalf("rewrite the baseline %s: %v", path, err)
				}
				t.Logf("rewrote the baseline %s (%d bytes)", path, len(got))
				return
			}

			want, err := os.ReadFile(path)
			if err != nil {
				t.Fatalf("read the baseline %s: %v", path, err)
			}
			if bytes.Equal(got, want) {
				return
			}
			t.Errorf("a plain GET %s no longer renders the baseline %s: %s\n"+
				"If the change is intended, that is a layout change and belongs in its own "+
				"ticket: re-capture the baseline there with -update-render-baseline, and record "+
				"the diff in that ticket.",
				target, path, firstDifference(want, got))
		})
	}
}

// firstDifference describes where two documents stop agreeing: the first line
// that differs, and the first line either has and the other does not.
func firstDifference(want, got []byte) string {
	wantLines := strings.Split(string(want), "\n")
	gotLines := strings.Split(string(got), "\n")
	for i := range min(len(wantLines), len(gotLines)) {
		if wantLines[i] != gotLines[i] {
			return fmt.Sprintf("line %d differs:\n  baseline: %q\n  rendered: %q",
				i+1, wantLines[i], gotLines[i])
		}
	}
	if len(wantLines) != len(gotLines) {
		return fmt.Sprintf("the baseline has %d lines, the render has %d",
			len(wantLines), len(gotLines))
	}
	return "the documents differ but no line does: they end differently"
}
