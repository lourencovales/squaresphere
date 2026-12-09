package server_test

import (
	"strconv"
	"strings"
	"testing"
	"time"

	"git.assilvestrar.club/lourenco/squaresphere/internal/undo"
)

// TestAppCSSDrawsTheToastAsAPlainBand proves the toast's sheet rules say what the
// ticket requires and nothing the design forbids: a panel-painted band in the
// flow that takes no space when empty, with no layer of its own (the sheet's
// stacking scale stays the four levels TestAppCSSDocumentsStackingOrder pins), no
// elevation, and no motion.
func TestAppCSSDrawsTheToastAsAPlainBand(t *testing.T) {
	css := servedStylesheet(t)

	empty := cssRule(t, css, ".toast-region:empty")
	if !strings.Contains(empty, "display: none") {
		t.Errorf("an empty toast region still takes space:\n%s", empty)
	}

	toast := cssRule(t, css, ".toast")
	for _, want := range []string{
		"display: flex",
		"border-top: 1px solid var(--border)",
		"background: var(--surface)",
		"padding:",
	} {
		if !strings.Contains(toast, want) {
			t.Errorf(".toast rule missing %q:\n%s", want, toast)
		}
	}
	for _, forbidden := range []string{"position:", "z-index:", "box-shadow", "transition", "animation"} {
		if strings.Contains(toast, forbidden) {
			t.Errorf(".toast rule declares %q, which would put it in a layer or in motion:\n%s", forbidden, toast)
		}
	}

	form := cssRule(t, css, ".toast-form")
	if !strings.Contains(form, "margin: 0 0 0 auto") {
		t.Errorf("the undo control is not pushed to the band's end:\n%s", form)
	}

	// The sheet's own motion rule (DESIGN.md): motion enters as a decision with a
	// reduced-motion branch, and this change brings none.
	if strings.Contains(css, "@keyframes") {
		t.Error("app.css declares @keyframes")
	}
	if strings.Contains(css, "transition:") {
		t.Error("app.css declares a transition")
	}
}

// TestBaseRendersTheToastRegion proves the region exists before any content
// arrives — outside #main and every htmx target — because a live region only
// announces text inserted into a region that was already there.
func TestBaseRendersTheToastRegion(t *testing.T) {
	rec := get(t, "/login")
	if rec.Code != 200 {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	body := rec.Body.String()
	region := `<div id="toast" class="toast-region" role="status" aria-live="polite"></div>`
	if !strings.Contains(body, region) {
		t.Errorf("base.html does not render the empty toast region:\n%s", body)
	}
	mainEnd := strings.Index(body, "</main>")
	if mainEnd < 0 || strings.Index(body, region) < mainEnd {
		t.Error("the toast region is not outside #main, so a pane swap could remove it")
	}
}

// TestToastScriptDismissesItAfterTheUndoTimeout proves the toast is dismissed by a
// timer, and that the timer is the window the server keeps the action undoable:
// a toast that outlived undo.DefaultTimeout would offer an undo that cannot run.
func TestToastScriptDismissesItAfterTheUndoTimeout(t *testing.T) {
	rec := get(t, "/static/toast.js")
	if rec.Code != 200 {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	script := rec.Body.String()

	want := "TOAST_TIMEOUT = " + strconv.FormatInt(undo.DefaultTimeout.Milliseconds(), 10)
	if !strings.Contains(script, want) {
		t.Errorf("toast.js does not dismiss the toast after the undo timeout (%q missing):\n%s", want, script)
	}
	if !strings.Contains(script, "toast.remove()") {
		t.Error("toast.js never removes the toast")
	}
	for _, motion := range []string{"transition:", "animation:", "@keyframes", ".animate("} {
		if strings.Contains(script, motion) {
			t.Errorf("the toast's dismissal declares %q: the design's motion rule forbids animating it", motion)
		}
	}
	if got := undo.DefaultTimeout; got != 30*time.Second {
		t.Errorf("undo.DefaultTimeout = %v, want the ticket's 30s", got)
	}
	if undo.DefaultMaxSize != 50 {
		t.Errorf("undo.DefaultMaxSize = %d, want the ticket's 50", undo.DefaultMaxSize)
	}
}
