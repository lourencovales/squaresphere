package mailparse

import (
	"bytes"
	"io"
	"mime"
	"strings"
	"unicode/utf8"

	"github.com/emersion/go-message/charset"
)

// wordDecoder decodes RFC 2047 encoded words in headers. Its CharsetReader is
// the fallback chain below rather than go-message's error-returning reader, so
// an unknown declared charset degrades instead of failing the whole header.
var wordDecoder = &mime.WordDecoder{CharsetReader: chainCharsetReader}

// decodeCharset converts b to UTF-8 with the reader's fallback chain: the
// declared charset first, then the bytes unchanged when they are already valid
// UTF-8, then windows-1252 for whatever remains. It is total — unknown charsets
// and undecodable bytes degrade to windows-1252 instead of an error.
func decodeCharset(b []byte, declared string) string {
	// A declared charset that decodes successfully wins over the UTF-8-validity fallback (declared-first chain, per spec): mojibake of an already-valid UTF-8 body is by design.
	if decl := strings.TrimSpace(declared); decl != "" && !byteCompatibleCharset(decl) {
		if s, ok := charsetToUTF8(b, decl); ok {
			return s
		}
	}
	return repairUTF8(string(b))
}

// charsetToUTF8 decodes b with one named charset, reporting false when the
// charset is unknown or its output is not valid UTF-8 (a lie the fallback chain
// exists to catch).
func charsetToUTF8(b []byte, name string) (string, bool) {
	r, err := charset.Reader(name, bytes.NewReader(b))
	if err != nil {
		return "", false
	}
	out, err := io.ReadAll(r)
	if err != nil || !utf8.Valid(out) {
		return "", false
	}
	return string(out), true
}

// byteCompatibleCharset reports whether a declared charset is a subset of
// UTF-8, so its bytes should be validated as UTF-8 rather than converted. The
// RFC 5322 default is us-ascii, which never carries a high byte: treating it as
// byte-compatible lets the chain fall through to windows-1252 for the 8-bit
// bodies senders leave undeclared.
func byteCompatibleCharset(name string) bool {
	switch strings.ToLower(name) {
	case "", "utf-8", "utf8", "us-ascii", "ascii":
		return true
	default:
		return false
	}
}

// chainCharsetReader adapts the fallback chain to the signature mime.WordDecoder
// and go-message expect. It never returns an error, so a header is never lost to
// an unknown charset.
func chainCharsetReader(name string, input io.Reader) (io.Reader, error) {
	data, err := io.ReadAll(input)
	if err != nil {
		return strings.NewReader(""), nil
	}
	return strings.NewReader(decodeCharset(data, name)), nil
}

// repairUTF8 returns s as valid UTF-8. Bytes that are not part of a valid
// UTF-8 sequence are decoded individually through windows-1252, while valid
// sequences are preserved. Running the check per byte rather than over the
// whole string keeps a body that mixes correctly-encoded text with stray
// single-byte characters intact instead of mangling the good part.
func repairUTF8(s string) string {
	if utf8.ValidString(s) {
		return s
	}
	var b strings.Builder
	b.Grow(len(s))
	for i := 0; i < len(s); {
		r, size := utf8.DecodeRuneInString(s[i:])
		if r == utf8.RuneError && size <= 1 {
			b.WriteRune(windows1252Rune(s[i]))
			i++
			continue
		}
		b.WriteString(s[i : i+size])
		i += size
	}
	return b.String()
}

// windows1252Rune maps one windows-1252 byte to its Unicode code point. Bytes
// outside the 0x80-0x9F control block match Latin-1; the undefined code points
// of that block fall back to the replacement character.
func windows1252Rune(c byte) rune {
	if c < 0x80 || c >= 0xA0 {
		return rune(c)
	}
	if r, ok := windows1252Extra[c]; ok {
		return r
	}
	return utf8.RuneError
}

// windows1252Extra is the windows-1252 mapping for the 0x80-0x9F block that
// differs from Latin-1 (the five undefined code points are absent).
var windows1252Extra = map[byte]rune{
	0x80: 0x20AC, 0x82: 0x201A, 0x83: 0x0192, 0x84: 0x201E, 0x85: 0x2026,
	0x86: 0x2020, 0x87: 0x2021, 0x88: 0x02C6, 0x89: 0x2030, 0x8A: 0x0160,
	0x8B: 0x2039, 0x8C: 0x0152, 0x8E: 0x017D, 0x91: 0x2018, 0x92: 0x2019,
	0x93: 0x201C, 0x94: 0x201D, 0x95: 0x2022, 0x96: 0x2013, 0x97: 0x2014,
	0x98: 0x02DC, 0x99: 0x2122, 0x9A: 0x0161, 0x9B: 0x203A, 0x9C: 0x0153,
	0x9E: 0x017E, 0x9F: 0x0178,
}
