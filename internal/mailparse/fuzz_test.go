package mailparse_test

import (
	"bytes"
	"strings"
	"testing"

	"git.assilvestrar.club/lourenco/squaresphere/internal/mailparse"
)

// The fuzz targets below lock in the header-injection guard: no CR or LF may
// survive out of a decoded header value, and parsing arbitrary bytes must never
// panic. Run them under the fuzzer for a bounded time with:
//
//	go test ./internal/mailparse -run '^$' -fuzz FuzzParseHeaderValueNoLeak -fuzztime 60s
//	go test ./internal/mailparse -run '^$' -fuzz FuzzParseMessageNoPanic -fuzztime 60s
//
// A plain `go test ./...` runs only the seed corpus registered below (and the
// explicit seed tests), so the suite stays fast and deterministic; the fuzzer
// itself only runs under -fuzz.

// headerValueSeeds are the starting values for the header-value fuzz target.
// They cover encoded words that decode to a line break, malformed words, raw
// CR/LF, folding, raw 8-bit bytes and the empty value. TestHeaderValueSeedsNoLeak
// reuses the exact same list.
var headerValueSeeds = []string{
	"",
	"plain value",
	"=?utf-8?B?YQ0KYg==?=", // decodes to "a\r\nb"
	"=?utf-8?Q?caf=C3=A9?=",
	"=?ISO-8859-1?Q?Andr=E9?=",
	"=?utf-8?B?%%%?=",
	"=?utf-8?B?YQ0KYg==?= =?utf-8?B?Yw0KZA==?=",
	"=?utf-8?Q?one?=\r\n =?utf-8?Q?two?=",
	"raw\r\nbreak",
	"raw\nbreak",
	"caf\xe9",
	"=?utf-8?B?WGluamVjdA0KDQpCb2R5?=", // decodes to "Xinject\r\n\r\nBody"
	strings.Repeat("a", 512),
}

// FuzzParseHeaderValueNoLeak feeds arbitrary bytes as a header value and proves
// the decoded model never carries a CR/LF out of it. Parse is allowed to reject
// a value that makes the whole message malformed; it is never allowed to leak a
// line break once it returns a model.
func FuzzParseHeaderValueNoLeak(f *testing.F) {
	for _, seed := range headerValueSeeds {
		f.Add(seed)
	}
	f.Fuzz(func(t *testing.T, value string) {
		checkHeaderValueNoLeak(t, value)
	})
}

// TestHeaderValueSeedsNoLeak runs the header-value fuzz seeds as ordinary
// assertions, so the guard is verified under a plain `go test` even when the
// fuzzer is not invoked.
func TestHeaderValueSeedsNoLeak(t *testing.T) {
	for _, seed := range headerValueSeeds {
		checkHeaderValueNoLeak(t, seed)
	}
}

// FuzzParseMessageNoPanic feeds arbitrary bytes as a whole raw message and
// proves parsing never panics and never emits a header-derived value with a CR
// or LF. A malformed header block is an acceptable clean error.
func FuzzParseMessageNoPanic(f *testing.F) {
	f.Add([]byte(""))
	f.Add([]byte("Subject: plain\r\n\r\nbody\r\n"))
	f.Add([]byte("Subject: =?utf-8?B?YQ0KYg==?=\r\nContent-Type: text/plain; charset=utf-8\r\n\r\nbody\r\n"))
	f.Add([]byte("Content-Type: multipart/mixed\r\n\r\nno boundary\r\n"))
	f.Add([]byte("From: a@b\r\nContent-Type: text/plain; charset=utf-8\r\nContent-Transfer-Encoding: base64\r\n\r\nQmFzZTY0\r\n"))
	f.Fuzz(func(t *testing.T, raw []byte) {
		checkMessageNoPanicNoLeak(t, raw)
	})
}

// TestMessageSeedsNoPanic runs the whole-message fuzz seeds as ordinary
// assertions under a plain `go test`.
func TestMessageSeedsNoPanic(t *testing.T) {
	seeds := [][]byte{
		[]byte(""),
		[]byte("Subject: plain\r\n\r\nbody\r\n"),
		[]byte("Subject: =?utf-8?B?YQ0KYg==?=\r\nContent-Type: text/plain; charset=utf-8\r\n\r\nbody\r\n"),
		[]byte("Content-Type: multipart/mixed\r\n\r\nno boundary\r\n"),
	}
	for _, seed := range seeds {
		checkMessageNoPanicNoLeak(t, seed)
	}
}

// checkHeaderValueNoLeak parses one raw header value and, when the resulting
// message is readable, asserts no header value carries a line break.
func checkHeaderValueNoLeak(t *testing.T, value string) {
	t.Helper()
	raw := "Subject: " + value +
		"\r\nFrom: Dev <dev@webmail.test>" +
		"\r\nContent-Type: text/plain; charset=utf-8" +
		"\r\n\r\nbody\r\n"
	m, err := mailparse.Parse(strings.NewReader(raw), mailparse.Options{})
	if err != nil {
		return
	}
	assertNoHeaderLineBreak(t, m)
}

// checkMessageNoPanicNoLeak parses arbitrary bytes. A panic fails the test via
// the fuzzer/runtime; a clean error is acceptable; a returned model must not
// leak a line break from any header value.
func checkMessageNoPanicNoLeak(t *testing.T, raw []byte) {
	t.Helper()
	m, err := mailparse.Parse(bytes.NewReader(raw), mailparse.Options{})
	if err != nil {
		return
	}
	assertNoHeaderLineBreak(t, m)
}
