package server

import "git.assilvestrar.club/lourenco/squaresphere/internal/web"

// shortcut is one row of the keyboard map — the web package's Shortcut, aliased
// so the page models keep their local name.
type shortcut = web.Shortcut

// keyboardShortcuts is the single source of truth for the bindings the app
// documents; it lives in internal/web (see web.KeyboardShortcuts) so the base
// layout's help dialog can render it on every page.
var keyboardShortcuts = web.KeyboardShortcuts
