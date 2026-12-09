package mailparse_test

import (
	"errors"
	"fmt"
	"testing"

	"git.assilvestrar.club/lourenco/squaresphere/internal/mailparse"
)

// TestPartErrorRendersSection proves a part failure names the IMAP section
// label when it has one, and stays bare when it does not.
func TestPartErrorRendersSection(t *testing.T) {
	base := errors.New("invalid base64")

	withSection := mailparse.PartError{Section: []int{1, 3}, Err: base}
	if got, want := withSection.Error(), "part 1.3: invalid base64"; got != want {
		t.Errorf("Error() = %q, want %q", got, want)
	}

	without := mailparse.PartError{Err: base}
	if got, want := without.Error(), "invalid base64"; got != want {
		t.Errorf("Error() without section = %q, want %q", got, want)
	}
}

// TestPartErrorUnwrap proves the underlying cause stays reachable through
// errors.Is/As, so a caller can classify a per-part decode failure.
func TestPartErrorUnwrap(t *testing.T) {
	sentinel := errors.New("bad transfer encoding")
	pe := mailparse.PartError{Section: []int{2}, Err: fmt.Errorf("decode: %w", sentinel)}

	if !errors.Is(pe, sentinel) {
		t.Fatalf("errors.Is(PartError, sentinel) = false, want true")
	}
	if got := errors.Unwrap(pe); !errors.Is(got, sentinel) {
		t.Errorf("errors.Unwrap = %v, want it to wrap the sentinel", got)
	}
}
