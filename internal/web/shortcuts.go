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
// Three rules the dispatcher keeps are written here because the table and the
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
//   - A mail action has three candidate targets and one order. (1) The checked
//     rows win: when any row is checked the action applies to exactly that set,
//     even when the keyboard cursor sits on another row. (2) With nothing checked
//     the action belongs to the row the cursor is on. (3) The opened message is
//     never added to that set and never substituted for it: it is a separate
//     surface with controls of its own, and the checked set has a posting form
//     only where the list is rendered, so with a message open the message's own
//     controls are the only target there is. static/keyboard.js resolves (1) and
//     (3) in one helper, actionTarget, and never falls back from a checked set to
//     a message; rule (2) is not wired yet, because the list renders no per-row
//     action control, so the list's actions are the ones its action bar carries
//     (Delete, Flag, Unflag, Reply Later, Set Aside). The keyboard-shortcuts
//     template renders the same note above the table.
//
// This table and the dispatcher are compared by
// TestShortcutTableCoversTheDispatcher (internal/server/shortcut_coverage_internal_test.go):
// it derives the keys static/keyboard.js handles from the switch's case labels
// and this table's keys from the rows below, and fails in both directions. A key
// added to either side alone is therefore a test failure, not an undocumented
// binding or a help row that promises a dead key.
var KeyboardShortcuts = []Shortcut{
	{Keys: "j", Action: "Select the next message in the list, or open the next message while one is read", Group: ShortcutGroupNavigation},
	{Keys: "k", Action: "Select the previous message in the list, or open the previous message while one is read", Group: ShortcutGroupNavigation},
	{Keys: "o / Enter", Action: "Open the selected message", Group: ShortcutGroupNavigation},
	{Keys: "/", Action: "Open the search page, scoped to the folder you are in", Group: ShortcutGroupNavigation},
	{Keys: "Ctrl+K", Action: "Open the search page", Group: ShortcutGroupNavigation},
	{Keys: "r", Action: "Reply to the opened message", Group: ShortcutGroupReading},
	{Keys: "f", Action: "Forward the opened message", Group: ShortcutGroupReading},
	{Keys: "s", Action: "Toggle the flag (star) on the opened message", Group: ShortcutGroupReading},
	{Keys: "d", Action: "Delete the checked messages, else the opened message", Group: ShortcutGroupActions},
	{Keys: "l", Action: "Move to Reply Later: the checked messages, else the opened message", Group: ShortcutGroupActions},
	{Keys: "a", Action: "Move to Set Aside: the checked messages, else the opened message", Group: ShortcutGroupActions},
	{Keys: "?", Action: "Show or hide this shortcut help", Group: ShortcutGroupActions},
	{Keys: "x", Action: "Select or deselect the current message", Group: ShortcutGroupBulk},
	{Keys: ";", Action: "Focus the action bar for the selected messages", Group: ShortcutGroupBulk},
	{Keys: "Esc", Action: "Escape ladder: close this help, then the open message, then the selection", Group: ShortcutGroupBulk},
	{Keys: "d / r / f", Action: "Destructive keys are refused while a dialog or the composer is open", Group: ShortcutGroupBulk},
}
