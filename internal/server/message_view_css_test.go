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
		if rule := cssRuleBody(t, css, selector); !strings.Contains(rule, "max-width: 72ch") {
			t.Errorf("%s carries no 72ch measure:\n%s", selector, rule)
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
