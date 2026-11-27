package server

import (
	"net/http"
	"net/http/httptest"
	"net/mail"
	"os"
	"regexp"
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

// pageErrorAssignment matches an assignment of err.Error() into text the page
// renders: a page error field, including the two-value form that names the
// errored input (page.Error, page.ErrorField = err.Error(), "compose-to"), or a
// form-field message built straight from the error.
var pageErrorAssignment = regexp.MustCompile(`(\.Error\b[^=\n]*=|Message:)\s*err\.Error\(\)`)

// TestServerSourceNeverRendersRawErrorText is the source gate for the typed
// error taxonomy: no handler may put err.Error() straight into rendered page
// text. A handler renders uerr.PageMessage instead, which shows only text
// wrapped by uerr.WithMessage or the generic fallback, so an error nobody
// vouched for cannot reach a page.
//
// There are no exceptions. Every site this gate once found — compose.go's
// recipient and attachment paths, calendar.go's save and delete paths,
// contacts.go's contact form, settings.go's preferences and identity forms —
// now wraps the cause with a safe sentence where the cause is known.
func TestServerSourceNeverRendersRawErrorText(t *testing.T) {
	entries, err := os.ReadDir(".")
	if err != nil {
		t.Fatalf("read package directory: %v", err)
	}
	var scanned int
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
			if pageErrorAssignment.MatchString(line) {
				t.Errorf("%s:%d assigns err.Error() to a page error; wrap it with uerr.WithMessage and render uerr.PageMessage: %s",
					name, i+1, strings.TrimSpace(line))
			}
		}
	}
	// A gate that scanned nothing would pass silently if the working directory
	// ever stopped being the package's own.
	if scanned < 10 {
		t.Fatalf("scanned %d source files, want the whole server package", scanned)
	}
}
