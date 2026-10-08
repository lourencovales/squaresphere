package server

import (
	"net/http"
)

// shortcut is one keyboard binding documented in the help surface. Keys is the
// human-readable key list; the JS in static/keyboard.js implements each Action.
type shortcut struct {
	Keys   string
	Action string
}

// keyboardShortcuts is the single source of truth for the shortcuts the help
// page documents and static/keyboard.js dispatches.
var keyboardShortcuts = []shortcut{
	{Keys: "j", Action: "Select the next message in the list"},
	{Keys: "k", Action: "Select the previous message in the list"},
	{Keys: "o / Enter", Action: "Open the selected message"},
	{Keys: "r", Action: "Reply to the opened message"},
	{Keys: "d", Action: "Delete the opened message (planned)"},
	{Keys: "f", Action: "Forward the opened message"},
	{Keys: "s", Action: "Toggle the flag (star) on the opened message (planned)"},
	{Keys: "?", Action: "Show or hide this shortcut help"},
}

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
		http.Error(w, "internal server error", http.StatusInternalServerError)
	}
}
