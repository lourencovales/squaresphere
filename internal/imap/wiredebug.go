package imap

import (
	"io"
	"log/slog"
	"strings"
	"sync"
)

// The wire debug writer: the redacting, line-oriented sink behind the IMAP
// client's DebugWriter hook, wired when the process log level is debug so an
// operator can capture the raw IMAP exchange — the 2026-12-09 desync incident
// was diagnosed to the doorstep of "which exact bytes" and stopped there,
// because nothing recorded the wire.
//
// Lines are logged at debug level as they complete. Credentials are redacted:
// any command line whose second word is LOGIN or AUTHENTICATE keeps its tag
// and command and loses its arguments. Capability lines that merely advertise
// AUTH= mechanisms are untouched — the match is on the command position, not
// the substring, or every CAPABILITY response would blank itself.

// NewWireDebugWriter returns a writer that logs each completed IMAP line it
// receives as one debug record. It is safe for concurrent use: the client's
// reader and writer goroutines both tee into it.
func NewWireDebugWriter() io.Writer { return &wireDebugWriter{} }

type wireDebugWriter struct {
	mu  sync.Mutex
	buf []byte // a partial trailing line, waiting for its terminator
}

func (w *wireDebugWriter) Write(p []byte) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.buf = append(w.buf, p...)
	for {
		i := strings.IndexByte(string(w.buf), '\n')
		if i < 0 {
			break
		}
		line := strings.TrimSuffix(string(w.buf[:i]), "\r")
		w.buf = w.buf[i+1:]
		slog.Debug("imap wire", "line", redactWireLine(line))
	}
	// A pathological peer that never terminates a line cannot grow the buffer
	// without bound: the last incomplete chunk is capped at one line's worth of
	// bytes, the most the next terminator could need.
	if len(w.buf) > maxWireLine {
		w.buf = w.buf[len(w.buf)-maxWireLine:]
	}
	return len(p), nil
}

// maxWireLine bounds the partial-line buffer: IMAP lines run to kilobytes with
// literals, and a literal's raw bytes flow through this writer too, so the cap
// is generous but finite.
const maxWireLine = 8192

// redactWireLine replaces the arguments of a LOGIN or AUTHENTICATE command
// with a placeholder. The match is positional — the line's second word — so
// an untagged CAPABILITY advertising AUTH=PLAIN is left alone.
func redactWireLine(line string) string {
	fields := strings.Fields(line)
	if len(fields) >= 2 {
		switch strings.ToUpper(fields[1]) {
		case "LOGIN", "AUTHENTICATE":
			return fields[0] + " " + fields[1] + " <redacted>"
		}
	}
	return line
}
