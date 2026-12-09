// This file probes HTML sanitization end to end against the provided mail
// server: it APPENDs messages carrying hostile HTML, fetches each one through
// the real IMAP open path (so the bytes come off the wire and through the MIME
// parser), and runs the decoded HTML through the same sanitize.RenderBody +
// sanitize.MessageDocument pipeline the message view uses. It asserts the
// sanitizer strips scripts, event handlers, javascript: URLs, iframes and CSS
// resource loads, rewrites a remote image to the same-origin placeholder, and
// that the sandboxed frame's CSP names the request origin instead of the
// opaque-origin-blind 'self' token (ADR-0009).
//
// It uses the test3 lane and a scratch mailbox it removes, and skips cleanly
// when the shared dev environment file is absent.
package integration

import (
	"strings"
	"testing"

	goimap "github.com/emersion/go-imap/v2"

	"git.assilvestrar.club/lourenco/squaresphere/internal/imap"
	"git.assilvestrar.club/lourenco/squaresphere/internal/sanitize"
)

// sanitizeMailbox is a scratch mailbox this test creates and removes.
var sanitizeMailbox = scratchName("SanitizeProbeTest")

// sanitizeMessageOrigin is the origin the message-scope CSP is built for, as if
// the frame were served from the app's own host.
const sanitizeMessageOrigin = "https://mail.assilvestrar.club"

// sanitizeProbes is the hostile corpus. Each case carries a marker that must
// survive the sanitizer (so a case that produced no body cannot pass silently),
// the unsafe constructs that must be gone, and - for the remote-image case - the
// blocked placeholder it must be rewritten to.
var sanitizeProbes = []struct {
	name        string
	html        string
	mustContain string
	forbidden   []string
	blocked     bool
}{
	{
		name:        "script element",
		html:        `<p>visible</p><script>alert(1)</script>`,
		mustContain: "visible",
		forbidden:   []string{"<script", "alert(1)"},
	},
	{
		name:        "event handler attribute",
		html:        `<img src="cid:nope@webmail.test" onerror="alert(1)">`,
		mustContain: "",
		forbidden:   []string{"onerror", "alert(1)"},
	},
	{
		name:        "javascript href",
		html:        `<a href="javascript:alert(1)">click</a>`,
		mustContain: "click",
		forbidden:   []string{"javascript", "alert(1)"},
	},
	{
		name:        "entity-encoded javascript href",
		html:        `<a href="&#106;avascript:alert(1)">click</a>`,
		mustContain: "click",
		forbidden:   []string{"javascript", "alert(1)"},
	},
	{
		name:        "iframe element",
		html:        `<iframe src="https://evil.example/"></iframe><p>visible</p>`,
		mustContain: "visible",
		forbidden:   []string{"<iframe", "evil.example"},
	},
	{
		name:        "svg onload",
		html:        `<svg onload="alert(1)"><circle r="1"/></svg>`,
		mustContain: "",
		forbidden:   []string{"<svg", "onload", "alert(1)"},
	},
	{
		name:        "remote image is blocked",
		html:        `<p>visible</p><img src="https://tracker.example/pixel.png">`,
		mustContain: "visible",
		forbidden:   []string{"srcset"},
		blocked:     true,
	},
	{
		name:        "css url and fixed overlay",
		html:        `<div style="position:fixed;background:url(http://evil.example/t.gif)">visible</div>`,
		mustContain: "visible",
		forbidden:   []string{"position:fixed", "url(", "evil.example"},
	},
}

// TestSanitizeProbesThroughFetch fetches each hostile message over IMAP and
// runs it through the production sanitize pipeline.
func TestSanitizeProbesThroughFetch(t *testing.T) {
	acct := accountFor(t, lane3)
	mailbox := scratchMailbox(t, acct, sanitizeMailbox)
	ctx := t.Context()

	seeder := dialAccount(t, acct)
	// APPEND every probe before SELECT so the selected snapshot already holds
	// them; the open path fetches by UID from that snapshot.
	uids := make([]goimap.UID, len(sanitizeProbes))
	for i, probe := range sanitizeProbes {
		uids[i] = openAppend(t, seeder, mailbox, sanitizeMessage(acct.user, probe.html))
	}

	registry, err := imap.NewRegistry(imap.Config{Host: acct.host, Port: acct.port}, imap.RegistryOptions{
		Pool: imap.PoolOptions{MaxConns: 1},
	})
	if err != nil {
		t.Fatalf("NewRegistry: %v", err)
	}
	t.Cleanup(func() {
		if err := registry.Close(); err != nil {
			t.Logf("registry close: %v", err)
		}
	})

	lease, err := registry.Acquire(ctx, acct.user, acct.pass)
	if err != nil {
		t.Fatalf("Acquire: %v", err)
	}
	defer lease.Release()
	if _, err := lease.Select(ctx, mailbox); err != nil {
		t.Fatalf("Select %q: %v", mailbox, err)
	}

	for i, probe := range sanitizeProbes {
		t.Run(probe.name, func(t *testing.T) {
			opened, err := lease.OpenMessage(ctx, uids[i], imap.OpenOptions{})
			if err != nil {
				t.Fatalf("OpenMessage: %v", err)
			}
			if got := opened.Message.HTML; !strings.Contains(got, probe.html) {
				t.Fatalf("fetched HTML = %q, want it to carry the probe payload %q", got, probe.html)
			}

			body, blocked := sanitize.RenderBody(opened.Message.HTML, opened.Message.InlineCID, sanitize.RemoteAsk, nil)
			if probe.mustContain != "" && !strings.Contains(body, probe.mustContain) {
				t.Errorf("sanitized body %q lost the visible text %q", body, probe.mustContain)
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
			}

			doc := sanitize.MessageDocument(body, sanitize.MessageScopeCSP(sanitizeMessageOrigin, false), sanitize.FrameOptions{})
			if strings.Contains(doc, "'self'") {
				t.Errorf("message-frame CSP still uses 'self', which never matches an opaque origin (ADR-0009):\n%s", doc)
			}
			if want := `http-equiv="Content-Security-Policy"`; !strings.Contains(doc, want) {
				t.Errorf("rendered frame document is missing the CSP meta %s:\n%s", want, doc)
			}
			if want := "img-src " + sanitizeMessageOrigin + ";"; !strings.Contains(doc, want) {
				t.Errorf("message-frame CSP does not name the request origin %q:\n%s", sanitizeMessageOrigin, doc)
			}
		})
	}
}

// sanitizeMessageBlockedPlaceholder is asserted by name so a policy change that
// stops rewriting remote images is caught even if the URL text survives in
// data-blocked-src.
func TestSanitizeRemoteImageBlocked(t *testing.T) {
	acct := accountFor(t, lane3)
	mailbox := scratchMailbox(t, acct, sanitizeMailbox)
	ctx := t.Context()

	seeder := dialAccount(t, acct)
	uid := openAppend(t, seeder, mailbox, sanitizeMessage(acct.user,
		`<p>visible</p><img src="https://tracker.example/pixel.png">`))

	registry, err := imap.NewRegistry(imap.Config{Host: acct.host, Port: acct.port}, imap.RegistryOptions{
		Pool: imap.PoolOptions{MaxConns: 1},
	})
	if err != nil {
		t.Fatalf("NewRegistry: %v", err)
	}
	t.Cleanup(func() { _ = registry.Close() })
	lease, err := registry.Acquire(ctx, acct.user, acct.pass)
	if err != nil {
		t.Fatalf("Acquire: %v", err)
	}
	defer lease.Release()
	if _, err := lease.Select(ctx, mailbox); err != nil {
		t.Fatalf("Select %q: %v", mailbox, err)
	}

	opened, err := lease.OpenMessage(ctx, uid, imap.OpenOptions{})
	if err != nil {
		t.Fatalf("OpenMessage: %v", err)
	}
	body, blocked := sanitize.RenderBody(opened.Message.HTML, opened.Message.InlineCID, sanitize.RemoteAsk, nil)
	if !blocked {
		t.Errorf("RenderBody reported no remote image blocked; body = %q", body)
	}
	if !strings.Contains(body, sanitize.BlockedPlaceholder) {
		t.Errorf("body = %q, want the blocked placeholder %q", body, sanitize.BlockedPlaceholder)
	}
	if !strings.Contains(body, "data-blocked-src") {
		t.Errorf("body = %q, want the original URL preserved in data-blocked-src", body)
	}
}

// sanitizeMessage builds a single-part text/html message carrying html. A unique
// subject is not needed: the scratch mailbox is empty for every fetch.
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
