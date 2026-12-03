package dav

import (
	"errors"
	"testing"
)

// TestValidateResourcePathRejectsOutsideTheCollection covers M1: go-webdav
// resolves a leading-slash resource path against the configured DAV host, so a
// path the caller supplied must be proven to live inside the user's own
// collection before the DAV client sees it. Anything else would address another
// principal's resources on the shared server.
func TestValidateResourcePathRejectsOutsideTheCollection(t *testing.T) {
	collections := []string{"/alice/contacts/", "/alice/calendar"}

	rejected := map[string]string{
		"sibling principal":         "/bob/contacts/uid-1.vcf",
		"parent of the collection":  "/alice/uid-1.vcf",
		"traversal out":             "/alice/contacts/../calendar/uid-1.ics",
		"percent-encoded traversal": "/alice/contacts/%2e%2e%2fcalendar%2fuid-1.ics",
		"encoded slash":             "/alice%2fcontacts%2f..%2fother%2fuid-1.vcf",
		"prefix-only sibling":       "/alice/contactsuid-1.vcf",
	}
	for name, path := range rejected {
		if err := ValidateResourcePath(collections, path); !errors.Is(err, ErrResourcePathOutsideCollection) {
			t.Errorf("%s: ValidateResourcePath(%q) = %v, want a rejection", name, path, err)
		}
	}

	accepted := []string{
		"/alice/contacts/uid-1.vcf",
		"/alice/calendar/uid-1.ics",
		// A collection path with a trailing slash resolves to the collection
		// itself, not a resource; the callers pass resources, but the check must
		// not reject a name it did not resolve.
		"/alice/contacts/sub/uid-1.vcf",
	}
	for _, path := range accepted {
		if err := ValidateResourcePath(collections, path); err != nil {
			t.Errorf("ValidateResourcePath(%q) = %v, want nil", path, err)
		}
	}

	if err := ValidateResourcePath(collections, ""); err == nil {
		t.Error("ValidateResourcePath(\"\") = nil, want an error")
	}
}
