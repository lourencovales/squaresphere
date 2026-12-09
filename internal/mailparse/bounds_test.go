package mailparse_test

import (
	"bytes"
	"encoding/base64"
	"strings"
	"testing"

	"git.assilvestrar.club/lourenco/squaresphere/internal/mailparse"
)

// TestParseBombPartIsCappedAndPartErrorsCollected proves the two T7 bounds that
// a single message can exercise at once: a part whose transfer encoding would
// expand far past the cap is read only up to MaxPartBytes (so a "bomb" costs
// the cap, not the whole part), and a malformed sibling part is reported as a
// collected per-part error while the rest of the message still parses. It
// complements TestParseTruncatesLargeBody (the plain-body cap),
// TestParseDeepMultipartNestingBounded (the nesting bound) and
// TestParseMissingBoundaryNotFatal (a boundary failure collected per part).
func TestParseBombPartIsCappedAndPartErrorsCollected(t *testing.T) {
	const cap = 4096
	// A text/plain part whose base64 decodes to 64 KiB: without the per-part cap
	// the parser would hold the whole decoded part. With it, the encoded read is
	// truncated first, so the decoded body stays under the cap.
	bomb := base64.StdEncoding.EncodeToString(bytes.Repeat([]byte("A"), 64<<10))
	raw := message([]string{
		"Subject: bomb",
		"MIME-Version: 1.0",
		"Content-Type: multipart/mixed; boundary=\"bomb\"",
	}, "--bomb\r\n"+
		part([]string{"Content-Type: text/plain; charset=utf-8", "Content-Transfer-Encoding: base64"}, bomb+"\r\n")+
		"--bomb\r\n"+
		// A malformed sibling: the "!" is outside the base64 alphabet, so the
		// decoder reports it per part and recovers the rest.
		part([]string{"Content-Type: text/html; charset=utf-8", "Content-Transfer-Encoding: base64"}, "QUJD!REVG\r\n")+
		"--bomb--\r\n")

	m, err := mailparse.Parse(strings.NewReader(raw), mailparse.Options{MaxPartBytes: cap})
	if err != nil {
		t.Fatalf("Parse returned a fatal error: %v", err)
	}
	if len(m.Plain) > cap {
		t.Errorf("len(Plain) = %d, want at most the per-part cap %d", len(m.Plain), cap)
	}
	if !m.PlainTruncated || !m.Truncated {
		t.Errorf("Truncated = %v / PlainTruncated = %v, want both true", m.Truncated, m.PlainTruncated)
	}
	if m.HTML == "" {
		t.Error("HTML = empty, want the malformed sibling's recovered bytes (the message must still parse)")
	}
	if len(m.Errors) == 0 {
		t.Fatal("Errors = none, want the malformed part reported")
	}
	if joined := strings.Join(errStrings(m), "\n"); !strings.Contains(joined, "malformed base64") {
		t.Errorf("Errors = %v, want a malformed-base64 report", m.Errors)
	}
}
