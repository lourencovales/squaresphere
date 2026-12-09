package mailbox_test

import (
	"errors"
	"fmt"
	"testing"

	"git.assilvestrar.club/lourenco/squaresphere/internal/imap"
	"git.assilvestrar.club/lourenco/squaresphere/internal/mailbox"
)

// TestErrMoveUnsupportedMatchesBothWays is the contract that lets a handler
// compare against the app-level refusal while a caller that knows the transport
// keeps working: the adapter wraps the app value, and the app value wraps the
// IMAP sentinel, so one error matches both.
func TestErrMoveUnsupportedMatchesBothWays(t *testing.T) {
	fromAdapter := fmt.Errorf("server: move %q to %q: %w", "INBOX", "Archive", mailbox.ErrMoveUnsupported)
	if !errors.Is(fromAdapter, mailbox.ErrMoveUnsupported) {
		t.Errorf("errors.Is(%v, mailbox.ErrMoveUnsupported) = false, want true", fromAdapter)
	}
	if !errors.Is(fromAdapter, imap.ErrMoveUnsupported) {
		t.Errorf("errors.Is(%v, imap.ErrMoveUnsupported) = false, want the transport sentinel to keep matching", fromAdapter)
	}
	if errors.Is(fmt.Errorf("other: %w", errors.New("boom")), mailbox.ErrMoveUnsupported) {
		t.Error("an unrelated error matched mailbox.ErrMoveUnsupported")
	}
}
