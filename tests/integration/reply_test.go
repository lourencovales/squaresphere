// This file drives reply threading end to end against the provided mail server
// and a private Postgres schema: it APPENDs an original message, opens the
// reply form through the webmail, saves the prefilled reply as a draft, and
// reads the draft back out of \Drafts to assert the In-Reply-To and References
// headers were built from the original Message-ID. It skips cleanly when the
// shared dev environment is unavailable, so `go test ./...` stays green without
// those services.
package integration

import (
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"testing"

	goimap "github.com/emersion/go-imap/v2"
)

// replyOriginalRaw builds a deterministic text/plain original for the reply
// round-trip, addressed from Bob to the account.
func replyOriginalRaw(to, messageID string) string {
	headers := []string{
		"From: Bob Original <bob@example.test>",
		"To: " + to,
		"Subject: Reply round-trip original",
		"Date: Tue, 06 Oct 2026 12:00:00 +0000",
		"Message-ID: <" + messageID + ">",
		"Content-Type: text/plain; charset=utf-8",
		"Content-Transfer-Encoding: 7bit",
	}
	return strings.Join(headers, "\r\n") + "\r\n\r\n" + "original body line\r\n"
}

// replyExpunge marks one message deleted and expunges it on its own
// connection, so the test leaves INBOX and \Drafts clean.
func replyExpunge(t *testing.T, host string, port int, user, pass, folder string, uid goimap.UID) {
	t.Helper()
	c := dialComposeIMAP(t, host, port, user, pass)
	if _, err := c.Select(folder, nil).Wait(); err != nil {
		t.Errorf("select %q for cleanup: %v", folder, err)
		return
	}
	set := goimap.UIDSetNum(uid)
	if err := c.Store(set, &goimap.StoreFlags{
		Op:     goimap.StoreFlagsAdd,
		Flags:  []goimap.Flag{goimap.FlagDeleted},
		Silent: true,
	}, nil).Close(); err != nil {
		t.Errorf("mark %q uid %d deleted: %v", folder, uid, err)
	}
	if err := c.UIDExpunge(set).Close(); err != nil {
		t.Errorf("expunge %q uid %d: %v", folder, uid, err)
	}
}

// TestReplyThreadsHeadersRoundTrip is the ticket's integration probe: the reply
// form prefills from the original, and the saved message carries the threading
// headers built from the original Message-ID.
func TestReplyThreadsHeadersRoundTrip(t *testing.T) {
	loadDevEnv(t)
	host := requireEnv(t, "SQUARESPHERE_IMAP_HOST")
	port, err := strconv.Atoi(requireEnv(t, "SQUARESPHERE_IMAP_PORT"))
	if err != nil {
		t.Fatalf("SQUARESPHERE_IMAP_PORT: %v", err)
	}
	user := requireEnv(t, "SQUARESPHERE_TEST3_USER")
	pass := requireEnv(t, "SQUARESPHERE_TEST3_PASS")

	srv := newComposeTestServer(t, host, port)

	const messageID = "reply-roundtrip@webmail.test"
	seed := dialComposeIMAP(t, host, port, user, pass)
	uid := openAppend(t, seed, "INBOX", replyOriginalRaw(user, messageID))
	t.Cleanup(func() { replyExpunge(t, host, port, user, pass, "INBOX", uid) })

	// Log in through the webmail and read the session's CSRF token.
	token := srv.loginCSRFToken(t)
	login := srv.postForm(t, "/login", url.Values{
		"csrf_token": {token},
		"username":   {user},
		"password":   {pass},
	})
	login.Body.Close()
	if login.StatusCode != http.StatusSeeOther {
		t.Fatalf("POST /login status = %d, want 303", login.StatusCode)
	}
	sess := sessionCookie(t, login)

	var csrf string
	if err := srv.pool.QueryRow(t.Context(),
		`SELECT csrf_token FROM sessions WHERE id = $1`, sess.Value).Scan(&csrf); err != nil {
		t.Fatalf("read session CSRF token: %v", err)
	}

	// Open the reply form and assert it prefilled from the original.
	resp := srv.get(t, "/compose/reply?folder=INBOX&uid="+strconv.FormatUint(uint64(uid), 10))
	form, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("GET /compose/reply status = %d, want 200", resp.StatusCode)
	}
	for _, want := range []string{
		"Re: Reply round-trip original",
		`name="to"`,
		"bob@example.test",
		`name="in_reply_to"`,
		"&lt;" + messageID + "&gt;",
	} {
		if !strings.Contains(string(form), want) {
			t.Errorf("reply form missing %q:\n%s", want, form)
		}
	}

	// Save the prefilled reply as a draft.
	save := srv.postDraft(t, map[string]string{
		"csrf_token":  csrf,
		"to":          "bob@example.test",
		"subject":     "Re: Reply round-trip original",
		"body":        "> original body line",
		"body_format": "text",
		"in_reply_to": "<" + messageID + ">",
		"references":  "<" + messageID + ">",
	})
	saved, _ := io.ReadAll(save.Body)
	save.Body.Close()
	if save.StatusCode != http.StatusOK {
		t.Fatalf("POST /compose/draft status = %d, want 200 (body %q)", save.StatusCode, saved)
	}
	if !strings.Contains(string(saved), "Draft saved") {
		t.Fatalf("draft save did not confirm: %q", saved)
	}

	// Read the draft back and assert the threading headers.
	drafts := resolveDraftsFolder(t, host, port, user, pass)
	c := dialComposeIMAP(t, host, port, user, pass)
	uids := markedDrafts(t, c, drafts, user)
	if len(uids) != 1 {
		t.Fatalf("marked drafts = %d, want 1", len(uids))
	}
	t.Cleanup(func() { replyExpunge(t, host, port, user, pass, drafts, uids[0]) })

	raw := draftBody(t, c, uids[0])
	for _, want := range []string{
		"In-Reply-To: <" + messageID + ">",
		"References: <" + messageID + ">",
		"Subject: Re: Reply round-trip original",
		"> original body line",
	} {
		if !strings.Contains(raw, want) {
			t.Errorf("stored reply draft missing %q:\n%s", want, raw)
		}
	}
}
