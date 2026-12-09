// This file probes HTML sanitization end to end against the in-process fake
// server: it APPENDs messages carrying hostile HTML, fetches each through the
// real IMAP open path (so the bytes come off the wire and through the MIME
// parser), and runs the decoded HTML through the same sanitize.RenderBody +
// sanitize.MessageDocument pipeline the message view uses. It mirrors the
// real-stack sanitize probe hermetically.
package faketier

import (
	"strings"
	"testing"
	"time"

	goimap "github.com/emersion/go-imap/v2"

	webimap "git.assilvestrar.club/lourenco/squaresphere/internal/imap"
	"git.assilvestrar.club/lourenco/squaresphere/internal/sanitize"
)

// sanitizeMessageOrigin is the origin the message-scope CSP is built for, as if
// the frame were served from the app's own host.
const sanitizeMessageOrigin = "https://mail.assilvestrar.club"

// sanitizeProbes is the hostile corpus: the construct, a marker that must
// survive, the unsafe substrings that must be gone, and whether it carries a
// remote image the sanitizer must block.
var sanitizeProbes = []struct {
	name      string
	html      string
	mustHave  string
	forbidden []string
	blocked   bool
}{
	{"script element", `<p>visible</p><script>alert(1)</script>`, "visible", []string{"<script", "alert(1)"}, false},
	{"event handler", `<img src="cid:nope@webmail.test" onerror="alert(1)">`, "", []string{"onerror", "alert(1)"}, false},
	{"javascript href", `<a href="javascript:alert(1)">click</a>`, "click", []string{"javascript", "alert(1)"}, false},
	{"iframe element", `<iframe src="https://evil.example/"></iframe><p>visible</p>`, "visible", []string{"<iframe", "evil.example"}, false},
	{"svg onload", `<svg onload="alert(1)"><circle r="1"/></svg>`, "", []string{"<svg", "onload", "alert(1)"}, false},
	{"remote image", `<p>visible</p><img src="https://tracker.example/pixel.png">`, "visible", nil, true},
	{"css url", `<div style="position:fixed;background:url(http://evil.example/t.gif)">visible</div>`, "visible", []string{"position:fixed", "url(", "evil.example"}, false},
}

// TestSanitizeProbesThroughFetch fetches each hostile message and runs it
// through the production sanitize pipeline.
func TestSanitizeProbesThroughFetch(t *testing.T) {
	fake := startFakeIMAP(t)
	ctx := t.Context()

	seed := fake.dialClient(t)
	fake.createMailbox(t, seed, "SanitizeTest")
	base := time.Date(2026, 2, 27, 12, 0, 0, 0, time.UTC)
	uids := make([]goimap.UID, len(sanitizeProbes))
	for i, probe := range sanitizeProbes {
		uids[i] = fake.appendMessage(t, seed, "SanitizeTest", base, []byte(sanitizeMessage(fakeUser, probe.html)))
	}

	registry, err := webimap.NewRegistry(fake.config(), webimap.RegistryOptions{
		Pool: webimap.PoolOptions{MaxConns: 1},
	})
	if err != nil {
		t.Fatalf("NewRegistry: %v", err)
	}
	t.Cleanup(func() { _ = registry.Close() })

	lease, err := registry.Acquire(ctx, fakeUser, fakePass)
	if err != nil {
		t.Fatalf("Acquire: %v", err)
	}
	defer lease.Release()
	if _, err := lease.Select(ctx, "SanitizeTest"); err != nil {
		t.Fatalf("Select: %v", err)
	}

	for i, probe := range sanitizeProbes {
		t.Run(probe.name, func(t *testing.T) {
			opened, err := lease.OpenMessage(ctx, uids[i], webimap.OpenOptions{})
			if err != nil {
				t.Fatalf("OpenMessage: %v", err)
			}
			if !strings.Contains(opened.Message.HTML, probe.html) {
				t.Fatalf("fetched HTML = %q, want it to carry %q", opened.Message.HTML, probe.html)
			}

			body, blocked := sanitize.RenderBody(opened.Message.HTML, opened.Message.InlineCID, sanitize.RemoteAsk, nil)
			if probe.mustHave != "" && !strings.Contains(body, probe.mustHave) {
				t.Errorf("sanitized body %q lost the visible text %q", body, probe.mustHave)
			}
			for _, bad := range probe.forbidden {
				if strings.Contains(body, bad) {
					t.Errorf("sanitized body %q still contains %q", body, bad)
				}
			}
			if probe.blocked {
				if !blocked {
					t.Errorf("RenderBody reported no blocked remote image; body = %q", body)
				}
				if !strings.Contains(body, sanitize.BlockedPlaceholder) {
					t.Errorf("body = %q, want the blocked placeholder %q", body, sanitize.BlockedPlaceholder)
				}
				if !strings.Contains(body, "data-blocked-src") {
					t.Errorf("body = %q, want the original URL preserved in data-blocked-src", body)
				}
			}

			doc := sanitize.MessageDocument(body, sanitize.MessageScopeCSP(sanitizeMessageOrigin, false), sanitize.FrameOptions{})
			if strings.Contains(doc, "'self'") {
				t.Errorf("message-frame CSP still uses 'self', which never matches an opaque origin:\n%s", doc)
			}
			if want := "img-src " + sanitizeMessageOrigin + ";"; !strings.Contains(doc, want) {
				t.Errorf("message-frame CSP does not name the request origin %q:\n%s", want, doc)
			}
		})
	}
}

// sanitizeMessage builds a single-part text/html message carrying html.
func sanitizeMessage(to, html string) string {
	headers := []string{
		"From: Sanitizer Probe <probe@webmail.test>",
		"To: " + to,
		"Subject: sanitizer probe",
		"Date: Tue, 06 Oct 2026 12:00:00 +0000",
		"Message-ID: <sanitize-probe@webmail.test>",
		"MIME-Version: 1.0",
		"Content-Type: text/html; charset=utf-8",
		"Content-Transfer-Encoding: 8bit",
	}
	return strings.Join(headers, "\r\n") + "\r\n\r\n" + html + "\r\n"
}
