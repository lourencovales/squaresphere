package mailparse

import (
	"testing"
)

// TestDecodeBase64Lenient covers the corrupt-base64 shapes real senders emit:
// missing padding, invalid characters, interleaved whitespace and overlong
// lines. None of them may be fatal, and every decodable byte must survive.
func TestDecodeBase64Lenient(t *testing.T) {
	tests := []struct {
		name    string
		input   string
		want    string
		wantErr bool
	}{
		{name: "canonical", input: "aGVsbG8=", want: "hello"},
		{name: "missing padding", input: "aGVsbG8", want: "hello"},
		{name: "whitespace wrapped", input: "aGVs\r\nbG8=\n", want: "hello"},
		{name: "space indented", input: "aGVs bG8=", want: "hello"},
		{name: "invalid character filtered", input: "aGVs!bG8=", want: "hello", wantErr: true},
		{name: "garbage suffix filtered", input: "aGVsbG8=@@!!**", want: "hello", wantErr: true},
		{name: "empty", input: "", want: ""},
		{name: "only invalid characters", input: "!!!!", want: "", wantErr: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := decodeBase64([]byte(tt.input))
			if string(got) != tt.want {
				t.Errorf("decodeBase64(%q) = %q, want %q", tt.input, got, tt.want)
			}
			if tt.wantErr && err == nil {
				t.Errorf("decodeBase64(%q) err = nil, want a malformed report", tt.input)
			}
		})
	}
}

// TestDecodeQuotedPrintableLenient covers soft line breaks (including the
// LWSP-between-= and CRLF case the stdlib rejects), invalid escapes that must
// stay literal, a trailing '=', and an overlong line that must not error.
func TestDecodeQuotedPrintableLenient(t *testing.T) {
	tests := []struct {
		name  string
		input string
		want  string
	}{
		{name: "plain passthrough", input: "hello world", want: "hello world"},
		{name: "soft break crlf", input: "hello =\r\nworld", want: "hello world"},
		{name: "soft break lf", input: "hello =\nworld", want: "hello world"},
		{name: "soft break with trailing whitespace", input: "hello = \r\nworld", want: "hello world"},
		{name: "soft break with tab and indent", input: "hello\t=\r\n  world", want: "hello\t  world"},
		{name: "hex escape", input: "caf=C3=A9", want: "café"},
		{name: "invalid escape is literal", input: "hello =ZZ world", want: "hello =ZZ world"},
		{name: "trailing equals is literal", input: "hello=", want: "hello="},
		{name: "hard lines preserved", input: "a\r\nb\nc", want: "a\r\nb\nc"},
		{
			name:  "overlong line is not an error",
			input: generateLongLine(5000),
			want:  generateLongLine(5000),
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := string(decodeQuotedPrintable([]byte(tt.input))); got != tt.want {
				t.Errorf("decodeQuotedPrintable(%q) = %q, want %q", tt.input, got, tt.want)
			}
		})
	}
}

func generateLongLine(n int) string {
	b := make([]byte, n)
	for i := range b {
		b[i] = 'a'
	}
	return string(b)
}

// TestDecodeTransferUnknown proves an unknown transfer encoding passes the bytes
// through untouched with an advisory error instead of dropping the part.
func TestDecodeTransferUnknown(t *testing.T) {
	got, err := decodeTransfer("x-uuencode", []byte("raw bytes"))
	if string(got) != "raw bytes" {
		t.Errorf("decodeTransfer = %q, want the bytes unchanged", got)
	}
	if err == nil {
		t.Error("decodeTransfer err = nil, want an advisory error for an unknown encoding")
	}
}

// TestDecodeTransferDefaults proves empty and identity encodings pass through.
func TestDecodeTransferDefaults(t *testing.T) {
	for _, enc := range []string{"", "7bit", "8bit", "binary", " Base64 "} {
		t.Run(enc, func(t *testing.T) {
			input := []byte("aGVsbG8=")
			got, err := decodeTransfer(enc, input)
			if err != nil {
				t.Fatalf("decodeTransfer(%q) err = %v", enc, err)
			}
			want := "aGVsbG8="
			if enc == " Base64 " {
				want = "hello"
			}
			if string(got) != want {
				t.Errorf("decodeTransfer(%q) = %q, want %q", enc, got, want)
			}
		})
	}
}
