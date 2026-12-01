package server

import (
	"bytes"
	"io/fs"
	"net/http"
	"time"
)

// serveAsset serves one file from the embedded static tree, for files that must
// be reachable at the origin root (/sw.js, the manifest). The caller sets the
// content type and any cache headers.
func serveAsset(w http.ResponseWriter, r *http.Request, static fs.FS, name string) {
	data, err := fs.ReadFile(static, name)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	http.ServeContent(w, r, name, time.Time{}, bytes.NewReader(data))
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
		reg.Handle("GET /static/", http.StripPrefix("/static/", http.FileServerFS(static)))
		// The service worker must live at the origin root so its scope is the whole
		// app, and the browser fetches the manifest before the user is signed in, so
		// neither route is behind requireAuth (ticket v0.6/01).
		reg.HandleFunc("GET /sw.js", func(w http.ResponseWriter, r *http.Request) {
			h := w.Header()
			h.Set("Content-Type", "text/javascript; charset=utf-8")
			h.Set("Service-Worker-Allowed", "/")
			h.Set("Cache-Control", "no-cache")
			serveAsset(w, r, static, "sw.js")
		})
		reg.HandleFunc("GET /manifest.webmanifest", func(w http.ResponseWriter, r *http.Request) {
			h := w.Header()
			h.Set("Content-Type", "application/manifest+json")
			h.Set("Cache-Control", "no-cache")
			serveAsset(w, r, static, "manifest.webmanifest")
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

	// Ticket 37: per-user preferences and the keyboard-shortcut help surface.
	reg.Handle("GET /settings", s.requireAuth(http.HandlerFunc(s.handleSettings)))
	reg.Handle("POST /settings", s.requireAuth(http.HandlerFunc(s.handleSettingsPost)))
	// Tickets 17, 18: send-as identity management from the settings page.
	reg.Handle("POST /settings/identities", s.requireAuth(http.HandlerFunc(s.handleIdentitySave)))
	reg.Handle("GET /settings/identities/delete/confirm", s.requireAuth(http.HandlerFunc(s.handleIdentityDeleteConfirm)))
	reg.Handle("POST /settings/identities/delete", s.requireAuth(http.HandlerFunc(s.handleIdentityDelete)))
	reg.Handle("GET /help", s.requireAuth(http.HandlerFunc(s.handleHelp)))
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
