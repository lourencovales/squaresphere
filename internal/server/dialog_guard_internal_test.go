// This file pins the page's open-dialog guard: the counter static/keyboard.js and
// the realtime poller both ask, the attribute every template dialog carries, and
// the swap the poller withholds while a modal is open.
//
// There is no JavaScript runtime in `go test`, so these are source assertions
// over the bytes the server actually serves, plus one walk of the parsed template
// trees. The runtime behaviour — a modal really stopping a key, a poll really
// holding its swap — is browser-only and unproven here; it is recorded as a
// limitation in the ticket.
package server

import (
	"regexp"
	"strings"
	"testing"
	"text/template/parse"

	"git.assilvestrar.club/lourenco/webmail"
	"git.assilvestrar.club/lourenco/webmail/internal/web"
)

// TestDialogGuardScriptServesTheCounter proves static/dialog-guard.js is served,
// loads ahead of its first consumer, and carries the pieces the callers reach for:
// the exported object, the counter behind active()/count(), the count event on
// <body>, and the attribute binding that runs at load and after every swap.
func TestDialogGuardScriptServesTheCounter(t *testing.T) {
	layout := servedScript(t, "/login")
	guard := strings.Index(layout, `src="/static/dialog-guard.js"`)
	if guard < 0 {
		t.Fatalf("the layout does not load /static/dialog-guard.js:\n%s", layout)
	}
	if keyboard := strings.Index(layout, `src="/static/keyboard.js"`); keyboard < 0 || keyboard < guard {
		t.Error("static/dialog-guard.js must load before static/keyboard.js, which asks it on every key")
	}

	body := servedScript(t, "/static/dialog-guard.js")
	for _, want := range []string{
		"window.webmail.dialogs",
		"new Set()",
		"function active(",
		"function count(",
		"function open(",
		"function close(",
		`"webmail:dialog-count"`,
		"document.body.dispatchEvent",
		"[data-dialog-guard]",
		`addEventListener("toggle"`,
		`addEventListener("DOMContentLoaded", sync)`,
		`addEventListener("htmx:after:swap", sync)`,
	} {
		if !strings.Contains(body, want) {
			t.Errorf("dialog-guard.js missing %q", want)
		}
	}

	// The crossing is what consumers key on, and it is announced in both
	// directions: the poller pauses on the way up and re-arms on the way down.
	if !strings.Contains(body, "openDialogs.size === 1") || !strings.Contains(body, "openDialogs.size === 0") {
		t.Error("dialog-guard.js does not dispatch the count event on the zero crossing in both directions")
	}
	// A modal is learned from the events that change it, never by scanning the
	// document on every key: that scan is the defect the ticket names in Aerion.
	for _, banned := range []string{"querySelectorAll(\"dialog[open]\")", "keydown"} {
		if strings.Contains(body, banned) {
			t.Errorf("dialog-guard.js reads the document per key press (%q); the counter must be the state", banned)
		}
	}
}

// TestKeyboardScriptUsesTheDialogGuard proves keyboard.js asks the guard instead
// of testing one dialog itself: the gate runs once per event before the key
// switch, only Esc and `?` pass while a modal is open, and no bespoke
// `dialog[open]` scan is left anywhere in the file.
func TestKeyboardScriptUsesTheDialogGuard(t *testing.T) {
	body := servedKeyboardScript(t)

	// keyboard.js asks the shared counter, and one helper wraps it so the call
	// site reads as the question it is.
	if !strings.Contains(body, "webmail.dialogs") || !strings.Contains(body, "if (dialogsActive()) return true;") {
		t.Fatal("keyboard.js does not consult webmail.dialogs.active()")
	}

	// The bespoke early return is gone: the guard is asked once, for the event,
	// not by each branch for the one dialog it happens to know about.
	if strings.Contains(body, `dialog && dialog.open && key !==`) {
		t.Error("keyboard.js still returns early on the help dialog alone, so another modal gates nothing")
	}
	if strings.Contains(body, "dialog[open]") {
		t.Error("keyboard.js still scans for an open dialog; the counter is the state")
	}

	gate := `if (dialogsActive() && key !== "Escape" && key !== "?") return;`
	gateAt := strings.Index(body, gate)
	if gateAt < 0 {
		t.Fatalf("keyboard.js missing the dialog gate %q", gate)
	}
	switchAt := strings.Index(body, `switch (key) {`)
	if switchAt < 0 {
		t.Fatal("keyboard.js has no key switch")
	}
	if gateAt > switchAt {
		t.Error("the dialog gate must run once before the key switch, not inside it")
	}

	// The gate returns without preventDefault, so a key pressed inside a modal
	// keeps whatever meaning the dialog or the browser gives it.
	if strings.Contains(body[gateAt:switchAt], "preventDefault") {
		t.Error("the dialog gate prevents the default; a key inside a modal must keep its own meaning")
	}

	// Esc still dismisses the help dialog from the ladder's first rung, which is
	// keyed to that dialog and not to any modal.
	esc := keyboardKeyCase(t, body, "Escape")
	if !strings.Contains(esc, "closeHelp();") || !strings.Contains(esc, "helpDialog()") {
		t.Errorf("Esc must still close the help dialog before it moves down the ladder:\n%s", esc)
	}
}

var dialogStartTag = regexp.MustCompile(`(?is)<dialog\b[^>]*>`)

// TestEveryDialogInTemplatesIsGuarded proves every modal the templates render is
// registered with the counter. It walks the parsed template trees rather than the
// rendered page: markup inside an action that never renders is not a dialog, and
// a dialog the parser sees is one the browser can see too.
func TestEveryDialogInTemplatesIsGuarded(t *testing.T) {
	tmpl, err := web.ParseTemplates(webmail.Templates())
	if err != nil {
		t.Fatalf("parse templates: %v", err)
	}

	var found int
	for _, named := range tmpl.Templates() {
		if named.Tree == nil || named.Tree.Root == nil {
			continue
		}
		for _, text := range literalText(named.Tree.Root) {
			for _, tag := range dialogStartTag.FindAllString(text, -1) {
				found++
				if !strings.Contains(tag, "data-dialog-guard") {
					t.Errorf("template %q renders a dialog without data-dialog-guard: %s", named.Name(), tag)
				}
			}
			if unterminatedDialog(text) {
				t.Errorf("template %q splits a <dialog start tag across an action, so it cannot be checked here", named.Name())
			}
		}
	}
	if found == 0 {
		t.Fatal("no <dialog> start tag in any template: the walk found nothing to check")
	}
}

// literalText returns the literal text the template renders outside every action,
// which is where an element's start tag lives.
func literalText(root parse.Node) []string {
	var texts []string
	walkTemplateNode(root, func(node parse.Node) {
		if text, ok := node.(*parse.TextNode); ok {
			texts = append(texts, string(text.Text))
		}
	})
	return texts
}

// walkTemplateNode visits node and every child in document order.
func walkTemplateNode(node parse.Node, visit func(parse.Node)) {
	if node == nil {
		return
	}
	visit(node)
	switch n := node.(type) {
	case *parse.ListNode:
		if n == nil {
			return
		}
		for _, child := range n.Nodes {
			walkTemplateNode(child, visit)
		}
	case *parse.IfNode:
		walkTemplateNode(n.List, visit)
		walkTemplateNode(n.ElseList, visit)
	case *parse.RangeNode:
		walkTemplateNode(n.List, visit)
		walkTemplateNode(n.ElseList, visit)
	case *parse.WithNode:
		walkTemplateNode(n.List, visit)
		walkTemplateNode(n.ElseList, visit)
	}
}

// unterminatedDialog reports whether text opens a <dialog tag that it never
// closes: a template action inside a start tag would hide the attributes from
// this test, so it fails loudly instead of passing vacuously.
func unterminatedDialog(text string) bool {
	at := strings.LastIndex(text, "<dialog")
	if at < 0 {
		return false
	}
	return !strings.Contains(text[at:], ">")
}

// TestRealtimePollerHoldsSwapsWhileADialogIsOpen proves the long poll yields to
// an open modal: it listens for the count, cancels the poller's own swap rather
// than applying it, and re-requests the answer once the count is back to zero.
func TestRealtimePollerHoldsSwapsWhileADialogIsOpen(t *testing.T) {
	if layout := servedScript(t, "/login"); !strings.Contains(layout, `src="/static/realtime.js"`) {
		t.Fatal("the layout does not load /static/realtime.js")
	}

	body := servedScript(t, "/static/realtime.js")
	for _, want := range []string{
		`"webmail:dialog-count"`,
		"dialog-count",
		`"htmx:before:swap"`,
		`"realtime"`,
		"source.id !== POLLER_ID",
		"event.preventDefault()",
		"htmx.ajax(",
		"detail.count === 0",
	} {
		if !strings.Contains(body, want) {
			t.Errorf("realtime.js missing %q", want)
		}
	}

	// The pause is a cancellation with a re-request, never a swap applied under a
	// modal: the cancel has to come before anything re-arms.
	cancelAt := strings.Index(body, "event.preventDefault()")
	rearmAt := strings.Index(body, "function rearm(")
	if cancelAt < 0 || rearmAt < 0 {
		t.Fatal("realtime.js must both cancel the swap and re-request the answer")
	}
	if !strings.Contains(body, "paused = true;") {
		t.Error("realtime.js does not record that the cancelled answer still owes a request")
	}
	if !strings.Contains(body[rearmAt:], "if (!paused") {
		t.Error("rearm() does not wait for a cancelled answer, so a modal with no poll in flight would arm a second")
	}
}
