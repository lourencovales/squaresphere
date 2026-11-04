package server

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"git.assilvestrar.club/lourenco/webmail"
	"git.assilvestrar.club/lourenco/webmail/internal/managesieve"
	"git.assilvestrar.club/lourenco/webmail/internal/web"
)

// fakeFilterStore is the FilterStore seam stand-in: an in-memory script map
// with per-method error injection, so the handlers can be tested without a
// ManageSieve server.
type fakeFilterStore struct {
	scripts    []managesieve.ScriptInfo
	content    map[string]string
	extensions []string
	loadErr    error

	saveCalls    int
	savedName    string
	savedContent string
	saveWarnings string
	saveErr      error

	checkWarnings string
	checkErr      error

	activated []string
	delete    []string
	writeErr  error
}

func (f *fakeFilterStore) Load(_ context.Context, _, _, selected string) (FilterSnapshot, error) {
	if f.loadErr != nil {
		return FilterSnapshot{}, f.loadErr
	}
	snap := FilterSnapshot{Scripts: f.scripts, Extensions: f.extensions}
	snap.Selected = selectScript(f.scripts, selected)
	if snap.Selected != "" {
		snap.Content = f.content[snap.Selected]
	}
	return snap, nil
}

func (f *fakeFilterStore) Save(_ context.Context, _, _, name, content string) (string, error) {
	f.saveCalls++
	f.savedName, f.savedContent = name, content
	return f.saveWarnings, f.saveErr
}

func (f *fakeFilterStore) Check(_ context.Context, _, _, _ string) (string, error) {
	return f.checkWarnings, f.checkErr
}

func (f *fakeFilterStore) Activate(_ context.Context, _, _, name string) error {
	if f.writeErr != nil {
		return f.writeErr
	}
	f.activated = append(f.activated, name)
	return nil
}

func (f *fakeFilterStore) Delete(_ context.Context, _, _, name string) error {
	if f.writeErr != nil {
		return f.writeErr
	}
	f.delete = append(f.delete, name)
	return nil
}

// filtersTestServer builds the real templates over the filter seam.
func filtersTestServer(t *testing.T, store FilterStore) *Server {
	t.Helper()
	ren, err := web.New(webmail.Templates())
	if err != nil {
		t.Fatalf("web.New: %v", err)
	}
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	if store == nil {
		return New(logger, ren, nil)
	}
	return New(logger, ren, nil, WithFilters(store))
}

// filtersUser is an authenticated user with a fixed CSRF token.
func filtersUser() *AuthUser {
	return &AuthUser{ID: 9, Username: "alice@example.org", Password: "s3cret", CSRFToken: "csrf-1"}
}

// filtersRequest drives a filters handler with an authenticated context.
func filtersRequest(t *testing.T, s *Server, method, target string, form url.Values, handler http.HandlerFunc) *httptest.ResponseRecorder {
	t.Helper()
	var body io.Reader
	if form != nil {
		body = strings.NewReader(form.Encode())
	}
	req := httptest.NewRequest(method, target, body)
	if form != nil {
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	}
	req = req.WithContext(context.WithValue(t.Context(), authUserKey{}, filtersUser()))
	rec := httptest.NewRecorder()
	handler(rec, req)
	return rec
}

func testFilterStore() *fakeFilterStore {
	return &fakeFilterStore{
		scripts: []managesieve.ScriptInfo{
			{Name: "work", Active: true},
			{Name: "personal"},
		},
		content:    map[string]string{"work": "keep;\n", "personal": "discard;\n"},
		extensions: []string{"fileinto", "imap4flags"},
	}
}

// TestFiltersPageRendersLifecycle pins that the page loads the active script,
// marks it, lists the other, and shows the advertised SIEVE extensions.
func TestFiltersPageRendersLifecycle(t *testing.T) {
	s := filtersTestServer(t, testFilterStore())
	rec := filtersRequest(t, s, http.MethodGet, "/filters", nil, s.handleFilters)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	body := rec.Body.String()
	for _, want := range []string{
		`value="work" selected`,
		"work (active)",
		`value="personal"`,
		"keep;\n",
		"fileinto, imap4flags",
	} {
		if !strings.Contains(body, want) {
			t.Errorf("page missing %q:\n%s", want, body)
		}
	}
}

// TestFiltersPageReportsAnUnreachableServer pins the degradation the v1.0 support
// envelope promises for ManageSieve. The reference server refuses port 4190, so a
// deployment without Pigeonhole must be told the filter server could not be
// reached — not shown an empty rules list, which reads as "you have no scripts"
// and is indistinguishable from a working server with nothing configured.
func TestFiltersPageReportsAnUnreachableServer(t *testing.T) {
	store := testFilterStore()
	store.loadErr = fmt.Errorf("dial tcp 127.0.0.1:4190: connect: connection refused: %w", managesieve.ErrDial)

	s := filtersTestServer(t, store)
	rec := filtersRequest(t, s, http.MethodGet, "/filters", nil, s.handleFilters)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200: the page degrades, it does not error", rec.Code)
	}
	body := rec.Body.String()
	if !strings.Contains(body, "could not be reached") {
		t.Errorf("an unreachable filter server must say so; body:\n%s", body)
	}
	if strings.Contains(body, "work (active)") {
		t.Errorf("the page rendered scripts even though the load failed:\n%s", body)
	}
}

// TestFiltersFormDeclaresInheritedTarget pins that the filters form propagates
// its target and swap style to the builder and check submit buttons. Those
// buttons carry their own hx-post but no target/swap, and htmx 4 no longer
// inherits attributes implicitly, so the :inherited suffix is what keeps them
// swapping into #filters instead of the button itself.
func TestFiltersFormDeclaresInheritedTarget(t *testing.T) {
	s := filtersTestServer(t, testFilterStore())
	rec := filtersRequest(t, s, http.MethodGet, "/filters", nil, s.handleFilters)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	body := rec.Body.String()
	for _, want := range []string{
		`hx-target:inherited="#filters"`,
		`hx-swap:inherited="outerHTML"`,
	} {
		if !strings.Contains(body, want) {
			t.Errorf("filters form missing %q:\n%s", want, body)
		}
	}
}

// TestFilterSaveCompileErrorSurfaced proves a rejected script is shown to the
// user with the server's message and the submitted content kept, never
// silently dropped.
func TestFilterSaveCompileErrorSurfaced(t *testing.T) {
	store := testFilterStore()
	store.saveErr = &managesieve.ServerError{Response: `NO "line 1: unknown command 'bogus'"`}
	s := filtersTestServer(t, store)

	form := url.Values{
		"csrf_token": {"csrf-1"},
		"name":       {"work"},
		"content":    {"bogus;\n"},
	}
	rec := filtersRequest(t, s, http.MethodPost, "/filters/save", form, s.handleFilterSave)

	body := rec.Body.String()
	if !strings.Contains(body, "unknown command") {
		t.Errorf("compile error not surfaced:\n%s", body)
	}
	if !strings.Contains(body, "bogus;") {
		t.Errorf("submitted content lost on rejection:\n%s", body)
	}
}

// TestFilterSavePersists proves a successful save reaches the store with the
// submitted name and content.
func TestFilterSavePersists(t *testing.T) {
	store := testFilterStore()
	s := filtersTestServer(t, store)

	form := url.Values{
		"csrf_token": {"csrf-1"},
		"name":       {"work"},
		"content":    {"keep;\nstop;\n"},
	}
	filtersRequest(t, s, http.MethodPost, "/filters/save", form, s.handleFilterSave)

	if store.saveCalls != 1 || store.savedName != "work" || store.savedContent != "keep;\nstop;\n" {
		t.Errorf("save = (%d, %q, %q), want (1, work, keep;\\nstop;\\n)", store.saveCalls, store.savedName, store.savedContent)
	}
}

// TestFilterCheckReportsWarnings proves CHECKSCRIPT surfaces warnings without a
// store write.
func TestFilterCheckReportsWarnings(t *testing.T) {
	store := testFilterStore()
	store.checkWarnings = "vacation days defaults to 7"
	s := filtersTestServer(t, store)

	form := url.Values{"csrf_token": {"csrf-1"}, "name": {"work"}, "content": {"vacation;"}}
	rec := filtersRequest(t, s, http.MethodPost, "/filters/check", form, s.handleFilterCheck)

	if store.saveCalls != 0 {
		t.Errorf("check wrote to the store (%d saves)", store.saveCalls)
	}
	if body := rec.Body.String(); !strings.Contains(body, "vacation days defaults to 7") {
		t.Errorf("check warnings not shown:\n%s", body)
	}
}

// TestFilterActivateAndDelete proves the mutation handlers reach the store with
// the selected script name.
func TestFilterActivateAndDelete(t *testing.T) {
	store := testFilterStore()
	s := filtersTestServer(t, store)

	form := url.Values{"csrf_token": {"csrf-1"}, "name": {"personal"}}
	filtersRequest(t, s, http.MethodPost, "/filters/activate", form, s.handleFilterActivate)
	filtersRequest(t, s, http.MethodPost, "/filters/delete", form, s.handleFilterDelete)

	if len(store.activated) != 1 || store.activated[0] != "personal" {
		t.Errorf("activated = %v, want [personal]", store.activated)
	}
	if len(store.delete) != 1 || store.delete[0] != "personal" {
		t.Errorf("deleted = %v, want [personal]", store.delete)
	}
}

// TestFilterBuildGenerate proves the builder renders Sieve into the editor
// without touching the store.
func TestFilterBuildGenerate(t *testing.T) {
	store := testFilterStore()
	s := filtersTestServer(t, store)

	form := url.Values{
		"csrf_token":     {"csrf-1"},
		"name":           {"work"},
		"content":        {"keep;\n"},
		"rule_count":     {"1"},
		"field_0":        {"header"},
		"op_0":           {"contains"},
		"key_0":          {"List-Id"},
		"value_0":        {"news"},
		"action_0":       {"move"},
		"target_0":       {"News"},
		"stop_0":         {"1"},
		"builder_action": {"generate"},
	}
	rec := filtersRequest(t, s, http.MethodPost, "/filters/build", form, s.handleFilterBuild)

	body := rec.Body.String()
	for _, want := range []string{"Generated Sieve", "fileinto", "List-Id", "News"} {
		if !strings.Contains(body, want) {
			t.Errorf("generated page missing %q:\n%s", want, body)
		}
	}
	if store.saveCalls != 0 {
		t.Errorf("generate wrote to the store (%d saves)", store.saveCalls)
	}
}

// TestFilterBuildAddRule proves "add" appends a rule row and preserves the
// editor content.
func TestFilterBuildAddRule(t *testing.T) {
	s := filtersTestServer(t, testFilterStore())

	form := url.Values{
		"csrf_token":     {"csrf-1"},
		"content":        {"keep;\n"},
		"rule_count":     {"1"},
		"builder_action": {"add"},
	}
	rec := filtersRequest(t, s, http.MethodPost, "/filters/build", form, s.handleFilterBuild)

	body := rec.Body.String()
	if !strings.Contains(body, "Rule 1") {
		t.Errorf("added rule row not rendered:\n%s", body)
	}
	if !strings.Contains(body, `name="rule_count" value="2"`) {
		t.Errorf("rule_count not incremented:\n%s", body)
	}
	if !strings.Contains(body, "keep;") {
		t.Errorf("editor content lost:\n%s", body)
	}
}

// TestFilterBuildRejectsBadRule proves an inexpressible rule is reported, not
// silently dropped.
func TestFilterBuildRejectsBadRule(t *testing.T) {
	s := filtersTestServer(t, testFilterStore())

	form := url.Values{
		"csrf_token":     {"csrf-1"},
		"rule_count":     {"1"},
		"field_0":        {"all"},
		"action_0":       {"move"},
		"builder_action": {"generate"},
	}
	rec := filtersRequest(t, s, http.MethodPost, "/filters/build", form, s.handleFilterBuild)

	if body := rec.Body.String(); !strings.Contains(body, "could not generate Sieve") {
		t.Errorf("bad rule not reported:\n%s", body)
	}
}

// TestFiltersRejectBadCSRF proves every mutation is CSRF-guarded.
func TestFiltersRejectBadCSRF(t *testing.T) {
	store := testFilterStore()
	s := filtersTestServer(t, store)

	form := url.Values{"csrf_token": {"wrong"}, "name": {"work"}, "content": {"keep;"}}
	rec := filtersRequest(t, s, http.MethodPost, "/filters/save", form, s.handleFilterSave)

	if rec.Code != http.StatusForbidden {
		t.Fatalf("status = %d, want 403", rec.Code)
	}
	if store.saveCalls != 0 {
		t.Errorf("save reached the store despite bad CSRF (%d saves)", store.saveCalls)
	}
}

// TestFiltersUnavailableWithoutStore proves the page renders the unavailable
// state and a mutation reports it instead of panicking.
func TestFiltersUnavailableWithoutStore(t *testing.T) {
	s := filtersTestServer(t, nil)
	rec := filtersRequest(t, s, http.MethodGet, "/filters", nil, s.handleFilters)
	if body := rec.Body.String(); !strings.Contains(body, "unavailable") {
		t.Errorf("page missing the unavailable notice:\n%s", body)
	}

	form := url.Values{"csrf_token": {"csrf-1"}, "name": {"work"}, "content": {"keep;"}}
	rec = filtersRequest(t, s, http.MethodPost, "/filters/save", form, s.handleFilterSave)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	if body := rec.Body.String(); !strings.Contains(body, "unavailable") {
		t.Errorf("save without a store not reported:\n%s", body)
	}
}

// TestSelectScript pins the editor's script-selection order: requested, then
// active, then first.
func TestSelectScript(t *testing.T) {
	scripts := []managesieve.ScriptInfo{{Name: "a"}, {Name: "b", Active: true}, {Name: "c"}}
	cases := map[string]string{
		"c":       "c",
		"missing": "b",
		"":        "b",
	}
	for requested, want := range cases {
		if got := selectScript(scripts, requested); got != want {
			t.Errorf("selectScript(%q) = %q, want %q", requested, got, want)
		}
	}
	if got := selectScript(nil, ""); got != "" {
		t.Errorf("selectScript(nil) = %q, want \"\"", got)
	}
}

// TestFilterDeleteConfirmNamesTheScript pins the ticket v1.6/04 delete flow for
// Sieve scripts: Delete opens a server-rendered confirmation naming the script
// and the permanent effect, and writes nothing until that form is submitted.
func TestFilterDeleteConfirmNamesTheScript(t *testing.T) {
	store := testFilterStore()
	s := filtersTestServer(t, store)

	rec := filtersRequest(t, s, http.MethodGet, "/filters/delete/confirm?script=work", nil, s.handleFilterDeleteConfirm)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	body := rec.Body.String()
	for _, want := range []string{
		`class="filters confirm-delete"`,
		"data-focus-after-swap",
		`<h2 id="filter-delete-title" tabindex="-1">`,
		"&ldquo;work&rdquo;",
		"permanently deleted",
		"cannot be undone",
		"active script",
		`action="/filters/delete"`,
		`name="csrf_token" value="csrf-1"`,
		`name="name" value="work"`,
		`href="/filters?script=work"`,
	} {
		if !strings.Contains(body, want) {
			t.Errorf("delete confirmation missing %q:\n%s", want, body)
		}
	}
	if len(store.delete) != 0 {
		t.Errorf("the confirmation deleted %v before it was confirmed", store.delete)
	}
}

// TestFilterDeleteConfirmReportsAnUnknownScript proves a confirmation for a
// script that is not there re-renders the editor with an error instead of
// offering a delete that would fail.
func TestFilterDeleteConfirmReportsAnUnknownScript(t *testing.T) {
	store := testFilterStore()
	s := filtersTestServer(t, store)

	rec := filtersRequest(t, s, http.MethodGet, "/filters/delete/confirm?script=missing", nil, s.handleFilterDeleteConfirm)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	body := rec.Body.String()
	if !strings.Contains(body, "could not be found") {
		t.Errorf("unknown script not reported:\n%s", body)
	}
	if strings.Contains(body, `id="filter-delete-title"`) {
		t.Errorf("unknown script still rendered a confirmation:\n%s", body)
	}
	if len(store.delete) != 0 {
		t.Errorf("deleted %v while reporting an unknown script", store.delete)
	}
}

// TestFiltersDeleteControlOpensTheConfirmation proves the picker's Delete is a
// link to the confirmation rather than a control that deletes on activation.
func TestFiltersDeleteControlOpensTheConfirmation(t *testing.T) {
	s := filtersTestServer(t, testFilterStore())

	rec := filtersRequest(t, s, http.MethodGet, "/filters", nil, s.handleFilters)

	body := rec.Body.String()
	if !strings.Contains(body, `href="/filters/delete/confirm?script=work"`) {
		t.Errorf("filters page missing the delete confirmation link:\n%s", body)
	}
	if !strings.Contains(body, `hx-get="/filters/delete/confirm?script=work"`) {
		t.Errorf("filters page missing the htmx delete confirmation link:\n%s", body)
	}
	if strings.Contains(body, `action="/filters/delete"`) {
		t.Errorf("filters page still deletes without confirming:\n%s", body)
	}
}
