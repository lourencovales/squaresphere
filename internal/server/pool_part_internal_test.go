package server

import (
	"testing"

	"git.assilvestrar.club/lourenco/squaresphere/internal/imap"
)

// TestPoolPartSourceAppliesTotalCap proves the production part adapter plumbs a
// nonzero total cap into every download (review-23): without it MaxTotalBytes
// had no production caller, so one request could stream unbounded bytes.
func TestPoolPartSourceAppliesTotalCap(t *testing.T) {
	opts := NewPoolPartSource(nil).partOptions()
	if opts.MaxTotalBytes <= 0 {
		t.Fatalf("MaxTotalBytes = %d, want a positive production cap", opts.MaxTotalBytes)
	}
	if opts.MaxTotalBytes != imap.DefaultPartBytes {
		t.Errorf("MaxTotalBytes = %d, want the default part cap %d", opts.MaxTotalBytes, imap.DefaultPartBytes)
	}
}
