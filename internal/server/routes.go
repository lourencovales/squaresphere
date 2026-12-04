package server

import (
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"io/fs"
	"net/http"
	"path"
	"strings"
	"sync"
	"time"
)

// assetCache serves files from the embedded static tree with a content-addressed
// validator. A file's ETag is the SHA-256 of its bytes, computed here and
// nowhere else: there is no version string to bump by hand, so the validator
// cannot drift from the file it names. URLs are therefore cacheable but mutable
// (`Cache-Control: no-cache`), and a repeat visit revalidates to a 304 instead
// of re-downloading ~280 KB of CSS and JS.
//
// Content-hashed URLs (/static/<hash>/app.css) would let the assets be immutable
// instead, but the URLs are emitted by templates/base.html, and turning them
// into a template function means teaching internal/web a second function table;
// that is a separate change, so the validator carries the versioning for now.
//
// Text assets are also gzipped on demand. There is no compression middleware in
// this server and no reverse proxy compression is documented (docs/deployment.md
// shows a bare `reverse_proxy`/`proxy_pass`), so compressing here is not a second
// pass over already-compressed bytes.
type assetCache struct {
	static fs.FS
	// files holds one *cachedAsset per name, read once: the embedded tree cannot
	// change under a running process.
	files sync.Map
}

// cachedAsset is one static file with the validators and bodies it is served
// with: the identity ETag, plus the gzipped body and its own ETag (a strong
// validator must differ between representations). Both bodies are held for the
// process lifetime, so a conditional request costs a hash comparison and no
// recompression.
type cachedAsset struct {
	body   []byte
	etag   string
	gzBody []byte
	gzETag string
}

// gzipMinSize is where compressing a static file starts to pay for itself; below
// it the gzip envelope costs more than the saving.
const gzipMinSize = 1024

func newAssetCache(static fs.FS) *assetCache { return &assetCache{static: static} }

// load reads one static file and remembers its hash, gzipped body and ETags.
func (c *assetCache) load(name string) (*cachedAsset, error) {
	if v, ok := c.files.Load(name); ok {
		return v.(*cachedAsset), nil
	}
	body, err := fs.ReadFile(c.static, name)
	if err != nil {
		return nil, err
	}
	a := &cachedAsset{body: body, etag: etagOf(body)}
	if compressible(name) && len(body) >= gzipMinSize {
		var buf bytes.Buffer
		zw, err := gzip.NewWriterLevel(&buf, gzip.BestCompression)
		if err == nil {
			_, err = zw.Write(body)
		}
		if cerr := zw.Close(); err == nil {
			err = cerr
		}
		if err == nil {
			a.gzBody = buf.Bytes()
			a.gzETag = etagOf(a.gzBody)
		}
	}
	c.files.Store(name, a)
	return a, nil
}

// etagOf returns a strong validator for one representation.
func etagOf(body []byte) string {
	sum := sha256.Sum256(body)
	return `"` + hex.EncodeToString(sum[:16]) + `"`
}

// compressible reports whether a name's content type is worth gzipping.
func compressible(name string) bool {
	switch path.Ext(name) {
	case ".css", ".js", ".html", ".json", ".svg", ".webmanifest", ".txt":
		return true
	}
	return false
}

func acceptsGzip(r *http.Request) bool {
	return strings.Contains(r.Header.Get("Accept-Encoding"), "gzip")
}

// serve writes one static file. Headers the caller already set (the worker's
// Service-Worker-Allowed, a narrower Cache-Control) are left alone.
func (c *assetCache) serve(w http.ResponseWriter, r *http.Request, name string) {
	a, err := c.load(name)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	body, etag := a.body, a.etag
	if a.gzBody != nil && acceptsGzip(r) {
		body, etag = a.gzBody, a.gzETag
		w.Header().Set("Content-Encoding", "gzip")
	}
	h := w.Header()
	// The Vary is unconditional: a cache keyed on the URL alone must not hand a
	// gzip body to a client that asked for none.
	h.Add("Vary", "Accept-Encoding")
	if h.Get("Cache-Control") == "" {
		h.Set("Cache-Control", "no-cache")
	}
	h.Set("ETag", etag)
	h.Set("X-Content-Type-Options", "nosniff")
	// ServeContent honours If-None-Match against the ETag set above and answers
	// 304; the mod time is zero because the embedded tree has none.
	http.ServeContent(w, r, name, time.Time{}, bytes.NewReader(body))
}

// staticWriteDeadline bounds one /static/ response absolutely. Every embedded
// asset is a few hundred KiB, so the whole file can be given one deadline rather
// than a per-chunk budget: it overrides the listener's backstop for the cheapest
// path, and a truncated asset is refetched by the browser (the URLs are
// content-addressed and revalidated by ETag), not silently used.
const staticWriteDeadline = 30 * time.Second

// serveStatic is the /static/ handler: the path under the prefix names the file.
func (c *assetCache) serveStatic(w http.ResponseWriter, r *http.Request) {
	name := strings.TrimPrefix(path.Clean(r.URL.Path), "/")
	if name == "" || name == "." || strings.HasPrefix(name, "..") {
		http.NotFound(w, r)
		return
	}
	c.serve(w, r, name)
}

// routeRegistrar is the one method pair registering a route needs. *http.ServeMux
// implements it, so serving passes the mux; a test passes a recorder to learn
// which patterns the server actually registers. The seam exists because
// *http.ServeMux exposes no pattern list, and the CSRF route-table test asserts
// its completeness against what was registered rather than against what
// routes.go's source says.
type routeRegistrar interface {
	Handle(pattern string, handler http.Handler)
	HandleFunc(pattern string, handler func(http.ResponseWriter, *http.Request))
}

// routes registers the HTTP routes on the server's mux.
func (s *Server) routes(static fs.FS) {
	s.registerRoutes(s.mux, static)
}

// registerRoutes registers every route through reg. Paths use the Go 1.22
// method+path patterns so a handler only fires for its method.
func (s *Server) registerRoutes(reg routeRegistrar, static fs.FS) {
	if static != nil {
		assets := newAssetCache(static)
		reg.Handle("GET /static/", http.StripPrefix("/static/", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			// A cheap absolute deadline, set once: see staticWriteDeadline.
			_ = setWriteDeadline(w, staticWriteDeadline)
			assets.serveStatic(w, r)
		})))
		// The service worker must live at the origin root so its scope is the whole
		// app, and the browser fetches the manifest before the user is signed in, so
		// neither route is behind requireAuth (ticket v0.6/01).
		reg.HandleFunc("GET /sw.js", func(w http.ResponseWriter, r *http.Request) {
			h := w.Header()
			h.Set("Content-Type", "text/javascript; charset=utf-8")
			h.Set("Service-Worker-Allowed", "/")
			h.Set("Cache-Control", "no-cache")
			assets.serve(w, r, "sw.js")
		})
		reg.HandleFunc("GET /manifest.webmanifest", func(w http.ResponseWriter, r *http.Request) {
			h := w.Header()
			h.Set("Content-Type", "application/manifest+json")
			h.Set("Cache-Control", "no-cache")
			assets.serve(w, r, "manifest.webmanifest")
		})
	}

	// The root has no page of its own yet; send visitors to the entry page.
	// Health endpoints are unauthenticated by necessity — a probe cannot log in —
	// so they answer with a status code and a constant body only.
	reg.HandleFunc("GET /healthz", s.handleHealthz)
	reg.HandleFunc("GET /readyz", s.handleReadyz)

	reg.HandleFunc("GET /{$}", s.handleIndex)
	reg.HandleFunc("GET /login", s.handleLogin)
	reg.HandleFunc("POST /login", s.handleLoginPost)
	reg.Handle("GET /mail", s.requireAuth(http.HandlerFunc(s.handleMail)))
	reg.Handle("GET /mail/messages", s.requireAuth(http.HandlerFunc(s.handleMailMessages)))
	reg.Handle("GET /mail/message", s.requireAuth(http.HandlerFunc(s.handleMailMessage)))
	reg.Handle("POST /mail/message/images", s.requireAuth(http.HandlerFunc(s.handleMailLoadImages)))
	// The delete control opens a server-rendered confirmation fragment first
	// (ticket v1.2/04); the POST below is unchanged and still does the work.
	reg.Handle("GET /mail/message/delete/confirm", s.requireAuth(http.HandlerFunc(s.handleMailDeleteConfirm)))
	reg.Handle("POST /mail/message/delete", s.requireAuth(http.HandlerFunc(s.handleMailDelete)))
	reg.Handle("POST /mail/message/flag", s.requireAuth(http.HandlerFunc(s.handleMailFlag)))
	// v1.5 ticket 03: the list's action bar. Flag applies immediately; delete
	// renders its confirmation first, like the per-message control above. Ticket
	// 07 adds the batch move, which applies immediately too (D19).
	reg.Handle("POST /mail/bulk/flag", s.requireAuth(http.HandlerFunc(s.handleMailBulkFlag)))
	reg.Handle("GET /mail/bulk/delete/confirm", s.requireAuth(http.HandlerFunc(s.handleMailBulkDeleteConfirm)))
	reg.Handle("POST /mail/bulk/delete", s.requireAuth(http.HandlerFunc(s.handleMailBulkDelete)))
	reg.Handle("POST /mail/bulk/move", s.requireAuth(http.HandlerFunc(s.handleMailBulkMove)))
	// v1.5 ticket 08: the two attention folders. One endpoint serves the message
	// view's Reply Later/Set Aside actions and the list's `l`/`a` shortcuts; it
	// creates the folder on first use and then moves the posted set into it.
	reg.Handle("POST /mail/attention", s.requireAuth(http.HandlerFunc(s.handleMailAttention)))
	// The undo a move's toast offers: one reversible move taken back by the
	// entry's id. Auth-guarded and CSRF-checked like every other write, and an id
	// the stack cannot claim renders the standard error partial.
	reg.Handle("POST /undo/{id}", s.requireAuth(http.HandlerFunc(s.handleMailUndo)))
	// Ticket 08: the message view's RSVP banner (accept/tentative/decline, apply
	// a reply, remove a cancelled event). CSRF-protected like the other writes.
	reg.Handle("POST /mail/invitation", s.requireAuth(http.HandlerFunc(s.handleMailInvitation)))
	reg.Handle("GET /mail/message/part", s.requireAuth(http.HandlerFunc(s.handleMailPart)))
	reg.Handle("GET /compose", s.requireAuth(http.HandlerFunc(s.handleCompose)))
	reg.Handle("POST /compose/draft", s.requireAuth(http.HandlerFunc(s.handleComposeDraft)))
	// v1.6 ticket 02: the saved draft is discoverable, resumable and explicitly
	// discardable. The discard is confirmed before it deletes anything, like the
	// other destructive routes.
	reg.Handle("GET /compose/draft", s.requireAuth(http.HandlerFunc(s.handleComposeDraftNotice)))
	reg.Handle("GET /compose/draft/resume", s.requireAuth(http.HandlerFunc(s.handleComposeDraftResume)))
	reg.Handle("GET /compose/draft/discard/confirm", s.requireAuth(http.HandlerFunc(s.handleComposeDraftDiscardConfirm)))
	reg.Handle("POST /compose/draft/discard", s.requireAuth(http.HandlerFunc(s.handleComposeDraftDiscard)))
	reg.Handle("GET /compose/reply", s.requireAuth(http.HandlerFunc(s.handleComposeReply)))
	reg.Handle("GET /compose/reply-all", s.requireAuth(http.HandlerFunc(s.handleComposeReplyAll)))
	reg.Handle("GET /compose/forward", s.requireAuth(http.HandlerFunc(s.handleComposeForward)))
	reg.Handle("POST /logout", s.requireAuth(http.HandlerFunc(s.handleLogout)))
	reg.Handle("GET /mail/search", s.requireAuth(http.HandlerFunc(s.handleMailSearch)))
	reg.Handle("GET /mail/message/attachment", s.requireAuth(http.HandlerFunc(s.handleMailAttachment)))
	reg.Handle("GET /mail/updates", s.requireAuth(http.HandlerFunc(s.handleMailUpdates)))
	reg.Handle("POST /compose/send", s.requireAuth(http.HandlerFunc(s.handleComposeSend)))

	// Ticket 37: per-user preferences.
	reg.Handle("GET /settings", s.requireAuth(http.HandlerFunc(s.handleSettings)))
	reg.Handle("POST /settings", s.requireAuth(http.HandlerFunc(s.handleSettingsPost)))
	// Tickets 17, 18: send-as identity management from the settings page.
	reg.Handle("POST /settings/identities", s.requireAuth(http.HandlerFunc(s.handleIdentitySave)))
	reg.Handle("GET /settings/identities/delete/confirm", s.requireAuth(http.HandlerFunc(s.handleIdentityDeleteConfirm)))
	reg.Handle("POST /settings/identities/delete", s.requireAuth(http.HandlerFunc(s.handleIdentityDelete)))
	// Ticket 23: the leave warning every external link in a message body points
	// at. GET and no CSRF, because it mutates nothing; rendered as a full page,
	// and it is the sandboxed frame's only way out, so no link skips it.
	reg.Handle("GET /leave", s.requireAuth(http.HandlerFunc(s.handleLeave)))

	// Ticket 16: the CardDAV-backed address book and its compose autocomplete.
	reg.Handle("GET /contacts", s.requireAuth(http.HandlerFunc(s.handleContacts)))
	reg.Handle("GET /contacts/list", s.requireAuth(http.HandlerFunc(s.handleContactList)))
	reg.Handle("GET /contacts/edit", s.requireAuth(http.HandlerFunc(s.handleContactEdit)))
	reg.Handle("POST /contacts/save", s.requireAuth(http.HandlerFunc(s.handleContactSave)))
	reg.Handle("GET /contacts/delete/confirm", s.requireAuth(http.HandlerFunc(s.handleContactDeleteConfirm)))
	reg.Handle("POST /contacts/delete", s.requireAuth(http.HandlerFunc(s.handleContactDelete)))

	// Ticket 09: the CalDAV-backed agenda and its event CRUD. Every write is
	// requireAuth + CSRF, like the other mutation routes.
	reg.Handle("GET /calendar", s.requireAuth(http.HandlerFunc(s.handleCalendar)))
	reg.Handle("GET /calendar/new", s.requireAuth(http.HandlerFunc(s.handleCalendarNew)))
	reg.Handle("GET /calendar/event", s.requireAuth(http.HandlerFunc(s.handleCalendarEvent)))
	reg.Handle("POST /calendar/save", s.requireAuth(http.HandlerFunc(s.handleCalendarSave)))
	reg.Handle("GET /calendar/delete/confirm", s.requireAuth(http.HandlerFunc(s.handleCalendarDeleteConfirm)))
	reg.Handle("POST /calendar/delete", s.requireAuth(http.HandlerFunc(s.handleCalendarDelete)))
	reg.Handle("POST /calendar/visibility", s.requireAuth(http.HandlerFunc(s.handleCalendarVisibility)))

	// Ticket 21: ManageSieve filter editing. Every write is requireAuth + CSRF,
	// like the other mutation routes.
	reg.Handle("GET /filters", s.requireAuth(http.HandlerFunc(s.handleFilters)))
	reg.Handle("GET /filters/script", s.requireAuth(http.HandlerFunc(s.handleFilterScript)))
	reg.Handle("POST /filters/save", s.requireAuth(http.HandlerFunc(s.handleFilterSave)))
	reg.Handle("POST /filters/check", s.requireAuth(http.HandlerFunc(s.handleFilterCheck)))
	reg.Handle("POST /filters/activate", s.requireAuth(http.HandlerFunc(s.handleFilterActivate)))
	reg.Handle("GET /filters/delete/confirm", s.requireAuth(http.HandlerFunc(s.handleFilterDeleteConfirm)))
	reg.Handle("POST /filters/delete", s.requireAuth(http.HandlerFunc(s.handleFilterDelete)))
	reg.Handle("POST /filters/build", s.requireAuth(http.HandlerFunc(s.handleFilterBuild)))
}

// handleIndex redirects the site root to the entry page.
func (s *Server) handleIndex(w http.ResponseWriter, r *http.Request) {
	http.Redirect(w, r, "/login", http.StatusSeeOther)
}
