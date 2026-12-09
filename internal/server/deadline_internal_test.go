package server

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"sync"
	"testing"
	"testing/fstest"
	"time"

	"git.assilvestrar.club/lourenco/squaresphere"
	"git.assilvestrar.club/lourenco/squaresphere/internal/web"
)

// These tests cover the per-path write deadlines that make a fixed
// http.Server.WriteTimeout safe. net/http counts that timeout absolutely from
// the end of the request headers, so before the handlers armed their own
// deadlines there was no value that served both a 25 s long poll and a 25 MiB
// download over a slow link: the poll needed a long number, the download
// needed none at all. Each long-lived path now states its own policy and the
// listener keeps a backstop for everything else.

// stalledReaderBytes is more than loopback's socket buffers can absorb, so a
// client that stops reading really does block the server's write instead of
// being served out of the kernel's buffers.
const stalledReaderBytes = 24 << 20

// shortPartBudget is the chunk budget the attachment tests arm. It is short
// enough that a stalled reader is released in a blink and long enough that a
// loopback write never meets it, so what they assert is the release, not the
// clock.
const shortPartBudget = 200 * time.Millisecond

// writeErrorWriter remembers the first write error a response produced, so a
// test can assert why a response was aborted and not only that it ended.
type writeErrorWriter struct {
	http.ResponseWriter

	mu  sync.Mutex
	err error
}

func (w *writeErrorWriter) Write(p []byte) (int, error) {
	n, err := w.ResponseWriter.Write(p)
	if err != nil {
		w.mu.Lock()
		if w.err == nil {
			w.err = err
		}
		w.mu.Unlock()
	}
	return n, err
}

// Unwrap keeps the deadline settable through this wrapper.
func (w *writeErrorWriter) Unwrap() http.ResponseWriter { return w.ResponseWriter }

func (w *writeErrorWriter) firstError() error {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.err
}

// deadlineRecorder records every write deadline a response armed, so a test can
// assert a handler's timing policy without a real connection.
type deadlineRecorder struct {
	*httptest.ResponseRecorder
	deadlines []time.Time
}

func (d *deadlineRecorder) SetWriteDeadline(deadline time.Time) error {
	d.deadlines = append(d.deadlines, deadline)
	return nil
}

// attachmentServer serves one attachment through the real handler on a real
// connection, with the authenticated user injected as requireAuth leaves it, and
// reports the first write error and when the handler returned. onResponse, when
// not nil, sees the response's writer so a test can wrap it.
func attachmentServer(t *testing.T, parts PartSource) (url string, writeError func() error, handled <-chan struct{}) {
	t.Helper()
	s := remoteServer(t, &fakeMessageSource{}, parts)
	// Arm a short chunk budget: the release path is what these tests prove, and
	// the production ten seconds buys nothing they assert.
	s.partBudget = shortPartBudget
	errored := make(chan error, 1)
	done := make(chan struct{})
	rec := &writeErrorWriter{}
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		rec.ResponseWriter = w
		defer func() {
			errored <- rec.firstError()
			close(done)
		}()
		ctx := context.WithValue(r.Context(), authUserKey{}, remoteUser(""))
		s.handleMailAttachment(rec, r.WithContext(ctx))
	}))
	t.Cleanup(ts.Close)
	return ts.URL + "/mail/message/attachment?folder=INBOX&uid=7&section=2", func() error { return <-errored }, done
}

// TestPartStreamReleasesAClientThatStopsReading is the first half of the fix: a
// client that reads a little and then stops must not be able to pin the handler
// (and, in production, the pooled IMAP connection the download borrows) for as
// long as it keeps the socket open. It asserts on observables, not on a clock:
// the handler returns, and it returns because its write failed with a deadline,
// not because the transfer completed.
func TestPartStreamReleasesAClientThatStopsReading(t *testing.T) {
	body := make([]byte, stalledReaderBytes)
	for i := range body {
		body[i] = byte(i)
	}
	target, writeError, handled := attachmentServer(t, &fakePartSource{data: &PartData{
		ContentType: "application/octet-stream",
		Filename:    "big.bin",
		Bytes:       body,
	}})

	conn, err := net.Dial("tcp", strings.TrimPrefix(target[:strings.Index(target, "/mail")], "http://"))
	if err != nil {
		t.Fatalf("dial: %v", err)
	}
	defer conn.Close()
	if _, err := fmt.Fprintf(conn, "GET %s HTTP/1.1\r\nHost: webmail.test\r\n\r\n",
		target[strings.Index(target, "/mail"):]); err != nil {
		t.Fatalf("send request: %v", err)
	}
	// Read a little — enough for the status line and the start of the body —
	// and then never read again.
	if _, err := io.ReadFull(conn, make([]byte, 512)); err != nil {
		t.Fatalf("read the first bytes of the response: %v", err)
	}

	stopped := time.Now()
	select {
	case <-handled:
	case <-time.After(2 * time.Minute):
		t.Fatal("the handler never returned: a client that stopped reading pinned the goroutine and " +
			"its connection, which is the class the per-chunk write deadline closes")
	}
	released := time.Since(stopped)

	if err := writeError(); err == nil {
		t.Fatal("the handler finished the part with no write error: it either delivered the whole " +
			"body to a client that stopped reading, or gave up without a deadline")
	} else if !errors.Is(err, os.ErrDeadlineExceeded) {
		t.Errorf("write error = %v, want os.ErrDeadlineExceeded: the per-chunk deadline, not a "+
			"closed connection, is what must release a stalled reader", err)
	}
	if released > shortPartBudget+30*time.Second {
		t.Errorf("the stalled reader was released after %v, want about one chunk budget (%v)",
			released, shortPartBudget)
	}

	// The response was aborted, not completed: the client cannot have the body.
	_ = conn.SetReadDeadline(time.Now().Add(10 * time.Second))
	drained, _ := io.Copy(io.Discard, conn)
	if total := int64(512) + drained; total >= int64(len(body)) {
		t.Errorf("the client received %d of %d bytes: the connection was not aborted", total, len(body))
	}
}

// TestPartWriteBudgetDefaultsToTheProductionValue pins the fallback: a server
// built without an override arms the ten-second budget, so the short one the
// attachment tests use can never leak into a real deployment.
func TestPartWriteBudgetDefaultsToTheProductionValue(t *testing.T) {
	t.Parallel()

	if got := (&Server{}).partWriteBudget(); got != partWriteChunkBudget {
		t.Errorf("an unset partBudget arms %v, want the production %v", got, partWriteChunkBudget)
	}
	if got := (&Server{partBudget: shortPartBudget}).partWriteBudget(); got != shortPartBudget {
		t.Errorf("partBudget = %v arms %v, want the override", shortPartBudget, got)
	}
}

// TestPartStreamRefreshesTheWriteDeadlinePerChunk proves the deadline is a
// progress budget, not a clock started with the response: a body of several
// chunks arms a later deadline before each write, so the only thing that can
// exceed the budget is a chunk that stops moving.
func TestPartStreamRefreshesTheWriteDeadlinePerChunk(t *testing.T) {
	body := bytes.Repeat([]byte("x"), 3*partWriteChunk)
	rec := &deadlineRecorder{ResponseRecorder: httptest.NewRecorder()}

	if err := writePartBody(rec, body, partWriteChunkBudget); err != nil {
		t.Fatalf("writePartBody: %v", err)
	}
	if rec.Body.Len() != len(body) {
		t.Errorf("wrote %d bytes, want %d", rec.Body.Len(), len(body))
	}
	if len(rec.deadlines) != 3 {
		t.Fatalf("write deadlines armed = %d, want one per chunk (3)", len(rec.deadlines))
	}
	for i := 1; i < len(rec.deadlines); i++ {
		if !rec.deadlines[i].After(rec.deadlines[i-1]) {
			t.Errorf("deadline %d (%v) is not later than the one before it (%v): an unrefreshed "+
				"deadline is exactly what kills a large download over a slow link",
				i, rec.deadlines[i], rec.deadlines[i-1])
		}
	}
}

// TestAttachmentStreamsALargePartToASlowReader is the end-to-end check of the
// same policy: a 1 MiB attachment read at roughly 6 Mbit/s arrives whole, with
// no write error, under the per-chunk budget.
func TestAttachmentStreamsALargePartToASlowReader(t *testing.T) {
	body := bytes.Repeat([]byte("0123456789abcdef"), 64<<10)
	target, writeError, handled := attachmentServer(t, &fakePartSource{data: &PartData{
		ContentType: "application/octet-stream",
		Filename:    "slow.bin",
		Bytes:       body,
	}})

	resp, err := http.Get(target)
	if err != nil {
		t.Fatalf("GET attachment: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d, want 200", resp.StatusCode)
	}

	var got int
	buf := make([]byte, 16<<10)
	for {
		n, err := resp.Body.Read(buf)
		got += n
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			t.Fatalf("read %d of %d bytes before the response failed: %v", got, len(body), err)
		}
		// Roughly 6 Mbit/s: ten times slower than loopback serves it, so the
		// write really is paced by the reader rather than buffered away.
		time.Sleep(20 * time.Millisecond)
	}
	if got != len(body) {
		t.Errorf("received %d bytes, want %d", got, len(body))
	}
	<-handled
	if err := writeError(); err != nil {
		t.Errorf("write error = %v, want none: a slow-but-progressing reader must not be cut", err)
	}
}

// TestStreamSurvivesTheServerWriteTimeout is the second half of the fix and
// the reason the ticket exists: the SSE stream must run indefinitely now that
// the listener has an absolute WriteTimeout, because every write — heartbeat or
// event — re-arms its own deadline. The backstop here is deliberately shorter
// than the heartbeat, as a mistuned or later-lowered one would be, so only the
// handler's own per-write budget can keep the stream whole.
func TestStreamSurvivesTheServerWriteTimeout(t *testing.T) {
	const (
		heartbeat      = 1 * time.Second
		serverBackstop = 200 * time.Millisecond
	)

	ren, err := web.New(squaresphere.Templates())
	if err != nil {
		t.Fatalf("web.New: %v", err)
	}
	factory := liveBusFactory()
	mgr := NewWatcherManager(factory.new, WatcherManagerOptions{IdleTimeout: -1, Logger: discardLogger()})
	t.Cleanup(mgr.Close)
	s := New(discardLogger(), ren, nil,
		WithMessages(&fakeMessageStore{}),
		WithRealtime(mgr),
		// The existing test seam, so this measures the deadline relationship
		// without sleeping the production 15 s.
		withRealtimeHeartbeat(heartbeat),
	)

	hs := &http.Server{
		Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			ctx := context.WithValue(r.Context(), authUserKey{}, remoteUser(""))
			r.URL.RawQuery = url.Values{"folder": []string{"INBOX"}}.Encode()
			s.handleMailEvents(w, r.WithContext(ctx))
		}),
		WriteTimeout: serverBackstop,
	}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	serveErr := make(chan error, 1)
	go func() { serveErr <- hs.Serve(ln) }()
	t.Cleanup(func() {
		_ = hs.Close()
		<-serveErr
	})

	resp, err := http.Get("http://" + ln.Addr().String() + "/mail/events?folder=INBOX")
	if err != nil {
		t.Fatalf("the stream failed to open: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d, want 200", resp.StatusCode)
	}

	// The first heartbeat lands a full heartbeat after the backstop would have
	// cut the response; the second lands two such periods in. Both must arrive
	// intact: a write that survived the backstop twice is the per-write re-arm
	// working, not luck.
	r := bufio.NewReader(resp.Body)
	for n := 1; n <= 2; n++ {
		frame := awaitFrame(t, r, func(block string) bool {
			return strings.Contains(block, ": keepalive")
		}, fmt.Sprintf("heartbeat #%d never arrived: the server-level WriteTimeout cut the stream, which is the regression this test exists for", n))
		if strings.Contains(frame, "event: ") {
			t.Fatalf("heartbeat #%d frame carried an unexpected event:\n%s", n, frame)
		}
	}
}

// TestStaticResponseTakesOneAbsoluteWriteDeadline pins /static/'s policy: one
// deadline for the whole response, since every embedded asset is small enough
// that no per-chunk budget is needed.
func TestStaticResponseTakesOneAbsoluteWriteDeadline(t *testing.T) {
	ren, err := web.New(squaresphere.Templates())
	if err != nil {
		t.Fatalf("web.New: %v", err)
	}
	static := fstest.MapFS{"app.css": &fstest.MapFile{Data: []byte("body{color:red}")}}
	s := New(discardLogger(), ren, static)

	rec := &deadlineRecorder{ResponseRecorder: httptest.NewRecorder()}
	s.Handler().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/static/app.css", nil))

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	if !strings.Contains(rec.Body.String(), "body{color:red}") {
		t.Errorf("body = %q, want the asset", rec.Body.String())
	}
	if len(rec.deadlines) != 1 {
		t.Fatalf("write deadlines armed = %d, want exactly 1", len(rec.deadlines))
	}
	if span := time.Until(rec.deadlines[0]); span <= 0 || span > staticWriteDeadline {
		t.Errorf("deadline is %v away, want a positive span of at most %v", span, staticWriteDeadline)
	}
}
