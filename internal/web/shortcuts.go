package web

// Shortcut is one keyboard binding documented in the help surface. Keys is
// the human-readable key list; the JS in static/keyboard.js implements each
// Action. Group is the heading the help table files the binding under.
type Shortcut struct {
	Keys   string
	Action string
	Group  string
}

// The four groups the help table sorts its bindings into, in the order the
// table renders them: keys that move around the mailbox, keys that act on the
// opened message, whole-app commands, and the list selection.
const (
	ShortcutGroupNavigation = "Navigation"
	ShortcutGroupReading    = "Reading"
	ShortcutGroupActions    = "Actions"
	ShortcutGroupBulk       = "Bulk"
)

// KeyboardShortcuts is the single source of truth for the shortcuts the help
// page and the base layout's help dialog document and static/keyboard.js
// dispatches. It lives here, beside the renderer, so the layout can reach it
// through a template function on every page — the dialog no longer belongs to
// the mail page alone, because the mode bar's `?` hint is a promise that the
// key works wherever it is drawn. It is ordered by Group: the table renders a
// heading whenever the group changes, so a row whose group differs from its
// predecessor opens a new section.
var KeyboardShortcuts = []Shortcut{
	{Keys: "j", Action: "Select the next message in the list", Group: ShortcutGroupNavigation},
	{Keys: "k", Action: "Select the previous message in the list", Group: ShortcutGroupNavigation},
	{Keys: "o / Enter", Action: "Open the selected message", Group: ShortcutGroupNavigation},
	{Keys: "/", Action: "Focus the quick filter for this folder", Group: ShortcutGroupNavigation},
	{Keys: "Ctrl+K", Action: "Open the search page", Group: ShortcutGroupNavigation},
	{Keys: "r", Action: "Reply to the opened message", Group: ShortcutGroupReading},
	{Keys: "f", Action: "Forward the opened message", Group: ShortcutGroupReading},
	{Keys: "s", Action: "Toggle the flag (star) on the opened message", Group: ShortcutGroupReading},
	{Keys: "d", Action: "Delete the opened message", Group: ShortcutGroupActions},
	{Keys: "l", Action: "Move to Reply Later: the selected messages, or the opened message", Group: ShortcutGroupActions},
	{Keys: "a", Action: "Move to Set Aside: the selected messages, or the opened message", Group: ShortcutGroupActions},
	{Keys: "?", Action: "Show or hide this shortcut help", Group: ShortcutGroupActions},
	{Keys: "x", Action: "Select or deselect the current message", Group: ShortcutGroupBulk},
	{Keys: ";", Action: "Focus the action bar for the selected messages", Group: ShortcutGroupBulk},
	{Keys: "Esc", Action: "Close this help, or clear the selection", Group: ShortcutGroupBulk},
}
