// Package uerr separates the text of an error that is safe to show a user from
// the operator detail that must never reach a page.
//
// Rendering code calls PageMessage and never err.Error(): the only text
// PageMessage returns comes from a Message, so an error carrying none renders
// the generic fallback instead of its own wording. Wrapping keeps the cause
// matchable, so errors.Is and errors.As still reach through a Message.
package uerr

import (
	"errors"
	"strings"
)

// DefaultMessage is what PageMessage returns for an error that carries no safe
// text: the page says something went wrong without saying what.
const DefaultMessage = "Something went wrong. Please try again."

// Message is an error whose Text is the only part of it that is safe to render.
// Text is written by the code that knows which user-facing step failed; Cause is
// the underlying operator detail, kept for logs and for errors.Is/errors.As.
type Message struct {
	// Text is the sentence a page may show.
	Text string
	// Cause is the wrapped error, nil when the failure has no separate cause
	// worth keeping.
	Cause error
}

// Error implements error. It keeps the cause in the string so a log line
// carries the operator detail; rendering code must call PageMessage instead.
func (m *Message) Error() string {
	if m.Cause == nil {
		return m.Text
	}
	return m.Text + ": " + m.Cause.Error()
}

// Unwrap returns the cause, so errors.Is and errors.As reach through the
// wrapper.
func (m *Message) Unwrap() error { return m.Cause }

// WithMessage wraps cause with a sentence that is safe to render. Use it where
// the cause is a lower-layer failure whose own text is for operators.
func WithMessage(cause error, text string) error {
	return &Message{Text: text, Cause: cause}
}

// PageMessage returns the safe sentence carried by err, or DefaultMessage when
// err carries none. It never returns err.Error(), so an untyped error cannot put
// developer text on a page.
func PageMessage(err error) string {
	msg, ok := errors.AsType[*Message](err)
	if !ok || strings.TrimSpace(msg.Text) == "" {
		return DefaultMessage
	}
	return msg.Text
}
