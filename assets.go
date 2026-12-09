// Package squaresphere is the module root. It exists only to embed the HTML
// templates and static assets that live next to it: //go:embed paths may not
// escape the package directory, so the templates/ and static/ directories
// cannot be embedded from internal/web or internal/server.
package squaresphere

import (
	"embed"
	"io/fs"
)

//go:embed templates static
var assets embed.FS

// Templates returns the embedded templates/ directory: base.html at the root
// and page fragments under partials/.
func Templates() fs.FS { return mustSub(assets, "templates") }

// Static returns the embedded static/ directory of vendored browser assets
// (htmx, and later app CSS/JS).
func Static() fs.FS { return mustSub(assets, "static") }

// mustSub roots an embedded tree at dir. It can only fail if dir is absent,
// which the //go:embed directive above makes impossible at build time.
func mustSub(f embed.FS, dir string) fs.FS {
	sub, err := fs.Sub(f, dir)
	if err != nil {
		panic(err)
	}
	return sub
}
