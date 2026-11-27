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
//
// Two rules the dispatcher keeps are written here because the table and the
// dispatcher are maintained apart and neither may drift from the other:
//
//   - Esc is a ladder, and order is its whole point: the help dialog goes
//     first, then the open message, then the selection, then the browser's own
//     meaning. Each rung dismisses only what is on top, so closing the message
//     leaves the checked rows alone — a checked row and an open message are
//     different intentions.
//   - The destructive keys — d, and the reply/forward pair r/f — refuse to fire
//     while a dialog or the composer owns the surface. They are not prevented
//     either, so the key keeps whatever meaning the browser gives it there.
//     Ordinary navigation and the non-destructive keys keep working.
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
	{Keys: "Esc", Action: "Escape ladder: close this help, then the open message, then the selection", Group: ShortcutGroupBulk},
	{Keys: "d / r / f", Action: "Destructive keys are refused while a dialog or the composer is open", Group: ShortcutGroupBulk},
}
