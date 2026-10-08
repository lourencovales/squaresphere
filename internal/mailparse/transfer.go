package mailparse

import (
	"encoding/base64"
	"errors"
	"fmt"
	"strings"
)

// errMalformedBase64 reports base64 bytes that carried characters outside the
// alphabet. The decodable bytes are still returned; the error is advisory so a
// caller can surface it as a per-part warning.
var errMalformedBase64 = errors.New("malformed base64")

// DecodeContent undoes one part's Content-Transfer-Encoding, returning the
// decoded bytes. It is the exported entry point to the same lenient decoder the
// message walk uses, so a download and a rendered body agree on the bytes. The
// error is advisory: malformed base64 is filtered down to whatever decodes and
// an unknown encoding leaves the bytes untouched.
func DecodeContent(encoding string, raw []byte) ([]byte, error) {
	return decodeTransfer(encoding, raw)
}

// decodeTransfer undoes one part's Content-Transfer-Encoding. It is total:
// malformed base64 is filtered down to whatever decodes, quoted-printable never
// fails, and an unknown encoding leaves the bytes untouched. The returned error
// is advisory (a PartError payload) and never a reason to drop the part.
func decodeTransfer(encoding string, raw []byte) ([]byte, error) {
	switch strings.ToLower(strings.TrimSpace(encoding)) {
	case "base64":
		return decodeBase64(raw)
	case "quoted-printable":
		return decodeQuotedPrintable(raw), nil
	case "", "7bit", "8bit", "binary":
		return raw, nil
	default:
		return raw, fmt.Errorf("unsupported transfer encoding %q", encoding)
	}
}

// decodeBase64 decodes base64 leniently. Characters outside the base64 alphabet
// are dropped with an advisory report, padding is optional, and a lone trailing
// character is discarded instead of corrupting the rest — the enmime
// Base64Cleaner rule, so a single bad byte never blanks a part.
func decodeBase64(raw []byte) ([]byte, error) {
	filtered := make([]byte, 0, len(raw))
	malformed := false
	for _, c := range raw {
		switch {
		case c >= 'A' && c <= 'Z', c >= 'a' && c <= 'z', c >= '0' && c <= '9', c == '+', c == '/':
			filtered = append(filtered, c)
		case c == '=' || c == '\r' || c == '\n' || c == ' ' || c == '\t':
			// Padding and legal line wrapping are dropped silently.
		default:
			malformed = true
		}
	}
	if n := len(filtered) % 4; n == 1 {
		filtered = filtered[:len(filtered)-1]
	}
	buf := make([]byte, base64.RawStdEncoding.DecodedLen(len(filtered)))
	n, err := base64.RawStdEncoding.Decode(buf, filtered)
	out := buf[:n]
	switch {
	case err != nil:
		return out, errors.Join(errMalformedBase64, err)
	case malformed:
		return out, errMalformedBase64
	default:
		return out, nil
	}
}

// decodeQuotedPrintable decodes quoted-printable without any of the stdlib
// reader's failure modes: soft line breaks are removed (including a '=' padded
// with LWSP before CRLF or LF), a '=' that is not followed by two hex digits is
// literal text, a trailing '=' is literal, and an overlong line cannot overflow
// a buffer because the decoder scans the whole part in one pass.
func decodeQuotedPrintable(raw []byte) []byte {
	out := make([]byte, 0, len(raw))
	for i := 0; i < len(raw); {
		if raw[i] != '=' {
			out = append(out, raw[i])
			i++
			continue
		}
		// A soft line break is '=' [LWSP]* (CRLF | LF).
		j := i + 1
		for j < len(raw) && (raw[j] == ' ' || raw[j] == '\t') {
			j++
		}
		if softBreakEnd := lineBreakEnd(raw, j); softBreakEnd > 0 {
			i = softBreakEnd
			continue
		}
		if i+2 < len(raw) && isHexDigit(raw[i+1]) && isHexDigit(raw[i+2]) {
			out = append(out, unhexDigit(raw[i+1])<<4|unhexDigit(raw[i+2]))
			i += 3
			continue
		}
		out = append(out, '=')
		i++
	}
	return out
}

// lineBreakEnd reports the index just past the CRLF or LF at or after i in raw,
// or 0 when there is no line break there.
func lineBreakEnd(raw []byte, i int) int {
	if i >= len(raw) {
		return 0
	}
	switch {
	case raw[i] == '\n':
		return i + 1
	case raw[i] == '\r' && i+1 < len(raw) && raw[i+1] == '\n':
		return i + 2
	default:
		return 0
	}
}

// isHexDigit reports whether c is an uppercase or lowercase hexadecimal digit.
func isHexDigit(c byte) bool {
	return c >= '0' && c <= '9' || c >= 'a' && c <= 'f' || c >= 'A' && c <= 'F'
}

// unhexDigit maps one hexadecimal digit to its value; the caller has already
// checked it with isHexDigit.
func unhexDigit(c byte) byte {
	switch {
	case c >= '0' && c <= '9':
		return c - '0'
	case c >= 'a' && c <= 'f':
		return c - 'a' + 10
	default:
		return c - 'A' + 10
	}
}
