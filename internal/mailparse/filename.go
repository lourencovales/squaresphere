package mailparse

import (
	"cmp"
	"slices"
	"strconv"
	"strings"
)

// DecodeFilename returns a part's display filename from its BODYSTRUCTURE
// parameter maps, applying the same decode chain the full-message walk uses:
// an RFC 2231 extended value (filename*= / filename*0*=... continuations) wins,
// then the legacy filename / name parameter, and the result is RFC 2047
// decoded. Keys are expected to be lowercased, as both BODYSTRUCTURE and
// mime.ParseMediaType produce them. The disposition map is consulted first, so
// Content-Disposition's filename beats Content-Type's name. A part with neither
// returns "".
func DecodeFilename(disposition, contentType map[string]string) string {
	if name := decodeParam(disposition, "filename"); name != "" {
		return name
	}
	return decodeParam(contentType, "name")
}

// decodeParam reads one parameter, preferring its RFC 2231 extended form
// (name* continuations or a single name* value) over the legacy plain name.
func decodeParam(params map[string]string, name string) string {
	if len(params) == 0 {
		return ""
	}
	if assembled, ok := assembleContinuations(params, name); ok && assembled != "" {
		return decodeWords(assembled)
	}
	if raw, ok := params[name+"*"]; ok && raw != "" {
		return decodeWords(decode2231Value(raw))
	}
	if v := params[name]; v != "" {
		return decodeWords(v)
	}
	return ""
}

// filenameSegment is one numbered RFC 2231 continuation. encoded reports the
// trailing asterisk, which marks the segment's value as percent-encoded.
type filenameSegment struct {
	index   int
	encoded bool
	value   string
}

// assembleContinuations collects the name*0, name*1, ... segments, orders them
// by number, and concatenates them into one value. Only the first segment may
// carry the charset'language' prefix, and only when it is percent-encoded. It
// reports false when there are no continuation segments.
func assembleContinuations(params map[string]string, name string) (string, bool) {
	prefix := name + "*"
	var segs []filenameSegment
	for key, value := range params {
		rest, ok := strings.CutPrefix(key, prefix)
		if !ok || rest == "" {
			continue
		}
		encoded := strings.HasSuffix(rest, "*")
		n, err := strconv.Atoi(strings.TrimSuffix(rest, "*"))
		if err != nil || n < 0 {
			continue
		}
		segs = append(segs, filenameSegment{index: n, encoded: encoded, value: value})
	}
	if len(segs) == 0 {
		return "", false
	}
	slices.SortFunc(segs, func(a, b filenameSegment) int { return cmp.Compare(a.index, b.index) })

	charsetName := ""
	var decoded []byte
	for i, seg := range segs {
		value := seg.value
		if i == 0 && seg.encoded {
			charsetName, value = split2231Prefix(value)
		}
		if seg.encoded {
			decoded = append(decoded, percentDecode(value)...)
		} else {
			decoded = append(decoded, value...)
		}
	}
	return decodeCharset(decoded, charsetName), true
}

// decode2231Value decodes a single RFC 2231 extended value of the form
// charset'language'percent-encoded.
func decode2231Value(raw string) string {
	charsetName, value := split2231Prefix(raw)
	return decodeCharset(percentDecode(value), charsetName)
}

// split2231Prefix strips the charset'language' prefix from an RFC 2231 value.
// A value without the two separators is returned unchanged, so a malformed
// parameter degrades to the whole value rather than dropping it.
func split2231Prefix(raw string) (charsetName, value string) {
	first, rest, ok := strings.Cut(raw, "'")
	if !ok {
		return "", raw
	}
	_, value, ok = strings.Cut(rest, "'")
	if !ok {
		return "", raw
	}
	return first, value
}

// percentDecode decodes RFC 2231 percent escapes leniently: a '%' not followed
// by two hex digits is kept literally so a malformed value still yields usable
// bytes.
func percentDecode(s string) []byte {
	if !strings.ContainsRune(s, '%') {
		return []byte(s)
	}
	out := make([]byte, 0, len(s))
	for i := 0; i < len(s); i++ {
		if s[i] == '%' && i+2 < len(s) && isHexDigit(s[i+1]) && isHexDigit(s[i+2]) {
			out = append(out, unhexDigit(s[i+1])<<4|unhexDigit(s[i+2]))
			i += 2
			continue
		}
		out = append(out, s[i])
	}
	return out
}
