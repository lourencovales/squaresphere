package imap_test

import (
	"bufio"
	"fmt"
	"io"
	"net"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"

	"github.com/emersion/go-imap/v2"
	"github.com/emersion/go-imap/v2/imapclient"
)

// TestSearchValueWithCRLFOrNULIsSentAsLiteral pins the behaviour the injection
// audit verified against go-imap/v2 v2.0.0-beta.8 and recorded as needing a
// re-check on every bump: a value containing NUL, CR or LF must go out as a
// length-delimited IMAP literal, never as a quoted string. A search value takes
// the imapwire astring path (imapclient/search.go encodes TEXT via Encoder.String),
// which is the path whose literal fallback the audit examined. Quoting instead
// would put a raw CRLF on the command line and let a search value inject a
// second command.
func TestSearchValueWithCRLFOrNULIsSentAsLiteral(t *testing.T) {
	// Each value carries a byte that cannot appear in a quoted IMAP string. The
	// CRLF case also spells a complete command, so a quoting bug would emit a
	// second command line rather than merely a malformed argument.
	for _, tt := range []struct {
		name  string
		value string
	}{
		{"crlf", "Bad\r\nA1 DELETE \"INBOX\""},
		{"cr", "Bad\rName"},
		{"lf", "Bad\nName"},
		{"nul", "Bad\x00Name"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			addr, srv := startRawRecordingServer(t)
			c, err := imapclient.DialInsecure(addr, nil)
			if err != nil {
				t.Fatalf("DialInsecure: %v", err)
			}
			defer c.Close()

			criteria := &imap.SearchCriteria{Text: []string{tt.value}}
			if _, err := c.Search(criteria, nil).Wait(); err != nil {
				t.Fatalf("Search: %v", err)
			}

			wire := srv.wire()
			// The proof: the server framed the argument by the announced length
			// and read exactly N bytes, so the CRLF inside it is data, not a
			// command terminator. Assert on the payload the server consumed rather
			// than on the command line: a non-synchronising literal lets the
			// client write the payload after the command line, so the command line
			// can be on the wire while the payload has not been read yet.
			// Either marker proves length framing; `+` is the non-synchronising
			// form the client uses when the server advertises LITERAL+, and the
			// choice between them is not what this guards.
			n := len(tt.value)
			literals := srv.literals()
			if len(literals) != 1 {
				t.Fatalf("server framed %d length-delimited literals, want 1\ngot: %q", len(literals), wire)
			}
			if got := literals[0]; got != tt.value {
				t.Fatalf("literal payload = %q, want %q (a %d-byte literal)\ngot: %q", got, tt.value, n, wire)
			}
			// The literal followed the TEXT search key, so the length framing is
			// the one that carried the value, not some unrelated argument.
			framed := false
			for _, marker := range []string{fmt.Sprintf("{%d}", n), fmt.Sprintf("{%d+}", n)} {
				if strings.Contains(wire, "TEXT "+marker) {
					framed = true
					break
				}
			}
			if !framed {
				t.Fatalf("wire does not announce the search value as a %d-byte literal\ngot: %q", n, wire)
			}
			// And it was not also sent quoted, which is the shape that would let
			// the payload's CRLF start a new command line.
			if quoted := `"` + tt.value + `"`; strings.Contains(wire, quoted) {
				t.Errorf("wire carried the search value quoted: %q", wire)
			}
			if n := strings.Count(wire, tt.value); n != 1 {
				t.Errorf("payload appears %d times on the wire, want 1: %q", n, wire)
			}
		})
	}
}

// TestMailboxNameWithCRLFOrNULIsNeutralisedByUTF7 covers the other half of the
// injection surface: a mailbox name is encoded to modified UTF-7 before the
// astring encoder sees it (imapwire Encoder.Mailbox), so CR/LF/NUL leave as
// printable `&...-` text and are then legally quoted. That is a different guard
// from the literal fallback above, so a bump has to re-check both.
func TestMailboxNameWithCRLFOrNULIsNeutralisedByUTF7(t *testing.T) {
	addr, srv := startRawRecordingServer(t)
	c, err := imapclient.DialInsecure(addr, nil)
	if err != nil {
		t.Fatalf("DialInsecure: %v", err)
	}
	defer c.Close()

	if err := c.Create("Bad\r\nA1 DELETE \"INBOX\"", nil).Wait(); err != nil {
		t.Fatalf("Create: %v", err)
	}

	wire := srv.wire()
	// CR LF became the modified UTF-7 escape for those two code points, so the
	// name stayed inside one quoted token and no second command line appeared.
	if !strings.Contains(wire, "&AA0ACg-") {
		t.Errorf("wire does not show the modified UTF-7 encoding of CR LF: %q", wire)
	}
	// The whole CREATE must be a single CRLF-terminated line: the injected
	// `A1 DELETE "INBOX"` may survive as readable text, but only inside that
	// one line, never as a line of its own.
	if lines := strings.Split(strings.TrimSuffix(wire, "\r\n"), "\r\n"); len(lines) != 1 {
		t.Errorf("CREATE went out as %d command lines, want 1: %q", len(lines), wire)
	}
	if strings.Contains(wire, "\x00") {
		t.Errorf("wire carried a raw NUL: %q", wire)
	}
}

// rawRecordingServer is a plain-TCP IMAP server that records every byte it
// reads and completes each command with OK. It understands literal framing, so
// it consumes a `{N}` or `{N+}` block as N raw bytes instead of reading to the
// next CRLF — without that a literal carrying CRLF would desynchronise the
// recording, and a non-synchronising literal (whose payload the client may send
// in the same write as the command line) would be recorded as a command line.
type rawRecordingServer struct {
	mu   sync.Mutex
	buf  []byte
	lits []string
}

func (s *rawRecordingServer) record(p []byte) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.buf = append(s.buf, p...)
}

// recordLiteral records a literal payload the server took by length, so a test
// can assert on the payload itself without depending on where it happens to sit
// in the byte stream.
func (s *rawRecordingServer) recordLiteral(p []byte) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.lits = append(s.lits, string(p))
}

func (s *rawRecordingServer) wire() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return string(s.buf)
}

func (s *rawRecordingServer) literals() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Clone(s.lits)
}

func startRawRecordingServer(t *testing.T) (addr string, srv *rawRecordingServer) {
	t.Helper()

	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	t.Cleanup(func() { ln.Close() })

	srv = &rawRecordingServer{}
	go func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				return // listener closed at test cleanup
			}
			go srv.serve(conn)
		}
	}()
	return ln.Addr().String(), srv
}

func (s *rawRecordingServer) serve(conn net.Conn) {
	defer conn.Close()

	if _, err := conn.Write([]byte("* OK [CAPABILITY IMAP4rev1 LITERAL+ LITERAL-] fake ready\r\n")); err != nil {
		return
	}
	br := bufio.NewReader(conn)
	for {
		line, err := br.ReadString('\n')
		if err != nil {
			return
		}
		s.record([]byte(line))

		// `tag SEARCH TEXT {N}` is followed by N raw bytes that may themselves
		// hold CRLF, so take them by length before looking for the next command.
		// A synchronising literal makes the client wait for a continuation.
		if n, sync, ok := literalSize(line); ok {
			if sync {
				if _, err := conn.Write([]byte("+ Ready for literal data\r\n")); err != nil {
					return
				}
			}
			lit := make([]byte, n)
			if _, err := io.ReadFull(br, lit); err != nil {
				return
			}
			s.record(lit)
			s.recordLiteral(lit)
		}

		tag, rest, _ := strings.Cut(strings.TrimSpace(line), " ")
		command, _, _ := strings.Cut(rest, " ")
		var reply string
		switch strings.ToUpper(command) {
		case "CAPABILITY":
			reply = fmt.Sprintf("* CAPABILITY IMAP4rev1 LITERAL+ LITERAL-\r\n%s OK CAPABILITY completed\r\n", tag)
		case "SEARCH":
			reply = fmt.Sprintf("* SEARCH\r\n%s OK SEARCH completed\r\n", tag)
		case "LOGOUT":
			_, _ = fmt.Fprintf(conn, "* BYE Logging out\r\n%s OK LOGOUT completed\r\n", tag)
			return
		default:
			reply = fmt.Sprintf("%s OK completed\r\n", tag)
		}
		if _, err := conn.Write([]byte(reply)); err != nil {
			return
		}
	}
}

// literalSize reports N when the command line ends with a `{N}` or `{N+}`
// literal marker, and whether the literal is synchronising (plain `{N}`).
func literalSize(line string) (n int, sync bool, ok bool) {
	trimmed := strings.TrimSpace(line)
	// Strip the closing brace before the `+`: the `+` sits inside the braces,
	// so trimming it first would leave `{8` with nothing for the brace check.
	if !strings.HasSuffix(trimmed, "}") {
		return 0, false, false
	}
	trimmed = strings.TrimSuffix(trimmed, "}")
	nonSync := strings.HasSuffix(trimmed, "+")
	if nonSync {
		trimmed = strings.TrimSuffix(trimmed, "+")
	}
	open := strings.LastIndexByte(trimmed, '{')
	if open < 0 {
		return 0, false, false
	}
	n, err := strconv.Atoi(trimmed[open+1:])
	if err != nil {
		return 0, false, false
	}
	return n, !nonSync, true
}
