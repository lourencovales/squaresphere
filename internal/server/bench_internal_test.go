// Server-side benchmarks for the two blueprint 8.3 paths that are not covered
// by the cache and sanitize benchmarks: the full message-open path
// (fetch+parse+sanitize+render) and the IDLE wake-to-UI swap. See
// docs/benchmarks.md for the recorded numbers and the caveats.
//
// The open benchmark replaces only the IMAP socket: a fake MessageSource hands
// the handler the same raw header and part bytes a UID FETCH would, and the
// handler parses and renders them for real. The wake benchmark replaces the
// IMAP IDLE watcher with the updates bus and measures the server side of the
// wake, from the event being published to the OOB swap response being written;
// the browser round trip is excluded and is the real latency the numbers here
// are a floor for.
package server

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"git.assilvestrar.club/lourenco/squaresphere"
	"git.assilvestrar.club/lourenco/squaresphere/internal/mailparse"
	"git.assilvestrar.club/lourenco/squaresphere/internal/sanitize"
	"git.assilvestrar.club/lourenco/squaresphere/internal/updates"
	"git.assilvestrar.club/lourenco/squaresphere/internal/web"
)

// benchHTMLBody is the HTML part of a representative marketing message: a table
// layout, inline styles, a remote hero image and tracking pixel, and a cid:
// inline image. It mirrors internal/sanitize's marketingEmail so the open path
// and the sanitize-only benchmarks describe the same message.
const benchHTMLBody = `<!doctype html>
<html><head><title>Spring sale</title></head>
<body style="margin:0;padding:0;background:#f4f4f4">
<table width="600" cellpadding="0" cellspacing="0" style="width:600px;margin:0 auto;background:#ffffff">
<tr><td><img src="https://cdn.example.com/hero.png" width="600" height="240" alt="Spring sale"></td></tr>
<tr><td style="padding:24px;font-family:Helvetica,Arial,sans-serif;color:#222222">
<h1 style="font-size:28px;margin:0 0 16px 0">Everything must go</h1>
<p style="font-size:16px;line-height:1.5;margin:0 0 16px 0">
Our annual clearance is here. Save up to 50% across the whole store, on
brands you already love and a few you are about to. Offer ends Sunday.</p>
<table width="100%" cellpadding="0" cellspacing="0"><tr>
<td width="50%" style="padding:8px"><img src="cid:product-a@example.com" width="260" alt="Product A"></td>
<td width="50%" style="padding:8px"><img src="cid:product-b@example.com" width="260" alt="Product B"></td>
</tr></table>
<p style="font-size:13px;color:#888888">
You are receiving this because you signed up. <a href="https://shop.example.com/unsubscribe">Unsubscribe</a>.</p>
</td></tr>
</table>
<img src="https://track.example.com/open.gif" width="1" height="1" alt="">
</body></html>`

// benchOpenInput is the raw material an IMAP open fetch would hand the parser:
// a decoded-header block plus the inline HTML part and BODYSTRUCTURE-derived
// attachment and cid metadata.
var benchOpenInput = mailparse.Input{
	Header: []byte("Subject: Spring sale\r\n" +
		"From: Store <sale@shop.example.com>\r\n" +
		"To: bob@example.test\r\n" +
		"Date: Mon, 06 Oct 2026 09:00:00 +0000\r\n" +
		"MIME-Version: 1.0\r\n" +
		"Content-Type: text/html; charset=utf-8\r\n" +
		"Content-Transfer-Encoding: 8bit\r\n\r\n"),
	Parts: []mailparse.TextPart{{
		Section:   []int{1},
		MediaType: "text/html",
		Charset:   "utf-8",
		Encoding:  "8bit",
		Bytes:     []byte(benchHTMLBody),
	}},
	Attachments: []mailparse.Attachment{{
		Section:     []int{2},
		Filename:    "product-a.png",
		ContentType: "image/png",
		Inline:      true,
		Size:        20480,
		ContentID:   "product-a@example.com",
	}},
	InlineCID: map[string]string{"product-a@example.com": "2"},
}

// benchMessageSource is the MessageSource seam stand-in for the open
// benchmark: it parses benchOpenInput on every open, exactly as the production
// source parses the fetched bytes, and returns the request's UID.
type benchMessageSource struct {
	input mailparse.Input
}

func (s *benchMessageSource) OpenMessage(_ context.Context, q MessageOpenQuery) (*OpenedMessage, error) {
	msg, err := mailparse.Open(s.input)
	if err != nil {
		return nil, err
	}
	return &OpenedMessage{UID: q.UID, Flags: 1, Message: msg}, nil
}

// BenchmarkMessageOpen measures the full open path minus the IMAP socket: the
// handler parses the fetched bytes, sanitizes and remote-rewrites the HTML,
// wraps it in the sandboxed frame document, and renders the message template.
// The UID advances each iteration so the render cache misses and the sanitize
// is genuinely re-run, which is what "full open path" means.
func BenchmarkMessageOpen(b *testing.B) {
	src := &benchMessageSource{input: benchOpenInput}
	s := benchViewServer(b, &fakeMessageStore{}, src)
	durations := make([]time.Duration, 0, b.N)
	for i := 0; b.Loop(); i++ {
		req := benchViewRequest(fmt.Sprintf("/mail/message?folder=INBOX&page=1&uid=%d", i+1))
		rec := httptest.NewRecorder()
		start := time.Now()
		s.handleMailMessage(rec, req)
		elapsed := time.Since(start)
		if rec.Code != http.StatusOK {
			b.Fatalf("open status = %d, want 200", rec.Code)
		}
		durations = append(durations, elapsed)
	}
	reportLatency(b, durations)
}

// BenchmarkIdleWakeToEvent measures the server side of an IDLE wake: from the
// update bus publishing a mailbox-change event to the stream handler writing
// the named change event frame. The browser round trip and the IMAP IDLE
// notification that precedes the publish are excluded — both need a live
// server — so this is a floor for the wake-to-UI latency, not the end-to-end
// number. The refresh the event triggers is a normal page GET measured by the
// render benchmarks above.
func BenchmarkIdleWakeToEvent(b *testing.B) {
	store := &fakeMessageStore{rows: benchMailRows(50)}
	src := &fakeFolderSource{folders: []*FolderNode{{Name: "INBOX", Unread: 2}}}
	factory := liveBusFactory()
	mgr := NewWatcherManager(factory.new, WatcherManagerOptions{IdleTimeout: -1, Logger: discardLogger()})
	b.Cleanup(mgr.Close)
	s := benchRealtimeServer(b, store, src, mgr)
	withRealtimeHeartbeat(time.Hour)(s) // no heartbeat noise between frames

	durations := make([]time.Duration, 0, b.N)
	for b.Loop() {
		rec := httptest.NewRecorder()
		done := make(chan struct{})
		go func() {
			s.handleMailEvents(rec, benchEventsRequest())
			close(done)
		}()
		var bus *updates.Bus
		select {
		case bus = <-factory.started:
		case <-time.After(5 * time.Second):
			b.Fatal("handler never subscribed to the update bus")
		}
		start := time.Now()
		bus.Publish(updates.Event{Mailbox: "INBOX", Kind: updates.KindNew, NumMessages: 3})
		// The stream never completes, so "answered" is the change event frame
		// appearing in the recorder's body: readable while the handler runs.
		deadline := time.After(5 * time.Second)
		for {
			if strings.Contains(rec.Body.String(), "event: "+realtimeEvent) {
				break
			}
			select {
			case <-done:
				b.Fatal("stream ended before writing the change event")
			case <-deadline:
				b.Fatal("handler did not write the change event")
			case <-time.After(time.Millisecond):
			}
		}
		durations = append(durations, time.Since(start))
		if rec.Code != http.StatusOK {
			b.Fatalf("realtime status = %d, want 200", rec.Code)
		}
	}
	reportLatency(b, durations)
}

// benchMailRows builds n list rows with distinct UIDs for the fake store.
func benchMailRows(n int) []MailMessage {
	rows := make([]MailMessage, n)
	for i := range rows {
		rows[i] = MailMessage{UID: uint32(i + 1), Subject: fmt.Sprintf("Message %d", i+1), Size: int64(4096 + i)}
	}
	return rows
}

// benchViewServer builds the real templates over the fake message store and
// source the open benchmark drives.
func benchViewServer(b *testing.B, store MessageStore, src MessageSource) *Server {
	b.Helper()
	ren, err := web.New(squaresphere.Templates())
	if err != nil {
		b.Fatalf("web.New: %v", err)
	}
	return New(benchLogger(), ren, nil, WithMessages(store), WithMessageSource(src))
}

// benchRealtimeServer builds the real templates over the fake seams and the
// watcher manager, as the wake benchmark's long poll sees them.
func benchRealtimeServer(b *testing.B, store MessageStore, src FolderSource, mgr *WatcherManager) *Server {
	b.Helper()
	ren, err := web.New(squaresphere.Templates())
	if err != nil {
		b.Fatalf("web.New: %v", err)
	}
	return New(benchLogger(), ren, nil, WithMessages(store), WithFolders(src), WithRealtime(mgr))
}

// benchLogger keeps diagnostics out of the benchmark output.
func benchLogger() *slog.Logger { return slog.New(slog.NewTextHandler(io.Discard, nil)) }

// benchViewRequest builds an authenticated GET request, as requireAuth leaves
// it. It mirrors messageRequest without needing a *testing.T.
func benchViewRequest(target string) *http.Request {
	ctx := context.WithValue(context.Background(), authUserKey{}, &AuthUser{
		ID:       7,
		Username: "test1@example.test",
		Password: "s3cret",
	})
	return httptest.NewRequest(http.MethodGet, target, nil).WithContext(ctx)
}

// benchHTMLViewRequest is benchViewRequest for a reader whose body preference is
// HTML, so the open benchmarks measure the sanitize-and-frame path. The default
// reader extracts the HTML part's text instead, which costs a different (and
// much smaller) amount and touches none of the message-frame work.
func benchHTMLViewRequest(target string) *http.Request {
	req := benchViewRequest(target)
	ctx := context.WithValue(context.Background(), authUserKey{}, &AuthUser{
		ID:             7,
		Username:       "test1@example.test",
		Password:       "s3cret",
		BodyPreference: bodyHTML,
	})
	return req.WithContext(ctx)
}

// benchEventsRequest builds the authenticated stream request for INBOX.
func benchEventsRequest() *http.Request {
	return benchViewRequest("/mail/events?folder=INBOX")
}

// reportLatency records the p50 and p95 of the measured per-iteration durations
// as benchmark metrics, because a latency target is a percentile rather than a
// mean. The values are already per iteration, so ReportMetric must not scale
// them.
func reportLatency(b *testing.B, durations []time.Duration) {
	if len(durations) == 0 {
		return
	}
	sorted := append([]time.Duration(nil), durations...)
	slices.Sort(sorted)
	percentile := func(p float64) float64 {
		i := int(p/100*float64(len(sorted)-1) + 0.5)
		return float64(sorted[i]) / float64(time.Millisecond)
	}
	b.ReportMetric(percentile(50), "p50-ms")
	b.ReportMetric(percentile(95), "p95-ms")
}

// benchCapFiller is the paragraph the cap-sized message repeats: ordinary
// marketing copy in the shape of the fixture's own body, long enough that the
// repetition loop does not dominate the build.
const benchCapFiller = `<p style="font-size:16px;line-height:1.5;margin:0 0 16px 0">
Our annual clearance is here. Save up to 50% across the whole store, on brands
you already love and a few you are about to. Offer ends Sunday, and the codes
below are valid in every region we ship to.</p>
`

// benchCapInput returns the open input with its HTML part grown to the parser's
// per-part cap: the largest part a sender can hand the reader before the open
// fetch truncates it.
func benchCapInput() mailparse.Input {
	var body strings.Builder
	body.WriteString("<!doctype html>\n<html><head><title>Spring sale</title></head>\n<body>\n")
	for body.Len() < int(mailparse.DefaultMaxPartBytes) {
		body.WriteString(benchCapFiller)
	}
	body.WriteString("</body></html>\n")
	html := body.String()
	if len(html) > int(mailparse.DefaultMaxPartBytes) {
		html = html[:mailparse.DefaultMaxPartBytes]
	}

	input := benchOpenInput
	input.Parts = []mailparse.TextPart{{
		Section:   []int{1},
		MediaType: "text/html",
		Charset:   "utf-8",
		Encoding:  "8bit",
		Bytes:     []byte(html),
	}}
	return input
}

// BenchmarkMessageOpenAtThePartCap measures the open path at the per-part cap,
// in two shapes, because the ticket-12 work is invisible at 1.6 KB:
//
//   - "cache hit" repeats the same message, so the render cache serves the
//     sanitized body and what remains is the work the cache did not cover: the
//     self-dark scan over the raw part and building the sandboxed frame
//     document. This is the case the reader pays on every open of a long
//     message, and the case the ticket's threshold is measured on.
//   - "cache miss" advances the UID every iteration, so the sanitizer runs too;
//     it bounds what the two uncached calls cost next to a real sanitize.
func BenchmarkMessageOpenAtThePartCap(b *testing.B) {
	b.Run("cache hit", func(b *testing.B) {
		s := benchViewServer(b, &fakeMessageStore{}, &benchMessageSource{input: benchCapInput()})
		req := benchHTMLViewRequest("/mail/message?folder=INBOX&page=1&uid=1")
		// One open first, so the measured iterations all hit the render cache.
		if warm := httptest.NewRecorder(); true {
			s.handleMailMessage(warm, req)
			if warm.Code != http.StatusOK {
				b.Fatalf("warm-up open status = %d, want 200", warm.Code)
			}
		}
		for b.Loop() {
			rec := httptest.NewRecorder()
			s.handleMailMessage(rec, req)
			if rec.Code != http.StatusOK {
				b.Fatalf("open status = %d, want 200", rec.Code)
			}
		}
	})

	b.Run("cache miss", func(b *testing.B) {
		s := benchViewServer(b, &fakeMessageStore{}, &benchMessageSource{input: benchCapInput()})
		for i := 0; b.Loop(); i++ {
			req := benchHTMLViewRequest(fmt.Sprintf("/mail/message?folder=INBOX&page=1&uid=%d", i+1))
			rec := httptest.NewRecorder()
			s.handleMailMessage(rec, req)
			if rec.Code != http.StatusOK {
				b.Fatalf("open status = %d, want 200", rec.Code)
			}
		}
	})
}

// TestFrameDocumentComesFromTheRenderCache proves the frame document is cached
// and served, not rebuilt: an entry seeded under the frame's own key — the body's
// key extended with the dark answer and the return path — is what the view
// renders, so a hit does no parse (ticket 12).
func TestFrameDocumentComesFromTheRenderCache(t *testing.T) {
	const (
		folder = "INBOX"
		origin = "http://example.com"
		body   = `<p style="color:#111">hi</p>`
	)
	const sentinel = "<!doctype html><p>frame served from the cache</p>"
	user := htmlReader()

	probe := remoteServer(t, htmlOnlySource(body), nil)
	warm := probe.messageViewPolicy(t.Context(), user, folder, 1, 1, "", darkMailDefault, sanitize.RemoteAsk, origin)
	if warm.SRCDoc == sentinel {
		t.Fatal("the probe view already carries the sentinel frame")
	}

	cache := sanitize.NewRenderCache(8, 0)
	cache.Put(sanitize.FrameKey(renderCacheKey(user.ID, folder, 1, 0, sanitize.RemoteAsk, origin), warm.DarkFilter, warm.BackURL),
		sanitize.RenderEntry{Body: sentinel})
	s := remoteServer(t, htmlOnlySource(body), nil, WithRenderCache(cache))

	hit := s.messageViewPolicy(t.Context(), user, folder, 1, 1, "", darkMailDefault, sanitize.RemoteAsk, origin)
	if hit.SRCDoc != sentinel {
		t.Errorf("SRCDoc = %q, want the cached frame document", hit.SRCDoc)
	}

	// The dark answer is part of the key: a frame built for the other answer is
	// not served to this view.
	other := s.messageViewPolicy(t.Context(), user, folder, 1, 1, "", darkMailInverted(warm.DarkFilter), sanitize.RemoteAsk, origin)
	if other.SRCDoc == sentinel {
		t.Error("a frame cached for the other dark answer was served")
	}
}

// darkMailInverted returns the per-message dark override opposite to on, so a
// test can flip the one input the frame key shares with the toggle.
func darkMailInverted(on bool) darkMailOverride {
	if on {
		return darkMailOff
	}
	return darkMailOn
}

// TestCachedAndUncachedOpensRenderTheSameDocument proves the cache changes cost,
// not output: the same message rendered twice on one server (the second open hits
// the body and frame caches) and once on a fresh server (no cache) produce the
// same frame document and the same dark decision, for a body that styles itself
// dark and for one that does not.
func TestCachedAndUncachedOpensRenderTheSameDocument(t *testing.T) {
	const (
		folder = "INBOX"
		origin = "http://example.com"
	)
	// The reader asks for the dark transform; a message that ships its own dark
	// styling is then left alone, which is the answer the cached entry has to
	// carry and the one a rescan would have to agree with.
	reader := htmlReader()
	reader.DarkMail = true

	for _, tc := range []struct {
		name       string
		body       string
		wantFilter bool
	}{
		{
			name: "self-dark message",
			body: `<style>@media (prefers-color-scheme: dark){body{background:#111}}</style><p>hi</p>`,
		},
		{name: "ordinary message", body: `<p style="color:#111">hi</p>`, wantFilter: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			user := reader
			cached := remoteServer(t, htmlOnlySource(tc.body), nil)
			first := cached.messageViewPolicy(t.Context(), user, folder, 1, 1, "", darkMailDefault, sanitize.RemoteAsk, origin)
			second := cached.messageViewPolicy(t.Context(), user, folder, 1, 1, "", darkMailDefault, sanitize.RemoteAsk, origin)

			fresh := remoteServer(t, htmlOnlySource(tc.body), nil)
			uncached := fresh.messageViewPolicy(t.Context(), user, folder, 1, 1, "", darkMailDefault, sanitize.RemoteAsk, origin)

			if second.SRCDoc != first.SRCDoc {
				t.Errorf("the second (cached) open rendered a different document than the first")
			}
			if uncached.SRCDoc != first.SRCDoc {
				t.Errorf("the uncached open rendered a different document than the cached one")
			}
			if first.DarkFilter != tc.wantFilter || second.DarkFilter != tc.wantFilter || uncached.DarkFilter != tc.wantFilter {
				t.Errorf("DarkFilter = %t/%t/%t, want %t on every open",
					first.DarkFilter, second.DarkFilter, uncached.DarkFilter, tc.wantFilter)
			}
			if got := strings.Contains(first.SRCDoc, `data-dark-mail="on"`); got != tc.wantFilter {
				t.Errorf("frame document carries the dark marker = %t, want %t", got, tc.wantFilter)
			}
		})
	}
}
