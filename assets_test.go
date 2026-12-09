package squaresphere

import (
	"io/fs"
	"testing"
)

// TestTemplatesAndStaticAreEmbedded proves the module root really carries the
// assets the binary serves. It is the one thing this package does, and nothing
// else exercised it: a broken //go:embed path, or assets moved out of the
// module root, would otherwise fail only at runtime.
func TestTemplatesAndStaticAreEmbedded(t *testing.T) {
	templates := Templates()
	if _, err := fs.Stat(templates, "base.html"); err != nil {
		t.Errorf("Templates has no base.html: %v", err)
	}
	if _, err := fs.Stat(templates, "partials"); err != nil {
		t.Errorf("Templates has no partials/ directory: %v", err)
	}

	static := Static()
	for _, name := range []string{"htmx.min.js", "app.css", "sw.js"} {
		if _, err := fs.Stat(static, name); err != nil {
			t.Errorf("Static has no %s: %v", name, err)
		}
	}
}
