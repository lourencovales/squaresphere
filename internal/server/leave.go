package server

import (
	"net/http"
	"net/url"
	"strings"
)

// leaveBackFallback is where the leave warning's way back leads when the link
// named no message view: a direct visit, or a back value that is not a path on
// this app. The mailbox is always a safe place to return to.
const leaveBackFallback = "/mail"

// leaveTarget validates the destination a message link carried, failing closed.
// Only an absolute http or https URL with a non-empty host and no embedded
// credentials is a page this Squaresphere will offer to open: javascript:, data:,
// file:, a scheme-relative //host (no scheme), a relative path, a control byte
// and a userinfo that would make the host the reader sees differ from the host
// the browser visits are all refused. A backslash is refused too — browsers read
// it as a path separator, so `https://evil.example\@good.example` displays as
// good.example and navigates to evil.example.
//
// Nothing here navigates: the caller renders a warning page, so validation is
// defence in depth rather than the only guard against an open redirect.
func leaveTarget(raw string) (*url.URL, bool) {
	for _, r := range raw {
		if r < 0x20 || r == 0x7f || r == '\\' {
			return nil, false
		}
	}
	u, err := url.Parse(raw)
	if err != nil {
		return nil, false
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return nil, false
	}
	if u.User != nil || u.Hostname() == "" {
		return nil, false
	}
	return u, true
}

// leaveBack confines the warning page's way back to this app: a root-relative
// path, and the mailbox for anything else. The value arrives in the URL the
// message link carried, so without this an edited link would put a second,
// unwarned foreign destination beside the one the page names.
func leaveBack(raw string) string {
	if !strings.HasPrefix(raw, "/") || strings.HasPrefix(raw, "//") {
		return leaveBackFallback
	}
	for _, r := range raw {
		if r < 0x20 || r == 0x7f || r == '\\' {
			return leaveBackFallback
		}
	}
	u, err := url.Parse(raw)
	if err != nil || u.IsAbs() || u.Host != "" || u.Path == "" {
		return leaveBackFallback
	}
	return raw
}

// leavePage is the leave warning's view model. Every field is untrusted-derived
// text the template escapes: neither the URL nor the host is ever marked
// template.HTML.
type leavePage struct {
	URL  string
	Host string
	Back string
}

// handleLeave renders the leave warning for an external link followed in a
// message body. MessageDocument points every http(s) anchor at this route, so it
// is the only way out of the sandboxed frame — and because it is a page with a
// link rather than a 302, an open redirect cannot happen here: the destination
// is navigated to only by the reader's own click on Continue. The request
// mutates nothing, so it takes requireAuth and no CSRF token.
func (s *Server) handleLeave(w http.ResponseWriter, r *http.Request) {
	target, ok := leaveTarget(r.URL.Query().Get("url"))
	if !ok {
		s.renderError(w, r, http.StatusBadRequest, "That link is not an address this Squaresphere will open.")
		return
	}
	if err := s.render.Render(w, r, "leave", leavePage{
		URL:  target.String(),
		Host: target.Hostname(),
		Back: leaveBack(r.URL.Query().Get("back")),
	}); err != nil {
		s.logger.ErrorContext(r.Context(), "render leave warning",
			"request_id", RequestID(r.Context()), "error", err)
		s.renderError(w, r, http.StatusInternalServerError, "")
	}
}
