package server

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/mail"
	"os"
	"strings"
	"testing"
)

// TestComposeRejectsInvalidRecipientWithoutLeakingTheParseError proves the
// recipient fields render the taxonomy's safe sentence and not the address
// parser's own message. Each case posts a value net/mail rejects and asserts on
// the absence of the parser's distinctive token: the safe sentence appearing is
// not enough, since the leak this guards would render both.
func TestComposeRejectsInvalidRecipientWithoutLeakingTheParseError(t *testing.T) {
	tests := []struct {
		name        string
		field       string
		fieldID     string
		value       string
		parserToken string
	}{
		{"to", "to", "compose-to", "Bob <bob@example.org", "unclosed angle-addr"},
		{"cc", "cc", "compose-cc", "not-an-address", "angle-addr"},
		{"bcc", "bcc", "compose-bcc", "bob@example.org <broken", "expected comma"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// The token belongs to net/mail, not to us: if the parser's wording
			// changes, this fixture must change with it rather than quietly
			// asserting the absence of a string that can no longer appear.
			if _, err := mail.ParseAddressList(tt.value); err == nil || !strings.Contains(err.Error(), tt.parserToken) {
				t.Fatalf("net/mail no longer rejects %q with %q; update the fixture", tt.value, tt.parserToken)
			}

			fields := map[string]string{
				"csrf_token": "csrf-1",
				"to":         "bob@example.org",
				"subject":    "Hi",
				"body":       "text",
			}
			fields[tt.field] = tt.value
			body, contentType := composeMultipart(t, fields, nil)
			req := composeRequest(http.MethodPost, "/compose/draft", body)
			req.Header.Set("Content-Type", contentType)
			req.Header.Set("HX-Request", "true")

			s := composeTestServer(t, &fakeDraftSaver{})
			rec := httptest.NewRecorder()
			s.handleComposeDraft(rec, req)

			if rec.Code != http.StatusOK {
				t.Fatalf("status = %d, want 200", rec.Code)
			}
			got := rec.Body.String()
			if want := "The " + tt.field + " address is not valid."; !strings.Contains(got, want) {
				t.Errorf("body missing the safe sentence %q:\n%s", want, got)
			}
			if want := `data-error-for="` + tt.fieldID + `"`; !strings.Contains(got, want) {
				t.Errorf("error does not name %q:\n%s", tt.fieldID, got)
			}
			for _, leak := range []string{tt.parserToken, "mail:"} {
				if strings.Contains(got, leak) {
					t.Errorf("page leaked the address parser's own text %q:\n%s", leak, got)
				}
			}
		})
	}
}

// errTextAllowance is the gate's only exception, and it is recorded here rather
// than beside the site because filters.go belongs to another ticket this phase:
// the Sieve compile message in filters.go shows the compiler's own words
// verbatim. That text is what tells the user which line of their script did not
// compile, so it is deliberately rendered instead of a safe sentence.
const errTextAllowance = `page.Error = "The rules builder could not generate Sieve: "`

// TestServerSourceNeverRendersRawErrorText is the source gate for the typed
// error taxonomy: no source file in this package may call err.Error() at all. A
// handler renders uerr.PageMessage instead, which shows only text wrapped by
// uerr.WithMessage or the generic fallback, so an error nobody vouched for
// cannot reach a page.
//
// The gate forbids the call rather than the assignment shape it used to match: a
// helper that returns err.Error() and is rendered by its caller (invitation.go's
// invitationFailure before ticket 08) assigned nothing and so slipped past the
// narrower rule. The one exception is errTextAllowance above.
func TestServerSourceNeverRendersRawErrorText(t *testing.T) {
	entries, err := os.ReadDir(".")
	if err != nil {
		t.Fatalf("read package directory: %v", err)
	}
	var (
		scanned int
		sites   []string
	)
	for _, entry := range entries {
		name := entry.Name()
		if entry.IsDir() || !strings.HasSuffix(name, ".go") || strings.HasSuffix(name, "_test.go") {
			continue
		}
		src, err := os.ReadFile(name)
		if err != nil {
			t.Fatalf("read %s: %v", name, err)
		}
		scanned++
		for i, line := range strings.Split(string(src), "\n") {
			if !strings.Contains(line, "err.Error()") {
				continue
			}
			// The exception is matched by the whole assignment prefix, so a second
			// err.Error() beside it, or any err.Error() in another file, still fails.
			if name == "filters.go" && strings.HasPrefix(strings.TrimSpace(line), errTextAllowance) {
				continue
			}
			sites = append(sites, fmt.Sprintf("%s:%d: %s", name, i+1, strings.TrimSpace(line)))
		}
	}
	for _, site := range sites {
		t.Errorf("%s calls err.Error(); wrap the cause with uerr.WithMessage and render uerr.PageMessage", site)
	}
	// A gate that scanned nothing would pass silently if the working directory
	// ever stopped being the package's own.
	if scanned < 10 {
		t.Fatalf("scanned %d source files, want the whole server package", scanned)
	}
}
