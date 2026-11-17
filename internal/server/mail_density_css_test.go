package server_test

import (
	"strings"
	"testing"
)

// TestAppCSSAutoDensityDeclaresNothing proves auto has no declarations of its
// own: the row anatomy and its pitch are the sheet's default, so a density block
// for auto would be a second, drifting source for the same rule.
func TestAppCSSAutoDensityDeclaresNothing(t *testing.T) {
	css := servedStylesheet(t)
	if strings.Contains(css, `[data-density="auto"]`) {
		t.Error("app.css declares an auto density block; auto is the default pitch and must not restate it")
	}
	row := cssRule(t, css, ".message-row")
	for _, want := range []string{"display: grid", "min-height: 2.75rem"} {
		if !strings.Contains(row, want) {
			t.Errorf("the default row is not the anatomy's own; missing %q:\n%s", want, row)
		}
	}
}

// TestAppCSSDensityAdjustsOnlyThePitch proves the two explicit densities retune
// the row pitch and nothing else (v1.9 ticket 02): the row is one grid at every
// width, so a density that rearranged it would be a second design. Compact is
// shorter than the default, comfortable taller, and neither touches the tracks.
func TestAppCSSDensityAdjustsOnlyThePitch(t *testing.T) {
	css := servedStylesheet(t)
	base := strings.TrimSuffix(cssValue(t, cssRule(t, css, ".message-row"), "min-height"), ";")
	if base != "2.75rem" {
		t.Fatalf("default row pitch = %q, want 2.75rem (~44px)", base)
	}

	compact := cssRule(t, css, `.message-list[data-density="compact"] .message-row`)
	if got, want := strings.TrimSuffix(cssValue(t, compact, "min-height"), ";"), "2rem"; got != want {
		t.Errorf("compact row pitch = %q, want %q", got, want)
	}
	comfortable := cssRule(t, css, `.message-list[data-density="comfortable"] .message-row`)
	if got, want := strings.TrimSuffix(cssValue(t, comfortable, "min-height"), ";"), "3.25rem"; got != want {
		t.Errorf("comfortable row pitch = %q, want %q", got, want)
	}

	for _, rule := range []string{compact, comfortable} {
		for _, banned := range []string{"grid-template", "display:", "border-", "grid-area"} {
			if strings.Contains(rule, banned) {
				t.Errorf("a density declares %q; densities retune the pitch only:\n%s", banned, rule)
			}
		}
	}
}
