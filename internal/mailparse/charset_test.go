package mailparse

import (
	"testing"
)

// TestDecodeCharset covers the fallback chain: declared charset, then a UTF-8
// validity check, then windows-1252. The cases mirror the shapes real senders
// produce: a correct declaration, a declaration that lies about the bytes, and
// no declaration at all.
func TestDecodeCharset(t *testing.T) {
	tests := []struct {
		name     string
		declared string
		input    []byte
		want     string
	}{
		{
			name:     "valid utf-8 passes through",
			declared: "utf-8",
			input:    []byte("caf\xc3\xa9"),
			want:     "café",
		},
		{
			name:     "declared iso-8859-1 converts",
			declared: "ISO-8859-1",
			input:    []byte("caf\xe9"),
			want:     "café",
		},
		{
			name:     "declared windows-1252 converts",
			declared: "windows-1252",
			input:    []byte{0x93, 'q', 0x94},
			want:     "\u201cq\u201d",
		},
		{
			name:     "shifted utf-8 falls back to windows-1252",
			declared: "utf-8",
			input:    []byte("caf\xe9 r\xe9sum\xe9"),
			want:     "café résumé",
		},
		{
			name:     "missing charset latin-1 falls back to windows-1252",
			declared: "",
			input:    []byte("caf\xe9 r\xe9sum\xe9"),
			want:     "café résumé",
		},
		{
			name:     "us-ascii default does not swallow 8-bit bytes",
			declared: "us-ascii",
			input:    []byte("caf\xe9"),
			want:     "café",
		},
		{
			name:     "unknown charset declared on utf-8 bytes",
			declared: "x-nope",
			input:    []byte("h\xc3\xa9llo"),
			want:     "héllo",
		},
		{
			name:     "unknown charset declared on latin-1 bytes",
			declared: "x-nope",
			input:    []byte("caf\xe9"),
			want:     "café",
		},
		{
			name:     "windows-1252 punctuation",
			declared: "",
			input:    []byte{0x93, 'x', 0x94, ' ', 0x97},
			want:     "\u201cx\u201d \u2014",
		},
		{
			name:     "valid utf-8 run preserved beside an invalid byte",
			declared: "",
			input:    []byte("ok \xc3\xa9 caf\xe9"),
			want:     "ok é café",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := decodeCharset(tt.input, tt.declared); got != tt.want {
				t.Errorf("decodeCharset(%q, %q) = %q, want %q", tt.input, tt.declared, got, tt.want)
			}
		})
	}
}

// TestDecodeWords covers RFC 2047 decoding through the fallback chain, including
// a word whose declared charset does not match its bytes and a structurally
// malformed word that must survive verbatim.
func TestDecodeWords(t *testing.T) {
	tests := []struct {
		name  string
		input string
		want  string
	}{
		{
			name:  "q-encoded latin-1",
			input: "=?ISO-8859-1?Q?Caf=E9?=",
			want:  "Café",
		},
		{
			name:  "b-encoded utf-8",
			input: "=?UTF-8?B?Y2Fmw6k=?=",
			want:  "café",
		},
		{
			name:  "declared utf-8 with latin-1 bytes falls back",
			input: "=?utf-8?Q?caf=E9?=",
			want:  "café",
		},
		{
			name:  "unknown charset falls back",
			input: "=?x-nope?Q?caf=E9?=",
			want:  "café",
		},
		{
			name:  "raw latin-1 bytes repaired",
			input: "Caf\xe9",
			want:  "Café",
		},
		{
			name:  "malformed base64 word survives verbatim",
			input: "=?utf-8?B?%%%?= tail",
			want:  "=?utf-8?B?%%%?= tail",
		},
		{
			name:  "malformed encoding survives but valid word still decodes",
			input: "=?utf-8?X?bad?= =?ISO-8859-1?Q?Caf=E9?=",
			want:  "=?utf-8?X?bad?= Café",
		},
		{
			name:  "plain ascii untouched",
			input: "Fixture message",
			want:  "Fixture message",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := decodeWords(tt.input); got != tt.want {
				t.Errorf("decodeWords(%q) = %q, want %q", tt.input, got, tt.want)
			}
		})
	}
}
