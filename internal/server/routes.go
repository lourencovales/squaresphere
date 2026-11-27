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

// routes registers the HTTP routes. Paths use the Go 1.22 method+path patterns
// so a handler only fires for its method.
func (s *Server) routes(static fs.FS) {
	if static != nil {
		s.mux.Handle("GET /static/", http.StripPrefix("/static/", http.FileServerFS(static)))
		// The service worker must live at the origin root so its scope is the whole
		// app, and the browser fetches the manifest before the user is signed in, so
		// neither route is behind requireAuth (ticket v0.6/01).
		s.mux.HandleFunc("GET /sw.js", func(w http.ResponseWriter, r *http.Request) {
			h := w.Header()
			h.Set("Content-Type", "text/javascript; charset=utf-8")
			h.Set("Service-Worker-Allowed", "/")
			h.Set("Cache-Control", "no-cache")
			serveAsset(w, r, static, "sw.js")
		})
		s.mux.HandleFunc("GET /manifest.webmanifest", func(w http.ResponseWriter, r *http.Request) {
			h := w.Header()
			h.Set("Content-Type", "application/manifest+json")
			h.Set("Cache-Control", "no-cache")
			serveAsset(w, r, static, "manifest.webmanifest")
		})
	}

	// The root has no page of its own yet; send visitors to the entry page.
	// Health endpoints are unauthenticated by necessity — a probe cannot log in —
	// so they answer with a status code and a constant body only.
	s.mux.HandleFunc("GET /healthz", s.handleHealthz)
	s.mux.HandleFunc("GET /readyz", s.handleReadyz)

	s.mux.HandleFunc("GET /{$}", s.handleIndex)
	s.mux.HandleFunc("GET /login", s.handleLogin)
	s.mux.HandleFunc("POST /login", s.handleLoginPost)
	s.mux.Handle("GET /mail", s.requireAuth(http.HandlerFunc(s.handleMail)))
	s.mux.Handle("GET /mail/messages", s.requireAuth(http.HandlerFunc(s.handleMailMessages)))
	s.mux.Handle("GET /mail/message", s.requireAuth(http.HandlerFunc(s.handleMailMessage)))
	s.mux.Handle("POST /mail/message/images", s.requireAuth(http.HandlerFunc(s.handleMailLoadImages)))
	// The delete control opens a server-rendered confirmation fragment first
	// (ticket v1.2/04); the POST below is unchanged and still does the work.
	s.mux.Handle("GET /mail/message/delete/confirm", s.requireAuth(http.HandlerFunc(s.handleMailDeleteConfirm)))
	s.mux.Handle("POST /mail/message/delete", s.requireAuth(http.HandlerFunc(s.handleMailDelete)))
	s.mux.Handle("POST /mail/message/flag", s.requireAuth(http.HandlerFunc(s.handleMailFlag)))
	// v1.5 ticket 03: the list's action bar. Flag applies immediately; delete
	// renders its confirmation first, like the per-message control above. Ticket
	// 07 adds the batch move, which applies immediately too (D19).
	s.mux.Handle("POST /mail/bulk/flag", s.requireAuth(http.HandlerFunc(s.handleMailBulkFlag)))
	s.mux.Handle("GET /mail/bulk/delete/confirm", s.requireAuth(http.HandlerFunc(s.handleMailBulkDeleteConfirm)))
	s.mux.Handle("POST /mail/bulk/delete", s.requireAuth(http.HandlerFunc(s.handleMailBulkDelete)))
	s.mux.Handle("POST /mail/bulk/move", s.requireAuth(http.HandlerFunc(s.handleMailBulkMove)))
	// v1.5 ticket 08: the two attention folders. One endpoint serves the message
	// view's Reply Later/Set Aside actions and the list's `l`/`a` shortcuts; it
	// creates the folder on first use and then moves the posted set into it.
	s.mux.Handle("POST /mail/attention", s.requireAuth(http.HandlerFunc(s.handleMailAttention)))
	// The undo a move's toast offers: one reversible move taken back by the
	// entry's id. Auth-guarded and CSRF-checked like every other write, and an id
	// the stack cannot claim renders the standard error partial.
	s.mux.Handle("POST /undo/{id}", s.requireAuth(http.HandlerFunc(s.handleMailUndo)))
	// Ticket 08: the message view's RSVP banner (accept/tentative/decline, apply
	// a reply, remove a cancelled event). CSRF-protected like the other writes.
	s.mux.Handle("POST /mail/invitation", s.requireAuth(http.HandlerFunc(s.handleMailInvitation)))
	s.mux.Handle("GET /mail/message/part", s.requireAuth(http.HandlerFunc(s.handleMailPart)))
	s.mux.Handle("GET /compose", s.requireAuth(http.HandlerFunc(s.handleCompose)))
	s.mux.Handle("POST /compose/draft", s.requireAuth(http.HandlerFunc(s.handleComposeDraft)))
	// v1.6 ticket 02: the saved draft is discoverable, resumable and explicitly
	// discardable. The discard is confirmed before it deletes anything, like the
	// other destructive routes.
	s.mux.Handle("GET /compose/draft", s.requireAuth(http.HandlerFunc(s.handleComposeDraftNotice)))
	s.mux.Handle("GET /compose/draft/resume", s.requireAuth(http.HandlerFunc(s.handleComposeDraftResume)))
	s.mux.Handle("GET /compose/draft/discard/confirm", s.requireAuth(http.HandlerFunc(s.handleComposeDraftDiscardConfirm)))
	s.mux.Handle("POST /compose/draft/discard", s.requireAuth(http.HandlerFunc(s.handleComposeDraftDiscard)))
	s.mux.Handle("GET /compose/reply", s.requireAuth(http.HandlerFunc(s.handleComposeReply)))
	s.mux.Handle("GET /compose/reply-all", s.requireAuth(http.HandlerFunc(s.handleComposeReplyAll)))
	s.mux.Handle("GET /compose/forward", s.requireAuth(http.HandlerFunc(s.handleComposeForward)))
	s.mux.Handle("POST /logout", s.requireAuth(http.HandlerFunc(s.handleLogout)))
	s.mux.Handle("GET /mail/search", s.requireAuth(http.HandlerFunc(s.handleMailSearch)))
	s.mux.Handle("GET /mail/message/attachment", s.requireAuth(http.HandlerFunc(s.handleMailAttachment)))
	s.mux.Handle("GET /mail/updates", s.requireAuth(http.HandlerFunc(s.handleMailUpdates)))
	s.mux.Handle("POST /compose/send", s.requireAuth(http.HandlerFunc(s.handleComposeSend)))

	// Ticket 37: per-user preferences and the keyboard-shortcut help surface.
	s.mux.Handle("GET /settings", s.requireAuth(http.HandlerFunc(s.handleSettings)))
	s.mux.Handle("POST /settings", s.requireAuth(http.HandlerFunc(s.handleSettingsPost)))
	// Tickets 17, 18: send-as identity management from the settings page.
	s.mux.Handle("POST /settings/identities", s.requireAuth(http.HandlerFunc(s.handleIdentitySave)))
	s.mux.Handle("GET /settings/identities/delete/confirm", s.requireAuth(http.HandlerFunc(s.handleIdentityDeleteConfirm)))
	s.mux.Handle("POST /settings/identities/delete", s.requireAuth(http.HandlerFunc(s.handleIdentityDelete)))
	s.mux.Handle("GET /help", s.requireAuth(http.HandlerFunc(s.handleHelp)))
	// Ticket 23: the leave warning every external link in a message body points
	// at. GET and no CSRF, because it mutates nothing; rendered as a full page,
	// and it is the sandboxed frame's only way out, so no link skips it.
	s.mux.Handle("GET /leave", s.requireAuth(http.HandlerFunc(s.handleLeave)))

	// Ticket 16: the CardDAV-backed address book and its compose autocomplete.
	s.mux.Handle("GET /contacts", s.requireAuth(http.HandlerFunc(s.handleContacts)))
	s.mux.Handle("GET /contacts/list", s.requireAuth(http.HandlerFunc(s.handleContactList)))
	s.mux.Handle("GET /contacts/edit", s.requireAuth(http.HandlerFunc(s.handleContactEdit)))
	s.mux.Handle("POST /contacts/save", s.requireAuth(http.HandlerFunc(s.handleContactSave)))
	s.mux.Handle("GET /contacts/delete/confirm", s.requireAuth(http.HandlerFunc(s.handleContactDeleteConfirm)))
	s.mux.Handle("POST /contacts/delete", s.requireAuth(http.HandlerFunc(s.handleContactDelete)))

	// Ticket 09: the CalDAV-backed agenda and its event CRUD. Every write is
	// requireAuth + CSRF, like the other mutation routes.
	s.mux.Handle("GET /calendar", s.requireAuth(http.HandlerFunc(s.handleCalendar)))
	s.mux.Handle("GET /calendar/new", s.requireAuth(http.HandlerFunc(s.handleCalendarNew)))
	s.mux.Handle("GET /calendar/event", s.requireAuth(http.HandlerFunc(s.handleCalendarEvent)))
	s.mux.Handle("POST /calendar/save", s.requireAuth(http.HandlerFunc(s.handleCalendarSave)))
	s.mux.Handle("GET /calendar/delete/confirm", s.requireAuth(http.HandlerFunc(s.handleCalendarDeleteConfirm)))
	s.mux.Handle("POST /calendar/delete", s.requireAuth(http.HandlerFunc(s.handleCalendarDelete)))
	s.mux.Handle("POST /calendar/visibility", s.requireAuth(http.HandlerFunc(s.handleCalendarVisibility)))

	// Ticket 21: ManageSieve filter editing. Every write is requireAuth + CSRF,
	// like the other mutation routes.
	s.mux.Handle("GET /filters", s.requireAuth(http.HandlerFunc(s.handleFilters)))
	s.mux.Handle("GET /filters/script", s.requireAuth(http.HandlerFunc(s.handleFilterScript)))
	s.mux.Handle("POST /filters/save", s.requireAuth(http.HandlerFunc(s.handleFilterSave)))
	s.mux.Handle("POST /filters/check", s.requireAuth(http.HandlerFunc(s.handleFilterCheck)))
	s.mux.Handle("POST /filters/activate", s.requireAuth(http.HandlerFunc(s.handleFilterActivate)))
	s.mux.Handle("GET /filters/delete/confirm", s.requireAuth(http.HandlerFunc(s.handleFilterDeleteConfirm)))
	s.mux.Handle("POST /filters/delete", s.requireAuth(http.HandlerFunc(s.handleFilterDelete)))
	s.mux.Handle("POST /filters/build", s.requireAuth(http.HandlerFunc(s.handleFilterBuild)))
}

// handleIndex redirects the site root to the entry page.
func (s *Server) handleIndex(w http.ResponseWriter, r *http.Request) {
	http.Redirect(w, r, "/login", http.StatusSeeOther)
}
