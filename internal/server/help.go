package server

import (
	"net/http"

	"git.assilvestrar.club/lourenco/webmail/internal/web"
)

// shortcut is one row of the help surface's table — the web package's
// KeyboardShortcuts, aliased so the page model keeps its local name.
type shortcut = web.Shortcut

// keyboardShortcuts is the single source of truth for the shortcuts the help
// page documents; it lives in internal/web (see web.KeyboardShortcuts) so the
// base layout's help dialog can render it on every page.
var keyboardShortcuts = web.KeyboardShortcuts

// helpPage is the help template's view model.
type helpPage struct {
	CSRFToken string
	Shortcuts []shortcut
}

// handleHelp renders the keyboard-shortcut help surface.
func (s *Server) handleHelp(w http.ResponseWriter, r *http.Request) {
	user, ok := UserFromContext(r.Context())
	if !ok {
		http.Redirect(w, r, "/login", http.StatusSeeOther)
		return
	}
	if err := s.render.Render(w, r, "help", helpPage{
		CSRFToken: user.CSRFToken,
		Shortcuts: keyboardShortcuts,
	}); err != nil {
		s.logger.ErrorContext(r.Context(), "render help page",
			"request_id", RequestID(r.Context()), "error", err)
		s.renderError(w, r, http.StatusInternalServerError, "")
	}
}
