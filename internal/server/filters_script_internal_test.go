package server

import (
	"errors"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"git.assilvestrar.club/lourenco/webmail/internal/managesieve"
)

// TestFilterScriptRendersTheSelectedScript pins the picker's htmx target: the
// /filters/script route returns the whole section with that script in the raw
// editor, so the active marker and the editor agree after a selection.
func TestFilterScriptRendersTheSelectedScript(t *testing.T) {
	s := filtersTestServer(t, testFilterStore())

	rec := filtersRequest(t, s, http.MethodGet, "/filters/script?script=personal", nil, s.handleFilterScript)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	body := rec.Body.String()
	if !strings.Contains(body, "discard;") {
		t.Errorf("selected script's content is not in the editor:\n%s", body)
	}
	if !strings.Contains(body, `class="filters page"`) {
		t.Errorf("route did not render the filters section:\n%s", body)
	}
}

// TestFilterScriptRequiresASession proves the route is not a bypass: without the
// authenticated user in context it redirects to login instead of loading a
// script.
func TestFilterScriptRequiresASession(t *testing.T) {
	s := filtersTestServer(t, testFilterStore())

	rec := filtersRequest(t, s, http.MethodGet, "/filters/script?script=work", nil,
		func(w http.ResponseWriter, r *http.Request) {
			// Undo the helper's authenticated context: this is the unauthenticated
			// shape requireAuth would never pass here, and the handler must not
			// assume it.
			r = r.WithContext(t.Context())
			s.handleFilterScript(w, r)
		})

	if rec.Code != http.StatusSeeOther {
		t.Fatalf("status = %d, want 303 to login", rec.Code)
	}
	if loc := rec.Header().Get("Location"); loc != "/login" {
		t.Errorf("Location = %q, want /login", loc)
	}
}

// TestFilterDeleteConfirmRequiresAScript proves the confirmation sends the user
// back to the editor with a reason when it cannot name what it would delete.
func TestFilterDeleteConfirmRequiresAScript(t *testing.T) {
	s := filtersTestServer(t, testFilterStore())

	rec := filtersRequest(t, s, http.MethodGet, "/filters/delete/confirm", nil, s.handleFilterDeleteConfirm)

	if body := rec.Body.String(); !strings.Contains(body, "Select a script to delete.") {
		t.Errorf("confirmation does not ask for a script:\n%s", body)
	}
}

// TestFilterDeleteConfirmReportsAnUnloadableScript proves a ManageSieve read
// failure is surfaced in the editor with the reachability message rather than
// rendering a confirmation for a script that was never loaded.
func TestFilterDeleteConfirmReportsAnUnloadableScript(t *testing.T) {
	store := testFilterStore()
	store.loadErr = errors.New("transport broke")
	s := filtersTestServer(t, store)

	rec := filtersRequest(t, s, http.MethodGet, "/filters/delete/confirm?script=work", nil, s.handleFilterDeleteConfirm)

	body := rec.Body.String()
	if !strings.Contains(body, "The filter operation failed. Please try again.") {
		t.Errorf("confirmation does not report the load failure:\n%s", body)
	}
	if strings.Contains(body, "filter-delete-confirm") {
		t.Errorf("confirmation rendered despite the load failure:\n%s", body)
	}
}

// TestFilterDeleteConfirmRejectsAnUnknownScript proves a script that is not on
// the server cannot be confirmed for deletion.
func TestFilterDeleteConfirmRejectsAnUnknownScript(t *testing.T) {
	s := filtersTestServer(t, testFilterStore())

	rec := filtersRequest(t, s, http.MethodGet, "/filters/delete/confirm?script=missing", nil, s.handleFilterDeleteConfirm)

	if body := rec.Body.String(); !strings.Contains(body, "That script could not be found.") {
		t.Errorf("confirmation does not reject an unknown script:\n%s", body)
	}
}

// TestFilterDeleteReportsADeleteFailure proves a refused DELETESCRIPT keeps the
// script and tells the user, instead of claiming it was removed.
func TestFilterDeleteReportsADeleteFailure(t *testing.T) {
	store := testFilterStore()
	store.writeErr = errors.New("server refused")
	s := filtersTestServer(t, store)

	rec := filtersRequest(t, s, http.MethodPost, "/filters/delete",
		url.Values{"csrf_token": {"csrf-1"}, "name": {"work"}}, s.handleFilterDelete)

	body := rec.Body.String()
	if !strings.Contains(body, "The filter operation failed. Please try again.") {
		t.Errorf("delete does not report the store failure:\n%s", body)
	}
	if strings.Contains(body, `Script &#34;work&#34; deleted.`) || strings.Contains(body, `Script "work" deleted.`) {
		t.Errorf("delete reported success after a store failure:\n%s", body)
	}
}

// TestFilterBuildRejectsAnUnknownAction proves the builder cannot be driven into
// an unhandled state by a hand-crafted form.
func TestFilterBuildRejectsAnUnknownAction(t *testing.T) {
	s := filtersTestServer(t, testFilterStore())

	rec := filtersRequest(t, s, http.MethodPost, "/filters/build",
		url.Values{"csrf_token": {"csrf-1"}, "builder_action": {"explode"}}, s.handleFilterBuild)

	if body := rec.Body.String(); !strings.Contains(body, "Unknown builder action.") {
		t.Errorf("builder does not reject an unknown action:\n%s", body)
	}
}

// TestFilterSaveReportsAPlainStoreFailure proves the editor keeps the submitted
// text and reports a failure that is neither a Sieve compile error nor a
// reachability problem with the generic message.
func TestFilterSaveReportsAPlainStoreFailure(t *testing.T) {
	store := testFilterStore()
	store.saveErr = errors.New("unexpected")
	s := filtersTestServer(t, store)

	rec := filtersRequest(t, s, http.MethodPost, "/filters/save", url.Values{
		"csrf_token": {"csrf-1"},
		"name":       {"work"},
		"content":    {"keep;\n"},
	}, s.handleFilterSave)

	body := rec.Body.String()
	if !strings.Contains(body, "The filter operation failed. Please try again.") {
		t.Errorf("save does not report the store failure:\n%s", body)
	}
	if !strings.Contains(body, "keep;") {
		t.Errorf("save lost the submitted script after a failure:\n%s", body)
	}
}

// TestFilterErrorsKeepCompileFailuresVerbatim proves a Sieve compile error is
// shown as the server stated it: dropping it would hide why a script was
// refused.
func TestFilterErrorsKeepCompileFailuresVerbatim(t *testing.T) {
	store := testFilterStore()
	store.saveErr = &managesieve.ServerError{Response: `line 2: unknown command "keep"`}
	s := filtersTestServer(t, store)

	rec := filtersRequest(t, s, http.MethodPost, "/filters/save", url.Values{
		"csrf_token": {"csrf-1"},
		"name":       {"work"},
		"content":    {"keep;\n"},
	}, s.handleFilterSave)

	if body := rec.Body.String(); !strings.Contains(body, "unknown command") {
		t.Errorf("save does not surface the server's compile error:\n%s", body)
	}
}
