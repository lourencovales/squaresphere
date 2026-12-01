package server

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/mail"
	"os"
	"regexp"
	"slices"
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

// errTextCall matches a call to Error() on any identifier, not on the literal
// name err. The gate used to match `err.Error()` alone, so a helper that
// returned a cause's own text under another name — invitationFailure's `inv` or
// a compiler's `cause` — assigned nothing the narrower rule saw and slipped
// past it, which is how the errStaleInvitation site below stayed unflagged.
var errTextCall = regexp.MustCompile(`\b[A-Za-z_][A-Za-z0-9_]*\.Error\(\)`)

// errTextException is one place this package deliberately renders an error's own
// words, and why. It is matched by the file and the whole trimmed source line,
// so a second Error() call on that line, a moved line, or any call in another
// file still fails the gate.
type errTextException struct {
	file string
	line string
	why  string
}

// errTextExceptions are recorded here rather than beside their sites because
// two of the three files belong to other tickets this phase, and because a gate
// whose exceptions live next to the code it forbids is one edit away from
// allowing them silently.
var errTextExceptions = []errTextException{
	{
		file: "filters.go",
		line: `page.Error = "The rules builder could not generate Sieve: " + err.Error()`,
		why:  "the Sieve compiler's own message is what tells the user which line of their script did not compile, so it is rendered verbatim instead of a safe sentence",
	},
	{
		file: "invitation.go",
		line: `return uerr.WithMessage(errStaleInvitation, errStaleInvitation.Error())`,
		why:  "errStaleInvitation is a sentinel this package writes, so its text is fixed here and carries no wording from outside; the call exists to wrap a known message, not to surface an unvouched cause",
	},
	{
		file: "message.go",
		line: `view.ParseErrors = append(view.ParseErrors, e.Error())`,
		why:  "a per-part parse error is the diagnostic the message view exists to show — the parser's own wording is the useful part — and it is bounded to the message being read",
	},
}

// TestServerSourceNeverRendersRawErrorText is the source gate for the typed
// error taxonomy: no source file in this package may call Error() on an error at
// all. A handler renders uerr.PageMessage instead, which shows only text wrapped
// by uerr.WithMessage or the generic fallback, so an error nobody vouched for
// cannot reach a page.
//
// The gate forbids the call rather than the assignment shape it used to match: a
// helper that returns err.Error() and is rendered by its caller (invitation.go's
// invitationFailure before ticket 08) assigned nothing and so slipped past the
// narrower rule. It matches the literal receiver err no longer either: any
// identifier before .Error() is caught, and only the three recorded exceptions
// above are allowed, each by its whole source line.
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
			if !errTextCall.MatchString(line) {
				continue
			}
			if slices.ContainsFunc(errTextExceptions, func(e errTextException) bool {
				return e.file == name && e.line == strings.TrimSpace(line)
			}) {
				continue
			}
			sites = append(sites, fmt.Sprintf("%s:%d: %s", name, i+1, strings.TrimSpace(line)))
		}
	}
	for _, site := range sites {
		t.Errorf("%s renders an error's own text; wrap the cause with uerr.WithMessage and render uerr.PageMessage, or record the site in errTextExceptions", site)
	}
	// A gate that scanned nothing would pass silently if the working directory
	// ever stopped being the package's own.
	if scanned < 10 {
		t.Fatalf("scanned %d source files, want the whole server package", scanned)
	}
}
