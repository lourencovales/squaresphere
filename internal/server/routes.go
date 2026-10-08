package server

import (
	"io/fs"
	"net/http"
)

// routes registers the HTTP routes. Paths use the Go 1.22 method+path patterns
// so a handler only fires for its method.
func (s *Server) routes(static fs.FS) {
	if static != nil {
		s.mux.Handle("GET /static/", http.StripPrefix("/static/", http.FileServerFS(static)))
	}

	// The root has no page of its own yet; send visitors to the entry page.
	s.mux.HandleFunc("GET /{$}", s.handleIndex)
	s.mux.HandleFunc("GET /login", s.handleLogin)
}

// handleIndex redirects the site root to the entry page.
func (s *Server) handleIndex(w http.ResponseWriter, r *http.Request) {
	http.Redirect(w, r, "/login", http.StatusSeeOther)
}

// handleLogin renders the placeholder login page. Ticket 09 replaces the
// placeholder with real authentication; the render seam is the same.
func (s *Server) handleLogin(w http.ResponseWriter, r *http.Request) {
	if err := s.render.Render(w, r, "login", nil); err != nil {
		s.logger.ErrorContext(r.Context(), "render login page",
			"request_id", RequestID(r.Context()), "error", err)
		http.Error(w, "internal server error", http.StatusInternalServerError)
	}
}
