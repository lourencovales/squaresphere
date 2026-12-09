package uerr_test

import (
	"errors"
	"fmt"
	"strings"
	"testing"

	"git.assilvestrar.club/lourenco/squaresphere/internal/uerr"
)

// TestPageMessageRendersTheWrappedText proves a wrapped error renders its safe
// sentence, not the cause's developer text.
func TestPageMessageRendersTheWrappedText(t *testing.T) {
	cause := errors.New(`mail: invalid address "nope"`)
	err := uerr.WithMessage(cause, "The to address is not valid.")

	if got, want := uerr.PageMessage(err), "The to address is not valid."; got != want {
		t.Errorf("PageMessage = %q, want %q", got, want)
	}
}

// TestPageMessageFallsBackForAnUnwrappedError proves the fallback is what
// protects the page: an error carrying no Message renders the generic sentence
// and none of its own text.
func TestPageMessageFallsBackForAnUnwrappedError(t *testing.T) {
	const detail = "net/http: TLS handshake timeout"
	cause := errors.New(detail)

	got := uerr.PageMessage(fmt.Errorf("dial: %w", cause))
	if got != uerr.DefaultMessage {
		t.Errorf("PageMessage = %q, want the fallback %q", got, uerr.DefaultMessage)
	}
	if strings.Contains(got, detail) {
		t.Errorf("PageMessage leaked the cause's own text: %q", got)
	}
}

// TestPageMessageFallsBackForNil proves a nil error renders the fallback rather
// than an empty page region.
func TestPageMessageFallsBackForNil(t *testing.T) {
	if got := uerr.PageMessage(nil); got != uerr.DefaultMessage {
		t.Errorf("PageMessage(nil) = %q, want the fallback %q", got, uerr.DefaultMessage)
	}
}

// TestWrappedErrorKeepsItsCauseReachable proves matching on identity still works
// through the wrapper: errors.Is for a sentinel and errors.As for a typed cause
// both reach what WithMessage wrapped.
func TestWrappedErrorKeepsItsCauseReachable(t *testing.T) {
	sentinel := errors.New("imap: no such mailbox")
	err := uerr.WithMessage(fmt.Errorf("load draft: %w", sentinel), "Could not open the draft.")

	if !errors.Is(err, sentinel) {
		t.Errorf("errors.Is did not reach the sentinel through the wrapper")
	}

	funcErr := uerr.WithMessage(addressError{field: "cc"}, "The cc address is not valid.")
	var typed addressError
	if !errors.As(funcErr, &typed) {
		t.Fatalf("errors.As did not reach the typed cause through the wrapper")
	}
	if typed.field != "cc" {
		t.Errorf("errors.As reached the wrong cause: %+v", typed)
	}
}

// addressError is a stand-in for the typed causes the server raises, so the
// test can prove errors.As reaches one through the wrapper.
type addressError struct{ field string }

func (e addressError) Error() string { return "invalid address in " + e.field }

// TestMessageErrorKeepsTheCauseForLogs proves the error string carries the
// operator detail a log line wants, even though no page renders it.
func TestMessageErrorKeepsTheCauseForLogs(t *testing.T) {
	err := uerr.WithMessage(errors.New("status 421"), "Could not save the draft.")
	if got := err.Error(); !strings.Contains(got, "status 421") {
		t.Errorf("Error() = %q, want it to carry the cause for logs", got)
	}
}

// TestMessageWithoutACauseRendersItsText proves a Message built with no cause —
// a validation failure whose sentence is the whole story — renders its text.
func TestMessageWithoutACauseRendersItsText(t *testing.T) {
	err := &uerr.Message{Text: "Add a title."}
	if got := uerr.PageMessage(err); got != "Add a title." {
		t.Errorf("PageMessage = %q, want %q", got, "Add a title.")
	}
	if got := err.Error(); got != "Add a title." {
		t.Errorf("Error() = %q, want %q", got, "Add a title.")
	}
}
