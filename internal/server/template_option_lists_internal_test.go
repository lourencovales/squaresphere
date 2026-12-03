package server

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"strings"
	"testing"

	"git.assilvestrar.club/lourenco/webmail/internal/sanitize"
)

// A select is a list of (value, label) pairs with one of them marked selected.
// Both guards below exist because deduplicating a select template is exactly the
// change that can reorder a list or lose a branch: the rendered guard pins the
// output for every selected value, and the source guard pins that the list is
// declared once, which is the repetition the deduplication removed.

var (
	selectBlock = regexp.MustCompile(`(?s)<select\b([^>]*)>(.*?)</select>`)
	selectName  = regexp.MustCompile(`\bname="([^"]+)"`)
	optionTag   = regexp.MustCompile(`<option value="([^"]*)"([^>]*)>([^<]*)</option>`)
)

// templateOption is one option as the browser receives it.
type templateOption struct {
	Value    string
	Label    string
	Selected bool
}

// optionsOf returns every rendered select in markup, keyed by its form name.
func optionsOf(t *testing.T, markup string) map[string][]templateOption {
	t.Helper()
	selects := map[string][]templateOption{}
	for _, block := range selectBlock.FindAllStringSubmatch(markup, -1) {
		name := selectName.FindStringSubmatch(block[1])
		if name == nil {
			continue
		}
		for _, option := range optionTag.FindAllStringSubmatch(block[2], -1) {
			selects[name[1]] = append(selects[name[1]], templateOption{
				Value:    option[1],
				Label:    option[3],
				Selected: strings.Contains(option[2], "selected"),
			})
		}
	}
	return selects
}

// assertOneSelectedOption is the guard the deduplication has to pass: the select
// named name offers exactly the options want, in that order, and exactly one of
// them is selected — the one whose value is selectedValue.
func assertOneSelectedOption(t *testing.T, selects map[string][]templateOption, name, selectedValue string, want []templateOption) {
	t.Helper()
	got, ok := selects[name]
	if !ok {
		t.Fatalf("no select named %q in the rendered page", name)
	}
	if len(got) != len(want) {
		t.Fatalf("%s offers %d options, want %d: %+v", name, len(got), len(want), got)
	}
	for i := range want {
		if got[i].Value != want[i].Value || got[i].Label != want[i].Label {
			t.Errorf("%s option %d = {%q, %q}, want {%q, %q}; the render moved a value or a label",
				name, i, got[i].Value, got[i].Label, want[i].Value, want[i].Label)
		}
	}
	var selected []string
	for _, option := range got {
		if option.Selected {
			selected = append(selected, option.Value)
		}
	}
	if len(selected) != 1 {
		t.Fatalf("%s marks %d options selected (%q), want exactly one", name, len(selected), selected)
	}
	if selected[0] != selectedValue {
		t.Errorf("%s marks %q selected, want %q", name, selected[0], selectedValue)
	}
}

// TestSettingsSelectsShowOneStoredOption renders the settings form once per
// possible value of every preference select: each render must offer the same
// ordered list of options and mark only the stored one, so no selected value
// reaches a branch that lost an option, reordered one, or dropped the label.
func TestSettingsSelectsShowOneStoredOption(t *testing.T) {
	for _, tc := range []struct {
		name    string
		options []templateOption
		set     func(*AuthUser, string)
	}{
		{
			name: "body_preference",
			options: []templateOption{
				{Value: "plain", Label: "Plain text first"},
				{Value: "html", Label: "HTML when available"},
			},
			set: func(u *AuthUser, value string) { u.BodyPreference = value },
		},
		{
			name: "list_density",
			options: []templateOption{
				{Value: "auto", Label: "Auto"},
				{Value: "compact", Label: "Compact"},
				{Value: "comfortable", Label: "Comfortable"},
			},
			set: func(u *AuthUser, value string) { u.ListDensity = value },
		},
		{
			name: "dark_mail",
			options: []templateOption{
				{Value: "on", Label: "Invert light emails in dark mode"},
				{Value: "off", Label: "Leave emails as sent"},
			},
			set: func(u *AuthUser, value string) { u.DarkMail = value == "on" },
		},
		{
			name: "remote_policy",
			options: []templateOption{
				{Value: "", Label: "Use server default"},
				{Value: "ask", Label: "Ask before loading"},
				{Value: "allow", Label: "Always load"},
				{Value: "never", Label: "Never load"},
			},
			set: func(u *AuthUser, value string) { u.RemotePolicy = sanitize.RemotePolicy(value) },
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			for _, chosen := range tc.options {
				user := settingsUser()
				tc.set(user, chosen.Value)

				s := settingsTestServer(t, &fakeSettingsStore{})
				req := httptest.NewRequest(http.MethodGet, "/settings", nil)
				req = req.WithContext(context.WithValue(t.Context(), authUserKey{}, user))
				rec := httptest.NewRecorder()
				s.handleSettings(rec, req)
				if rec.Code != http.StatusOK {
					t.Fatalf("stored %q: status = %d, want 200", chosen.Value, rec.Code)
				}

				assertOneSelectedOption(t, optionsOf(t, rec.Body.String()), tc.name, chosen.Value, tc.options)
			}
		})
	}
}

// TestFiltersSelectsShowOneChosenOption is the same guard for the rules
// builder's three selects: a rule built with any field, operator and action
// renders the same ordered list every time and marks the one it was built with.
func TestFiltersSelectsShowOneChosenOption(t *testing.T) {
	fields := []templateOption{
		{Value: "all", Label: "all messages"},
		{Value: "header", Label: "header"},
		{Value: "from", Label: "from"},
		{Value: "to", Label: "to"},
		{Value: "subject", Label: "subject"},
		{Value: "size", Label: "size"},
	}
	operators := []templateOption{
		{Value: "contains", Label: "contains"},
		{Value: "is", Label: "is"},
		{Value: "matches", Label: "matches"},
		{Value: "over", Label: "is over"},
		{Value: "under", Label: "is under"},
	}
	actions := []templateOption{
		{Value: "move", Label: "move to folder"},
		{Value: "markread", Label: "mark as read"},
		{Value: "redirect", Label: "redirect to"},
		{Value: "discard", Label: "discard"},
		{Value: "keep", Label: "keep in inbox"},
		{Value: "vacation", Label: "vacation reply"},
	}

	for _, tc := range []struct {
		name    string
		form    string
		options []templateOption
	}{
		{name: "field_0", form: "field_0", options: fields},
		{name: "op_0", form: "op_0", options: operators},
		{name: "action_0", form: "action_0", options: actions},
	} {
		t.Run(tc.name, func(t *testing.T) {
			for _, chosen := range tc.options {
				s := filtersTestServer(t, testFilterStore())
				form := url.Values{
					"csrf_token":     {"csrf-1"},
					"content":        {"keep;\n"},
					"rule_count":     {"1"},
					"builder_action": {"add"},
					tc.form:          {chosen.Value},
				}
				rec := filtersRequest(t, s, http.MethodPost, "/filters/build", form, s.handleFilterBuild)
				if rec.Code != http.StatusOK {
					t.Fatalf("built with %q: status = %d, want 200", chosen.Value, rec.Code)
				}

				assertOneSelectedOption(t, optionsOf(t, rec.Body.String()), tc.name, chosen.Value, tc.options)
			}
		})
	}
}

// TestTemplateSelectsDeclareEachOptionOnce is the source half of the same
// guard: the point of the change is that each option is written down once, so a
// label cannot drift between two branches that only one test ever renders. It
// counts option values per select so a select that grew a second copy of its
// list fails here, next to the rendered proof that droppping the copies changed
// nothing.
func TestTemplateSelectsDeclareEachOptionOnce(t *testing.T) {
	templates := map[string]string{
		"settings.html": "partials/settings.html",
		"filters.html":  "partials/filters.html",
	}
	sources := map[string]string{}

	for _, tc := range []struct {
		file    string
		selects []string
	}{
		{"settings.html", []string{`name="body_preference"`, `name="list_density"`, `name="dark_mail"`, `name="remote_policy"`}},
		{"filters.html", []string{`name="field_{{$i}}"`, `name="op_{{$i}}"`, `name="action_{{$i}}"`, `name="script"`}},
	} {
		source, ok := sources[tc.file]
		if !ok {
			source = templateSource(t, templates[tc.file])
			sources[tc.file] = source
		}
		for _, selectName := range tc.selects {
			body, ok := selectSource(source, selectName)
			if !ok {
				t.Fatalf("%s has no select declaring %s", tc.file, selectName)
			}
			seen := map[string]int{}
			for _, option := range optionTag.FindAllStringSubmatch(body, -1) {
				seen[option[1]]++
			}
			if len(seen) == 0 {
				t.Errorf("%s select %s declares no options", tc.file, selectName)
			}
			for value, count := range seen {
				if count != 1 {
					t.Errorf("%s select %s declares the option %q %d times; the list belongs in the template once, with `selected` from a conditional",
						tc.file, selectName, value, count)
				}
			}
		}
	}
}

// selectSource cuts the markup one select declares, from its opening tag to its
// closing one, so the count above cannot pick up a neighbouring select's
// options. Selects are found by the name attribute on their own tag, because a
// template's tag carries an id or an htmx attribute ahead of it.
func selectSource(source, name string) (string, bool) {
	for _, block := range selectBlock.FindAllStringSubmatch(source, -1) {
		if strings.Contains(block[1], name) {
			return block[2], true
		}
	}
	return "", false
}
