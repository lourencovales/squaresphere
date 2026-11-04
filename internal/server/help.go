package server

import (
	"net/http"
)

// shortcut is one keyboard binding documented in the help surface. Keys is the
// human-readable key list; the JS in static/keyboard.js implements each Action.
// Group is the heading the help table files the binding under.
type shortcut struct {
	Keys   string
	Action string
	Group  string
}

// The four groups the help table sorts its bindings into, in the order the
// table renders them: keys that move around the mailbox, keys that act on the
// opened message, whole-app commands, and the list selection.
const (
	shortcutGroupNavigation = "Navigation"
	shortcutGroupReading    = "Reading"
	shortcutGroupActions    = "Actions"
	shortcutGroupBulk       = "Bulk"
)

// keyboardShortcuts is the single source of truth for the shortcuts the help
// page and the mail page's help dialog document and static/keyboard.js
// dispatches. It is ordered by Group: the table renders a heading whenever the
// group changes, so a row whose group differs from its predecessor opens a new
// section.
var keyboardShortcuts = []shortcut{
	{Keys: "j", Action: "Select the next message in the list", Group: shortcutGroupNavigation},
	{Keys: "k", Action: "Select the previous message in the list", Group: shortcutGroupNavigation},
	{Keys: "o / Enter", Action: "Open the selected message", Group: shortcutGroupNavigation},
	{Keys: "/", Action: "Focus the quick filter for this folder", Group: shortcutGroupNavigation},
	{Keys: "Ctrl+K", Action: "Open the search page", Group: shortcutGroupNavigation},
	{Keys: "r", Action: "Reply to the opened message", Group: shortcutGroupReading},
	{Keys: "f", Action: "Forward the opened message", Group: shortcutGroupReading},
	{Keys: "s", Action: "Toggle the flag (star) on the opened message", Group: shortcutGroupReading},
	{Keys: "d", Action: "Delete the opened message", Group: shortcutGroupActions},
	{Keys: "l", Action: "Move to Reply Later: the selected messages, or the opened message", Group: shortcutGroupActions},
	{Keys: "a", Action: "Move to Set Aside: the selected messages, or the opened message", Group: shortcutGroupActions},
	{Keys: "?", Action: "Show or hide this shortcut help", Group: shortcutGroupActions},
	{Keys: "x", Action: "Select or deselect the current message", Group: shortcutGroupBulk},
	{Keys: ";", Action: "Focus the action bar for the selected messages", Group: shortcutGroupBulk},
	{Keys: "Esc", Action: "Close this help, or clear the selection", Group: shortcutGroupBulk},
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
		s.renderError(w, r, http.StatusInternalServerError, "")
	}
}
