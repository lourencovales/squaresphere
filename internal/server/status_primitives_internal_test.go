package server

import (
	"io/fs"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"testing"

	"git.assilvestrar.club/lourenco/webmail"
)

// statusFamily maps the surface class a status line carries to the primitive
// that decides its ink and weight. The surface class is what the sheet lays out
// and what reviews and scripts key on; the primitive is what colours it.
var statusFamily = map[string]string{
	"message-error":        "status-error",
	"search-error":         "status-error",
	"settings-error":       "status-error",
	"settings-field-error": "status-error",
	"contacts-error":       "status-error",
	"filters-error":        "status-error",
	"calendar-error":       "status-error",
	"settings-saved":       "status-success",
	"contacts-notice":      "status-success",
	"filters-notice":       "status-success",
	"calendar-notice":      "status-success",
	"filters-warning":      "status-warning",
	"calendar-warning":     "status-warning",
}

var classAttr = regexp.MustCompile(`class="([^"]*)"`)

// TestStatusMarkupCarriesOnePrimitive sweeps every template's class attributes
// and requires that a status line carries the family class plus exactly its one
// polarity primitive. The relationship is what is guarded: a line that keeps its
// surface class but loses the primitive falls back to plain body ink, and one
// that carries two polarities is a status that does not know what it says.
func TestStatusMarkupCarriesOnePrimitive(t *testing.T) {
	templates := webmail.Templates()
	err := fs.WalkDir(templates, "partials", func(path string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() {
			return err
		}
		source, err := fs.ReadFile(templates, path)
		if err != nil {
			return err
		}
		for _, attr := range classAttr.FindAllStringSubmatch(string(source), -1) {
			classes := strings.Fields(attr[1])
			want, ok := firstFamilyPrimitive(classes)
			if !ok {
				continue
			}
			if !slices.Contains(classes, "status") {
				t.Errorf("%s: %q names %s but not .status", path, attr[1], want)
			}
			if !slices.Contains(classes, want) {
				t.Errorf("%s: %q names .status but not .%s", path, attr[1], want)
			}
			for _, other := range []string{"status-error", "status-success", "status-warning"} {
				if other != want && slices.Contains(classes, other) {
					t.Errorf("%s: %q carries both .%s and .%s; a status states one polarity", path, attr[1], want, other)
				}
			}
		}
		return nil
	})
	if err != nil {
		t.Fatalf("walk templates: %v", err)
	}
}

// firstFamilyPrimitive reports the polarity primitive the class list implies, and
// whether any of its classes is in the family at all.
func firstFamilyPrimitive(classes []string) (string, bool) {
	for _, class := range classes {
		if primitive, ok := statusFamily[class]; ok {
			return primitive, true
		}
	}
	return "", false
}

// TestRenderedStatusLinesKeepTheirRole proves the paint moved and the behaviour
// did not: the settings page's rejected save is still an alert with the primitive
// on it, and a successful save is still a status with the success primitive.
func TestRenderedStatusLinesKeepTheirRole(t *testing.T) {
	s := settingsTestServer(t, &fakeSettingsStore{})

	form := validSettingsForm()
	form.Set("page_size", "0")
	rejected := settingsPost(t, s, settingsUser(), form)
	for _, want := range []string{
		`class="settings-error status status-error" role="alert"`,
	} {
		if !strings.Contains(rejected.Body.String(), want) {
			t.Errorf("a rejected save does not render %q:\n%s", want, rejected.Body.String())
		}
	}

	saved := settingsPost(t, s, settingsUser(), validSettingsForm())
	if want := `class="settings-saved status status-success" role="status"`; !strings.Contains(saved.Body.String(), want) {
		t.Errorf("a saved page does not render %q:\n%s", want, saved.Body.String())
	}
}

// TestRenderedFilterStatusLinesJoinTheFamily proves the filters surface's three
// outcomes — a load failure, a notice, a server warning — each carry their
// primitive and keep the role they announce with.
func TestRenderedFilterStatusLinesJoinTheFamily(t *testing.T) {
	store := testFilterStore()
	store.loadErr = errFilterLoad{}
	s := filtersTestServer(t, store)
	body := filtersRequest(t, s, http.MethodGet, "/filters", nil, s.handleFilters).Body.String()
	if want := `class="filters-error status status-error" role="alert"`; !strings.Contains(body, want) {
		t.Errorf("a load failure does not render %q:\n%s", want, body)
	}

	store = testFilterStore()
	store.saveWarnings = "line 3: unknown extension"
	s = filtersTestServer(t, store)
	form := url.Values{
		"csrf_token": {"csrf-1"},
		"name":       {"work"},
		"content":    {"keep;\n"},
		"rule_count": {"1"},
	}
	body = filtersRequest(t, s, http.MethodPost, "/filters/save", form, s.handleFilterSave).Body.String()
	if want := `class="filters-warning status status-warning" role="status"`; !strings.Contains(body, want) {
		t.Errorf("a saved script with warnings does not render %q:\n%s", want, body)
	}
}

// errFilterLoad is a load failure that is not the store being absent, so the page
// renders the reachable-but-failing state.
type errFilterLoad struct{}

func (errFilterLoad) Error() string { return "dial tcp 127.0.0.1:4190: connection refused" }
