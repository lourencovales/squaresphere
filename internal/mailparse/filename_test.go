package mailparse_test

import (
	"testing"

	"git.assilvestrar.club/lourenco/squaresphere/internal/mailparse"
)

// TestDecodeFilename walks the BODYSTRUCTURE filename decode chain: RFC 2231
// extended values (single and continuation) win, then the legacy filename /
// name parameter, and an RFC 2047 encoded word decodes. It mirrors the full
// message walk so both paths name a part identically.
func TestDecodeFilename(t *testing.T) {
	tests := []struct {
		name        string
		disposition map[string]string
		contentType map[string]string
		want        string
	}{
		{
			name:        "rfc2231 single extended",
			disposition: map[string]string{"filename*": "UTF-8''caf%C3%A9.pdf"},
			want:        "café.pdf",
		},
		{
			name:        "rfc2231 continuation",
			disposition: map[string]string{"filename*0*": "utf-8''caf%C3%A9", "filename*1*": "%2Epdf"},
			want:        "café.pdf",
		},
		{
			name:        "rfc2231 continuation mixed encoding",
			disposition: map[string]string{"filename*0*": "UTF-8''%E2%82%AC", "filename*1": "-report.txt"},
			want:        "€-report.txt",
		},
		{
			name:        "legacy filename",
			disposition: map[string]string{"filename": "report.pdf"},
			want:        "report.pdf",
		},
		{
			name:        "legacy content-type name",
			contentType: map[string]string{"name": "photo.jpg"},
			want:        "photo.jpg",
		},
		{
			name:        "rfc2047 encoded word",
			disposition: map[string]string{"filename": "=?ISO-8859-1?Q?caf=E9=2Epdf?="},
			want:        "café.pdf",
		},
		{
			name:        "disposition wins over content-type",
			disposition: map[string]string{"filename": "real.txt"},
			contentType: map[string]string{"name": "ignored.txt"},
			want:        "real.txt",
		},
		{
			name:        "extended wins over legacy on the same map",
			disposition: map[string]string{"filename": "old.txt", "filename*": "UTF-8''new.txt"},
			want:        "new.txt",
		},
		{
			name: "malformed percent kept literally",
			disposition: map[string]string{
				"filename*": "UTF-8''bad%2",
			},
			want: "bad%2",
		},
		{
			name: "no filename",
			want: "",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := mailparse.DecodeFilename(tt.disposition, tt.contentType); got != tt.want {
				t.Errorf("DecodeFilename(%v, %v) = %q, want %q", tt.disposition, tt.contentType, got, tt.want)
			}
		})
	}
}

// TestDecodeContent proves the exported download decoder undoes base64 and
// leaves a 7bit part untouched, so the download path agrees with the rendered
// body.
func TestDecodeContent(t *testing.T) {
	raw := []byte("aGVsbG8gYXR0YWNobWVudA==")
	decoded, err := mailparse.DecodeContent("base64", raw)
	if err != nil {
		t.Fatalf("DecodeContent(base64): %v", err)
	}
	if got := string(decoded); got != "hello attachment" {
		t.Errorf("DecodeContent(base64) = %q, want %q", got, "hello attachment")
	}

	plain, err := mailparse.DecodeContent("7bit", []byte("as-is"))
	if err != nil {
		t.Fatalf("DecodeContent(7bit): %v", err)
	}
	if got := string(plain); got != "as-is" {
		t.Errorf("DecodeContent(7bit) = %q, want as-is", got)
	}
}
