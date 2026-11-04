package server_test

import (
	"net/http"
	"strings"
	"testing"
)

// messageCSS fetches the served stylesheet, the same document the browser gets,
// so these assertions cover what ships rather than what the file happens to say.
func messageCSS(t *testing.T) string {
	t.Helper()
	rec := get(t, "/static/app.css")
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /static/app.css status = %d, want 200", rec.Code)
	}
	return rec.Body.String()
}

// cssRuleBody returns the declarations of the first rule whose selector is
// exactly selector. Matching the selector plus the opening brace keeps a more
// specific selector from answering for a less specific one.
func cssRuleBody(t *testing.T, css, selector string) string {
	t.Helper()
	marker := selector + " {"
	i := strings.Index(css, marker)
	if i < 0 {
		t.Fatalf("app.css has no %q rule", selector)
	}
	body := css[i+len(marker):]
	if end := strings.Index(body, "}"); end >= 0 {
		body = body[:end]
	}
	return body
}

// TestAppCSSMessageMeasure caps the message body at one readable measure: a
// plain-text line used to run the full pane width, and the sandboxed iframe was
// width: 100% with no limit. The measure is a container rule only — nothing
// reaches inside the frame.
func TestAppCSSMessageMeasure(t *testing.T) {
	css := messageCSS(t)

	for _, selector := range []string{".message-body", ".message-body.message-html"} {
		if rule := cssRuleBody(t, css, selector); !strings.Contains(rule, "max-width: var(--measure-prose)") {
			t.Errorf("%s carries no --measure-prose measure:\n%s", selector, rule)
		}
	}

	plain := cssRuleBody(t, css, ".message-body")
	for _, want := range []string{"overflow-x: auto", "white-space: pre-wrap"} {
		if !strings.Contains(plain, want) {
			t.Errorf(".message-body plain-text rule missing %q:\n%s", want, plain)
		}
	}

	// The frame keeps the sizing that stops it clipping to the browser default.
	html := cssRuleBody(t, css, ".message-body.message-html")
	for _, want := range []string{"width: 100%", "height:"} {
		if !strings.Contains(html, want) {
			t.Errorf(".message-body.message-html rule lost %q:\n%s", want, html)
		}
	}
}

// TestAppCSSMessageRegionSitsWithTheMessageRules pins where the message rules
// live: under the surface banner and beside the existing message rules, never
// appended at the end of a one-file sheet five lanes write to.
func TestAppCSSMessageRegionSitsWithTheMessageRules(t *testing.T) {
	css := messageCSS(t)

	banner := strings.Index(css, "/* == surface: message == */")
	if banner < 0 {
		t.Fatal("app.css has no /* == surface: message == */ banner")
	}
	if end := strings.LastIndex(css, "}"); banner > end-2 {
		t.Errorf("the message banner sits at the end of the sheet (%d of %d)", banner, end)
	}
	for _, selector := range []string{".message-meta-row", ".message-recipients", ".message-actions"} {
		if i := strings.Index(css, selector+" {"); i < banner {
			t.Errorf("%s is declared at %d, before the message banner at %d", selector, i, banner)
		}
	}
}

// TestAppCSSMessageHeadersAndActionsFormOneBlock pins the compact block the
// review asked for: one line per header row with the date pushed right, and one
// wrapping action row with a gap so the controls break instead of overflowing at
// phone width.
func TestAppCSSMessageHeadersAndActionsFormOneBlock(t *testing.T) {
	css := messageCSS(t)

	row := cssRuleBody(t, css, ".message-meta-row")
	for _, want := range []string{"display: flex", "flex-wrap: wrap"} {
		if !strings.Contains(row, want) {
			t.Errorf(".message-meta-row missing %q, so a header row cannot stay on one line:\n%s", want, row)
		}
	}

	if date := cssRuleBody(t, css, ".message-meta-date"); !strings.Contains(date, "margin-left: auto") {
		t.Errorf(".message-meta-date is not pushed to the end of the row:\n%s", date)
	}

	actions := cssRuleBody(t, css, ".message-actions")
	for _, want := range []string{"display: flex", "flex-wrap: wrap", "gap:"} {
		if !strings.Contains(actions, want) {
			t.Errorf(".message-actions missing %q, so the action row cannot wrap:\n%s", want, actions)
		}
	}
}

// TestAppCSSMessageSenderActionsStaySecondary pins the ticket-10 styling: the
// two sender links are a wrapping pair of plain links inside the message
// region, with no border, fill or second accent that would compete with Reply.
func TestAppCSSMessageSenderActionsStaySecondary(t *testing.T) {
	css := messageCSS(t)

	banner := strings.Index(css, "/* == surface: message == */")
	if i := strings.Index(css, ".message-sender-actions {"); i < banner {
		t.Errorf(".message-sender-actions is declared at %d, before the message banner at %d", i, banner)
	}

	rule := cssRuleBody(t, css, ".message-sender-actions")
	for _, want := range []string{"display: flex", "flex-wrap: wrap", "gap:"} {
		if !strings.Contains(rule, want) {
			t.Errorf(".message-sender-actions missing %q, so the pair cannot wrap beside the address:\n%s", want, rule)
		}
	}
	for _, unwanted := range []string{"border", "background", "var(--accent)"} {
		if strings.Contains(rule, unwanted) {
			t.Errorf(".message-sender-actions carries %q, so it competes with Reply:\n%s", unwanted, rule)
		}
	}

	// The date keeps the end of the row the actions now share.
	if date := cssRuleBody(t, css, ".message-meta-date"); !strings.Contains(date, "margin-left: auto") {
		t.Errorf(".message-meta-date no longer ends the From row:\n%s", date)
	}
}

// TestAppCSSMessageActionsDisclosureFlattensOnDesktop pins the desktop layout:
// the disclosure, its ::details-content box and its body flatten into the
// existing action row, and the summary is hidden, so the wide layout is
// unchanged by the mobile grouping. The ::details-content box needs its own
// reveal: Chrome hides it with content-visibility while the details is closed,
// and display: contents on the details does not undo that.
func TestAppCSSMessageActionsDisclosureFlattensOnDesktop(t *testing.T) {
	css := messageCSS(t)
	for _, tc := range []struct{ selector, want string }{
		{".message-actions-more", "display: contents"},
		{".message-actions-more::details-content", "content-visibility: visible"},
		{".message-actions-more::details-content", "display: contents"},
		{".message-actions-more > summary", "display: none"},
		{".message-actions-more-body", "display: contents"},
	} {
		rule := cssRuleBody(t, css, tc.selector)
		if !strings.Contains(rule, tc.want) {
			t.Errorf("%s missing %q:\n%s", tc.selector, tc.want, rule)
		}
	}
}

// TestAppCSSMessageActionsDisclosureFoldsOnPhone pins the phone-width override:
// the disclosure returns as a full-row native summary and the actions inside it
// wrap; every action grows to a 44px touch target without leaving the existing
// control vocabulary.
func TestAppCSSMessageActionsDisclosureFoldsOnPhone(t *testing.T) {
	css := messageCSS(t)

	const moreHead = "\n  .message-actions-more {\n"
	_, rest, found := strings.Cut(css, moreHead)
	if !found {
		t.Fatal("app.css has no phone-width .message-actions-more rule")
	}
	more, _, closed := strings.Cut(rest, "\n  }")
	if !closed {
		t.Fatalf("phone-width .message-actions-more rule is not terminated:\n%s", rest)
	}
	for _, want := range []string{"display: block", "flex: 1 1 100%", "min-width: 0"} {
		if !strings.Contains(more, want) {
			t.Errorf("phone-width .message-actions-more missing %q:\n%s", want, more)
		}
	}

	const summaryHead = "\n  .message-actions-more > summary {\n"
	_, rest, found = strings.Cut(css, summaryHead)
	if !found {
		t.Fatal("app.css has no phone-width .message-actions-more > summary rule")
	}
	summary, _, closed := strings.Cut(rest, "\n  }")
	if !closed {
		t.Fatalf("phone-width summary rule is not terminated:\n%s", rest)
	}
	for _, want := range []string{"display: list-item", "min-height: 2.75rem", "padding: 0.35rem 0.75rem"} {
		if !strings.Contains(summary, want) {
			t.Errorf("phone-width summary missing %q:\n%s", want, summary)
		}
	}

	// The phone keeps the native disclosure: the desktop reveal of
	// ::details-content is undone here and re-applied only while it is open.
	const contentHead = "\n  .message-actions-more::details-content {\n"
	_, rest, found = strings.Cut(css, contentHead)
	if !found {
		t.Fatal("app.css has no phone-width .message-actions-more::details-content rule")
	}
	content, _, closed := strings.Cut(rest, "\n  }")
	if !closed {
		t.Fatalf("phone-width ::details-content rule is not terminated:\n%s", rest)
	}
	for _, want := range []string{"content-visibility: hidden", "display: block"} {
		if !strings.Contains(content, want) {
			t.Errorf("phone-width ::details-content missing %q:\n%s", want, content)
		}
	}

	const openHead = "\n  .message-actions-more[open]::details-content {\n"
	_, rest, found = strings.Cut(css, openHead)
	if !found {
		t.Fatal("app.css has no phone-width .message-actions-more[open]::details-content rule")
	}
	reveal, _, closed := strings.Cut(rest, "\n  }")
	if !closed {
		t.Fatalf("phone-width open ::details-content rule is not terminated:\n%s", rest)
	}
	if !strings.Contains(reveal, "content-visibility: visible") {
		t.Errorf("phone-width open ::details-content missing its reveal:\n%s", reveal)
	}

	const bodyHead = "\n  .message-actions-more-body {\n"
	_, rest, found = strings.Cut(css, bodyHead)
	if !found {
		t.Fatal("app.css has no phone-width .message-actions-more-body rule")
	}
	body, _, closed := strings.Cut(rest, "\n  }")
	if !closed {
		t.Fatalf("phone-width body rule is not terminated:\n%s", rest)
	}
	for _, want := range []string{"display: flex", "flex-wrap: wrap", "gap: 0.5rem"} {
		if !strings.Contains(body, want) {
			t.Errorf("phone-width body missing %q:\n%s", want, body)
		}
	}

	const actionsHead = "\n  .message-reply,\n  .message-reply-all,\n  .message-forward,\n  .message-flag,\n  .message-attention,\n  .message-delete {\n"
	_, rest, found = strings.Cut(css, actionsHead)
	if !found {
		t.Fatal("app.css has no phone-width message action touch rule")
	}
	actions, _, closed := strings.Cut(rest, "\n  }")
	if !closed {
		t.Fatalf("phone-width message action rule is not terminated:\n%s", rest)
	}
	for _, want := range []string{"min-height: 2.75rem", "padding: 0.4rem 0.75rem", "align-items: center"} {
		if !strings.Contains(actions, want) {
			t.Errorf("phone-width message actions missing %q:\n%s", want, actions)
		}
	}
}
