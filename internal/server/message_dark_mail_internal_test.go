package server

import (
	"strings"
	"testing"

	"git.assilvestrar.club/lourenco/squaresphere/internal/mailparse"
)

// darkReader is an HTML reader whose dark-mail setting is on: the default the
// settings store hands a user who has never changed it.
func darkReader() *AuthUser {
	u := htmlReader()
	u.DarkMail = true
	return u
}

// TestMessageViewAppliesTheDarkMailDecision pins the conditions the frame's dark
// transform is gated on (ticket 18), in the one place they are decided: the
// reader's setting, the per-message override carried in the message URL, and the
// message's own dark styling. The frame marker and the toggle control are derived
// from the same decision, so the reader is never offered a control that disagrees
// with the document they are looking at.
func TestMessageViewAppliesTheDarkMailDecision(t *testing.T) {
	// A marketing email: a white background and black ink, and nothing that says
	// anything about the colour scheme.
	const whiteBody = `<html><body bgcolor="#ffffff"><p style="color:#000">Sale</p></body></html>`
	// An email that ships its own dark palette: inverting it would render it light,
	// which is the double-processed case aerion applies its filter to anyway.
	const selfDarkBody = `<html><head><meta name="color-scheme" content="dark"></head><body><p>x</p></body></html>`

	for _, tc := range []struct {
		name     string
		body     string
		reader   *AuthUser
		target   string
		wantDark bool
		wantLink string
	}{
		{
			name:     "setting on, a white message",
			body:     whiteBody,
			reader:   darkReader(),
			target:   "/mail/message?folder=INBOX&uid=1",
			wantDark: true,
			wantLink: "&amp;dark=off",
		},
		{
			name:     "setting off, a white message",
			body:     whiteBody,
			reader:   htmlReader(),
			target:   "/mail/message?folder=INBOX&uid=1",
			wantDark: false,
			wantLink: "&amp;dark=on",
		},
		{
			name:     "setting on, a message that ships dark styling",
			body:     selfDarkBody,
			reader:   darkReader(),
			target:   "/mail/message?folder=INBOX&uid=1",
			wantDark: false,
			wantLink: "&amp;dark=on",
		},
		{
			name:     "per-message override to dark on a self-dark message",
			body:     selfDarkBody,
			reader:   darkReader(),
			target:   "/mail/message?folder=INBOX&uid=1&dark=on",
			wantDark: true,
			wantLink: "&amp;dark=off",
		},
		{
			name:     "per-message override to light on a white message",
			body:     whiteBody,
			reader:   darkReader(),
			target:   "/mail/message?folder=INBOX&uid=1&dark=off",
			wantDark: false,
			wantLink: "&amp;dark=on",
		},
		{
			name:     "an unrecognised override follows the setting",
			body:     whiteBody,
			reader:   darkReader(),
			target:   "/mail/message?folder=INBOX&uid=1&dark=maybe",
			wantDark: true,
			wantLink: "&amp;dark=off",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := remoteServer(t, htmlOnlySource(tc.body), nil)
			out := renderMessage(t, s, tc.target, tc.reader)

			frame := frameDoc(out)
			if frame == "" {
				t.Fatalf("the message rendered no frame:\n%s", out)
			}
			if got := strings.Contains(frame, `<html `+darkMailAttrPlain); got != tc.wantDark {
				t.Errorf("frame carries the dark marker = %t, want %t:\n%.400s", got, tc.wantDark, frame)
			}
			// The control is the same message URL carrying the opposite override,
			// so one click re-renders this view and the choice lives in the URL.
			if !strings.Contains(out, `class="message-dark-toggle" href="/mail/message?`) || !strings.Contains(out, tc.wantLink) {
				t.Errorf("the toggle does not point at the opposite override %q:\n%s", tc.wantLink, out)
			}
			label := ">Darken this message</a>"
			if tc.wantDark {
				label = ">Lighten this message</a>"
			}
			if !strings.Contains(out, label) {
				t.Errorf("the toggle is not labelled %q:\n%s", label, out)
			}
		})
	}
}

// darkMailAttrPlain mirrors sanitize's marker name for these assertions without
// importing the constant the package keeps unexported.
const darkMailAttrPlain = "data-dark-mail"

// TestMessageViewOffersNoDarkToggleForPlainText proves the control is absent
// where it could do nothing: a plain-text body has no colours to invert, which is
// why aerion skips its filter on that path too.
func TestMessageViewOffersNoDarkToggleForPlainText(t *testing.T) {
	src := &fakeMessageSource{opened: &OpenedMessage{UID: 1, Message: &mailparse.Message{Plain: "just text"}}}
	s := remoteServer(t, src, nil)

	out := renderMessage(t, s, "/mail/message?folder=INBOX&uid=1", darkReader())

	if strings.Contains(out, "message-dark-toggle") {
		t.Errorf("a plain-text body offers the dark-mail toggle:\n%s", out)
	}
	if !strings.Contains(out, `<pre class="message-body">`) {
		t.Errorf("the plain body did not render as text:\n%s", out)
	}
}

// TestDarkMailOverrideFilter pins the decision table itself, so the rule the
// message view applies is readable in one place: the override wins, then the
// setting, and a message with its own dark styling is skipped until a reader
// asks for it explicitly.
func TestDarkMailOverrideFilter(t *testing.T) {
	for _, tc := range []struct {
		name              string
		override          darkMailOverride
		setting, selfDark bool
		want              bool
	}{
		{name: "setting on, light message", setting: true, want: true},
		{name: "setting off, light message", setting: false, want: false},
		{name: "setting on, self-dark message", setting: true, selfDark: true, want: false},
		{name: "override on beats a self-dark message", override: darkMailOn, setting: true, selfDark: true, want: true},
		{name: "override on beats the setting off", override: darkMailOn, setting: false, want: true},
		{name: "override off beats the setting on", override: darkMailOff, setting: true, want: false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := tc.override.filter(tc.setting, tc.selfDark); got != tc.want {
				t.Errorf("filter(setting=%t, selfDark=%t) = %t, want %t", tc.setting, tc.selfDark, got, tc.want)
			}
		})
	}
}
