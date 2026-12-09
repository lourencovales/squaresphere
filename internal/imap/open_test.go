package imap_test

import (
	"bufio"
	"bytes"
	"crypto/tls"
	"errors"
	"fmt"
	"io"
	"net"
	"strconv"
	"strings"
	"sync"
	"testing"

	goimap "github.com/emersion/go-imap/v2"

	"git.assilvestrar.club/lourenco/squaresphere/internal/imap"
)

// fakeOpenServer is a minimal implicit-TLS IMAP server for the open path. It
// answers LOGIN, SELECT and UID FETCH, records every UID FETCH command line so a
// test can assert the requested sections, and replies with canned header and
// part bytes.
type fakeOpenServer struct {
	host string
	port int

	mu        sync.Mutex
	fetches   []string
	header    []byte
	sections  map[string][]byte
	structure string

	// absent makes every UID FETCH answer with a tagged OK and no untagged FETCH
	// line, which is what a server does for a UID it no longer holds: the open
	// path then collects zero buffers.
	absent bool
}

func newFakeOpenServer(t *testing.T) *fakeOpenServer {
	t.Helper()

	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	tlsLn := tls.NewListener(ln, selfSignedTLSConfig(t))
	f := &fakeOpenServer{sections: map[string][]byte{}}
	go func() {
		for {
			conn, err := tlsLn.Accept()
			if err != nil {
				return // listener closed at cleanup
			}
			go f.serve(conn)
		}
	}()
	t.Cleanup(func() { tlsLn.Close() })

	host, portStr, err := net.SplitHostPort(ln.Addr().String())
	if err != nil {
		t.Fatalf("split addr: %v", err)
	}
	port, err := strconv.Atoi(portStr)
	if err != nil {
		t.Fatalf("parse port: %v", err)
	}
	f.host, f.port = host, port
	return f
}

// config returns the Conn configuration pointing at the fake server.
func (f *fakeOpenServer) config() imap.Config {
	return imap.Config{
		Host:      f.host,
		Port:      f.port,
		TLSConfig: &tls.Config{InsecureSkipVerify: true},
	}
}

// recordedFetches returns a copy of the UID FETCH command lines seen so far.
func (f *fakeOpenServer) recordedFetches() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.fetches...)
}

func (f *fakeOpenServer) serve(conn net.Conn) {
	defer conn.Close()

	if _, err := io.WriteString(conn, "* OK [CAPABILITY IMAP4rev1] fake ready\r\n"); err != nil {
		return
	}
	br := bufio.NewReader(conn)
	for {
		line, err := br.ReadString('\n')
		if err != nil {
			return
		}
		line = strings.TrimSpace(line)
		tag, rest, _ := strings.Cut(line, " ")
		command, _, _ := strings.Cut(rest, " ")

		switch strings.ToUpper(command) {
		case "CAPABILITY":
			fmt.Fprintf(conn, "* CAPABILITY IMAP4rev1\r\n%s OK CAPABILITY completed\r\n", tag)
		case "LOGIN":
			fmt.Fprintf(conn, "%s OK LOGIN completed\r\n", tag)
		case "SELECT":
			fmt.Fprintf(conn, "* 0 EXISTS\r\n* OK [UIDVALIDITY 7] valid\r\n* OK [UIDNEXT 8] next\r\n%s OK [READ-WRITE] SELECT completed\r\n", tag)
		case "UID":
			f.serveFetch(conn, tag, line)
		case "NOOP":
			fmt.Fprintf(conn, "%s OK NOOP completed\r\n", tag)
		case "LOGOUT":
			fmt.Fprintf(conn, "* BYE Logging out\r\n%s OK LOGOUT completed\r\n", tag)
			return
		default:
			fmt.Fprintf(conn, "%s OK completed\r\n", tag)
		}
	}
}

// serveFetch answers a UID FETCH: a BODYSTRUCTURE-only command gets the canned
// structure, and a BODY.PEEK command gets the requested sections as literals.
func (f *fakeOpenServer) serveFetch(conn net.Conn, tag, line string) {
	f.mu.Lock()
	f.fetches = append(f.fetches, line)
	structure, header, absent := f.structure, f.header, f.absent
	sections := make(map[string][]byte, len(f.sections))
	for k, v := range f.sections {
		sections[k] = v
	}
	f.mu.Unlock()

	if absent {
		fmt.Fprintf(conn, "%s OK FETCH completed\r\n", tag)
		return
	}

	if strings.Contains(line, "BODYSTRUCTURE") && !strings.Contains(line, "BODY.PEEK") {
		fmt.Fprintf(conn, "* 1 FETCH (UID 7 FLAGS (\\Seen) BODYSTRUCTURE %s)\r\n%s OK FETCH completed\r\n", structure, tag)
		return
	}

	var b strings.Builder
	b.WriteString("* 1 FETCH (UID 7 FLAGS (\\Seen)")
	for _, label := range requestedSections(line) {
		if label == "HEADER" {
			fmt.Fprintf(&b, " BODY[HEADER] {%d}\r\n", len(header))
			b.Write(header)
			continue
		}
		data := sections[label]
		fmt.Fprintf(&b, " BODY[%s]<0> {%d}\r\n", label, len(data))
		b.Write(data)
	}
	b.WriteString(")\r\n")
	fmt.Fprintf(&b, "%s OK FETCH completed\r\n", tag)
	io.WriteString(conn, b.String())
}

// requestedSections extracts the BODY.PEEK section labels from a FETCH command,
// e.g. "... (UID FLAGS BODY.PEEK[HEADER] BODY.PEEK[1]<0.8>)" -> [HEADER 1].
func requestedSections(line string) []string {
	open := strings.IndexByte(line, '(')
	closeIdx := strings.LastIndexByte(line, ')')
	if open < 0 || closeIdx <= open {
		return nil
	}
	var labels []string
	for _, tok := range strings.Fields(line[open+1 : closeIdx]) {
		tok, ok := strings.CutPrefix(tok, "BODY.PEEK[")
		if !ok {
			continue
		}
		if end := strings.IndexByte(tok, ']'); end >= 0 {
			labels = append(labels, tok[:end])
		}
	}
	return labels
}

// openTestConn returns a selected connection against the fake server.
func openTestConn(t *testing.T, srv *fakeOpenServer) *imap.Conn {
	t.Helper()
	p, err := imap.NewPool(srv.config(), "alice", "s3cret", imap.PoolOptions{MaxConns: 1})
	if err != nil {
		t.Fatalf("NewPool: %v", err)
	}
	t.Cleanup(func() {
		if err := p.Close(); err != nil {
			t.Logf("pool close: %v", err)
		}
	})
	c, err := p.Acquire(t.Context())
	if err != nil {
		t.Fatalf("Acquire: %v", err)
	}
	t.Cleanup(c.Release)
	if _, err := c.Select(t.Context(), "INBOX"); err != nil {
		t.Fatalf("Select: %v", err)
	}
	return c
}

// plainPart is a text/plain BODYSTRUCTURE leaf with the given encoded size.
func plainPart(size uint32) *goimap.BodyStructureSinglePart {
	return &goimap.BodyStructureSinglePart{
		Type: "text", Subtype: "plain",
		Params: map[string]string{"charset": "utf-8"}, Encoding: "7bit", Size: size,
	}
}

// TestOpenMessageReportsAMissingUIDAsErrMessageNotFound proves the open path
// names the "the server does not hold this message" case with a sentinel a
// caller can compare, rather than only formatting the words into a fresh error.
// Without it the message view cannot tell a ghost envelope row from a broken
// connection, so every ghost surfaced as a hard failure forever.
func TestOpenMessageReportsAMissingUIDAsErrMessageNotFound(t *testing.T) {
	srv := newFakeOpenServer(t)
	srv.absent = true
	c := openTestConn(t, srv)

	_, err := c.OpenMessage(t.Context(), 7, imap.OpenOptions{BodyStructure: plainPart(10)})
	if !errors.Is(err, imap.ErrMessageNotFound) {
		t.Fatalf("OpenMessage on an absent uid = %v, want imap.ErrMessageNotFound", err)
	}
}

// TestOpenMessageFetchShape proves a caller-supplied body structure yields one
// UID FETCH asking for the header, the capped text part and the flags.
func TestOpenMessageFetchShape(t *testing.T) {
	srv := newFakeOpenServer(t)
	srv.header = []byte("From: Dev Fixture <fixture@webmail.test>\r\nSubject: Opened\r\n\r\n")
	srv.sections["1"] = []byte("hello body")
	c := openTestConn(t, srv)

	opened, err := c.OpenMessage(t.Context(), 7, imap.OpenOptions{BodyStructure: plainPart(10)})
	if err != nil {
		t.Fatalf("OpenMessage: %v", err)
	}

	fetches := srv.recordedFetches()
	if len(fetches) != 1 {
		t.Fatalf("UID FETCH commands = %d (%v), want exactly 1 with a supplied structure", len(fetches), fetches)
	}
	for _, want := range []string{"UID FETCH 7", "BODY.PEEK[HEADER]", "BODY.PEEK[1]<0.1048576>", "FLAGS"} {
		if !strings.Contains(fetches[0], want) {
			t.Errorf("fetch command %q missing %q", fetches[0], want)
		}
	}

	if opened.UID != 7 {
		t.Errorf("UID = %d, want 7", opened.UID)
	}
	if opened.Flags&imap.FlagSeen == 0 {
		t.Errorf("Flags = %d, want \\Seen reflected", opened.Flags)
	}
	if got := opened.Message.Header.Subject; got != "Opened" {
		t.Errorf("Subject = %q, want Opened", got)
	}
	if got := opened.Message.Plain; got != "hello body" {
		t.Errorf("Plain = %q, want the fetched body", got)
	}
}

// TestOpenMessagePrefetchesBodyStructure proves a caller with no structure pays
// one extra command: a BODYSTRUCTURE fetch before the data fetch.
func TestOpenMessagePrefetchesBodyStructure(t *testing.T) {
	srv := newFakeOpenServer(t)
	srv.structure = `("TEXT" "PLAIN" ("CHARSET" "utf-8") NIL NIL "7BIT" 10 1)`
	srv.header = []byte("Subject: Prefetched\r\n\r\n")
	srv.sections["1"] = []byte("body via prefetch")
	c := openTestConn(t, srv)

	opened, err := c.OpenMessage(t.Context(), 7, imap.OpenOptions{})
	if err != nil {
		t.Fatalf("OpenMessage: %v", err)
	}

	fetches := srv.recordedFetches()
	if len(fetches) != 2 {
		t.Fatalf("UID FETCH commands = %d (%v), want 2", len(fetches), fetches)
	}
	if !strings.Contains(fetches[0], "BODYSTRUCTURE") || strings.Contains(fetches[0], "BODY.PEEK") {
		t.Errorf("first fetch = %q, want a BODYSTRUCTURE-only prefetch", fetches[0])
	}
	if !strings.Contains(fetches[1], "BODY.PEEK[HEADER]") || !strings.Contains(fetches[1], "BODY.PEEK[1]") {
		t.Errorf("second fetch = %q, want the header and text part", fetches[1])
	}
	if got := opened.Message.Plain; got != "body via prefetch" {
		t.Errorf("Plain = %q, want the fetched body", got)
	}
}

// TestOpenMessageTruncatesLargePart proves a part larger than the cap is
// fetched capped and reported truncated.
func TestOpenMessageTruncatesLargePart(t *testing.T) {
	srv := newFakeOpenServer(t)
	srv.header = []byte("Subject: huge\r\n\r\n")
	srv.sections["1"] = bytes.Repeat([]byte("x"), 8)
	c := openTestConn(t, srv)

	opened, err := c.OpenMessage(t.Context(), 7, imap.OpenOptions{
		BodyStructure: plainPart(5000),
		MaxPartBytes:  8,
	})
	if err != nil {
		t.Fatalf("OpenMessage: %v", err)
	}

	if !opened.Message.Truncated || !opened.Message.PlainTruncated {
		t.Errorf("Truncated = %v / PlainTruncated = %v, want both true", opened.Message.Truncated, opened.Message.PlainTruncated)
	}
	if got := len(opened.Message.Plain); got != 8 {
		t.Errorf("len(Plain) = %d, want the 8-byte cap", got)
	}
	fetch := srv.recordedFetches()[0]
	if !strings.Contains(fetch, "BODY.PEEK[1]<0.8>") {
		t.Errorf("fetch command %q, want the partial cap baked into the section", fetch)
	}
}

// TestOpenMessageMultipartAlternativeFetchesBoth proves a multipart/alternative
// message has both text parts fetched in the one data command, so the model
// carries plain and raw HTML.
func TestOpenMessageMultipartAlternativeFetchesBoth(t *testing.T) {
	srv := newFakeOpenServer(t)
	srv.header = []byte("Subject: alternative\r\n\r\n")
	srv.sections["1"] = []byte("plain body")
	srv.sections["2"] = []byte("<b>html body</b>")
	c := openTestConn(t, srv)

	bs := &goimap.BodyStructureMultiPart{Subtype: "alternative", Children: []goimap.BodyStructure{
		plainPart(10),
		&goimap.BodyStructureSinglePart{Type: "text", Subtype: "html", Params: map[string]string{"charset": "utf-8"}, Encoding: "7bit", Size: 19},
	}}
	opened, err := c.OpenMessage(t.Context(), 7, imap.OpenOptions{BodyStructure: bs})
	if err != nil {
		t.Fatalf("OpenMessage: %v", err)
	}

	fetches := srv.recordedFetches()
	if len(fetches) != 1 {
		t.Fatalf("UID FETCH commands = %d, want 1", len(fetches))
	}
	for _, want := range []string{"BODY.PEEK[1]<", "BODY.PEEK[2]<"} {
		if !strings.Contains(fetches[0], want) {
			t.Errorf("fetch command %q missing %q", fetches[0], want)
		}
	}
	if got := opened.Message.Plain; got != "plain body" {
		t.Errorf("Plain = %q, want the text/plain part", got)
	}
	if got := opened.Message.HTML; got != "<b>html body</b>" {
		t.Errorf("HTML = %q, want the raw text/html part", got)
	}
}

// TestOpenMessageAttachmentMetadata proves attachments and inline cid
// references come from BODYSTRUCTURE without fetching the attachment bytes.
func TestOpenMessageAttachmentMetadata(t *testing.T) {
	srv := newFakeOpenServer(t)
	srv.header = []byte("Subject: with image\r\n\r\n")
	srv.sections["1"] = []byte("see inline image")
	c := openTestConn(t, srv)

	bs := &goimap.BodyStructureMultiPart{Subtype: "mixed", Children: []goimap.BodyStructure{
		plainPart(17),
		&goimap.BodyStructureSinglePart{
			Type: "image", Subtype: "png",
			Params:   map[string]string{"name": "pixel.png"},
			ID:       "<pixel-1>",
			Encoding: "base64", Size: 68,
			Extended: &goimap.BodyStructureSinglePartExt{
				Disposition: &goimap.BodyStructureDisposition{Value: "inline", Params: map[string]string{"filename": "pixel.png"}},
			},
		},
	}}
	opened, err := c.OpenMessage(t.Context(), 7, imap.OpenOptions{BodyStructure: bs})
	if err != nil {
		t.Fatalf("OpenMessage: %v", err)
	}

	fetches := srv.recordedFetches()
	if strings.Contains(fetches[0], "BODY.PEEK[2]") {
		t.Errorf("fetch command %q must not fetch the image part", fetches[0])
	}

	atts := opened.Message.Attachments
	if len(atts) != 1 {
		t.Fatalf("Attachments = %d, want 1 image", len(atts))
	}
	if atts[0].ContentType != "image/png" || atts[0].Filename != "pixel.png" || atts[0].ContentID != "pixel-1" {
		t.Errorf("attachment = %+v, want the image metadata", atts[0])
	}
	if !atts[0].Inline {
		t.Error("attachment Inline = false, want true for an inline image")
	}
	if got := opened.Message.InlineCID["pixel-1"]; got != "2" {
		t.Errorf("InlineCID[pixel-1] = %q, want section 2", got)
	}
}
