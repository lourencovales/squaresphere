package server

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"git.assilvestrar.club/lourenco/webmail/internal/managesieve"
)

// maxBuilderRules caps the rules the builder will render and accept, so a
// hand-crafted form cannot make the server generate an unbounded script.
const maxBuilderRules = 20

// FilterStore is the per-user Sieve script store the filters handlers read and
// write through. It is a seam: handler tests substitute a fake, and the
// production implementation runs each call over the account's ManageSieve
// connection.
type FilterStore interface {
	// Load returns the account's scripts, the server's advertised SIEVE
	// extensions, and the content of the selected script. An empty selected
	// name opens the active script, or the first when none is active.
	Load(ctx context.Context, username, password, selected string) (FilterSnapshot, error)
	// Save stores name with content, returning any validation warnings.
	Save(ctx context.Context, username, password, name, content string) (string, error)
	// Check validates content without storing it, returning warnings.
	Check(ctx context.Context, username, password, content string) (string, error)
	// Activate makes the named script active; an empty name deactivates all.
	Activate(ctx context.Context, username, password, name string) error
	// Delete removes the named script.
	Delete(ctx context.Context, username, password, name string) error
}

// FilterSnapshot is one Load result: the account's scripts, the server's Sieve
// extensions, and the selected script's content.
type FilterSnapshot struct {
	Scripts    []managesieve.ScriptInfo
	Extensions []string
	Selected   string
	Content    string
}

// WithFilters supplies the per-user Sieve script store. A server built without
// it serves the filters page as unavailable and refuses every mutation.
func WithFilters(store FilterStore) Option {
	return func(s *Server) { s.filters = store }
}

// filterScript is one script row in the picker.
type filterScript struct {
	Name     string
	Active   bool
	Selected bool
}

// filterRuleForm is one builder rule as submitted, echoing values on a rejected
// submission so nothing typed is lost.
type filterRuleForm struct {
	Field   string
	Op      string
	Key     string
	Value   string
	Action  string
	Target  string
	Message string
	Stop    bool
}

// rule maps the form row onto the generator's rule model.
func (f filterRuleForm) rule() managesieve.Rule {
	return managesieve.Rule{
		Field:   f.Field,
		Op:      f.Op,
		Key:     f.Key,
		Value:   f.Value,
		Action:  f.Action,
		Target:  f.Target,
		Message: f.Message,
		Stop:    f.Stop,
	}
}

// filtersPage is the filter editor's view model, shared by the full page and
// every htmx fragment so the two cannot drift.
type filtersPage struct {
	CSRFToken string

	// Available reports whether a filter store is wired. When false the page
	// shows a quiet notice and no controls.
	Available bool

	// Loaded reports whether the store returned this page's script list, the
	// advertised extensions and the selected script. The template renders the
	// picker, the editor and the builder only when it is true: with no list there
	// is no script to open, no name to carry and nothing to advertise, so an
	// error is the surface — carrying only the text the user just submitted (see
	// Submitted). Keying the branch on the list rather than on Error keeps a
	// failed save — the store answered, the script did not compile — in the
	// editor, where the submitted text is still fixable.
	Loaded bool

	// Submitted reports that this render carries text the user typed in this
	// request. A write stops before the store when the load above it failed, and
	// the template's no-list branch has no editor, so it echoes .Script and
	// .Selected in a draft form instead of discarding them. It is read only when
	// Loaded is false; with a list the editor is the surface and .Script is its
	// content.
	Submitted bool

	Scripts    []filterScript
	Selected   string
	Extensions []string

	// Script is the raw editor's content.
	Script string

	// Rules is the builder's rule rows, at least one empty row so the builder
	// is never blank.
	Rules []filterRuleForm

	// Error, Notice and Warnings report the last operation's outcome. A
	// compile failure is always an Error, never dropped.
	Error    string
	Notice   string
	Warnings string
}

// handleFilters renders the filter editor: the script picker, the raw Sieve
// editor and the rules builder. ?script= selects a script.
func (s *Server) handleFilters(w http.ResponseWriter, r *http.Request) {
	user, ok := UserFromContext(r.Context())
	if !ok {
		http.Redirect(w, r, "/login", http.StatusSeeOther)
		return
	}
	page := s.filtersView(r.Context(), user, strings.TrimSpace(r.URL.Query().Get("script")))
	s.renderFilters(w, r, page, http.StatusOK)
}

// handleFilterScript loads one script into the editor. It is the picker's htmx
// target and returns the whole section so the active marker and editor agree.
func (s *Server) handleFilterScript(w http.ResponseWriter, r *http.Request) {
	user, ok := UserFromContext(r.Context())
	if !ok {
		http.Redirect(w, r, "/login", http.StatusSeeOther)
		return
	}
	page := s.filtersView(r.Context(), user, strings.TrimSpace(r.URL.Query().Get("script")))
	s.renderFilters(w, r, page, http.StatusOK)
}

// handleFilterSave stores the raw editor's script (PUTSCRIPT) and re-renders.
// A compile failure is surfaced as an error and the submitted content is kept,
// so the user never loses an edit the server refused.
func (s *Server) handleFilterSave(w http.ResponseWriter, r *http.Request) {
	user, page, ok := s.beginFilterWrite(w, r)
	if !ok {
		return
	}
	name := strings.TrimSpace(r.FormValue("name"))
	content := r.FormValue("content")
	page.Script = content
	page.Selected = name
	if name == "" {
		page.Error = "Give the script a name before saving."
		s.renderFilters(w, r, page, http.StatusOK)
		return
	}
	warnings, err := s.filters.Save(r.Context(), user.Username, user.Password, name, content)
	if err != nil {
		page.Error = filterError(r.Context(), s, "save filter script", err)
		s.renderFilters(w, r, page, http.StatusOK)
		return
	}
	page.Warnings = warnings
	page.Notice = fmt.Sprintf("Script %q saved.", name)
	s.reloadFilters(r.Context(), user, &page, name)
	s.renderFilters(w, r, page, http.StatusOK)
}

// handleFilterCheck validates the raw editor's script (CHECKSCRIPT) without
// storing it, surfacing warnings or a compile failure.
func (s *Server) handleFilterCheck(w http.ResponseWriter, r *http.Request) {
	user, page, ok := s.beginFilterWrite(w, r)
	if !ok {
		return
	}
	page.Script = r.FormValue("content")
	page.Selected = strings.TrimSpace(r.FormValue("name"))
	warnings, err := s.filters.Check(r.Context(), user.Username, user.Password, page.Script)
	if err != nil {
		page.Error = filterError(r.Context(), s, "check filter script", err)
		s.renderFilters(w, r, page, http.StatusOK)
		return
	}
	if warnings != "" {
		page.Warnings = warnings
		page.Notice = "The script compiles, with warnings."
	} else {
		page.Notice = "The script compiles cleanly."
	}
	s.renderFilters(w, r, page, http.StatusOK)
}

// handleFilterActivate makes a script active (SETACTIVE) and re-renders.
func (s *Server) handleFilterActivate(w http.ResponseWriter, r *http.Request) {
	user, page, ok := s.beginFilterWrite(w, r)
	if !ok {
		return
	}
	name := strings.TrimSpace(r.FormValue("name"))
	if err := s.filters.Activate(r.Context(), user.Username, user.Password, name); err != nil {
		page.Error = filterError(r.Context(), s, "activate filter script", err)
		s.renderFilters(w, r, page, http.StatusOK)
		return
	}
	if name == "" {
		page.Notice = "All scripts deactivated."
	} else {
		page.Notice = fmt.Sprintf("Script %q activated.", name)
	}
	s.reloadFilters(r.Context(), user, &page, name)
	s.renderFilters(w, r, page, http.StatusOK)
}

// filterDeleteConfirmView is the render model for the Sieve-script delete
// confirmation fragment: which script would go, whether it is the active one,
// and the editor it returns to on Cancel.
type filterDeleteConfirmView struct {
	CSRFToken string
	Name      string
	Active    bool
	CancelURL string
}

// DeleteConfirmURL is the GET confirmation the picker's Delete control opens
// for the script the editor has loaded.
func (p filtersPage) DeleteConfirmURL() string {
	return filterDeleteConfirmURL(p.Selected)
}

// filterDeleteConfirmURL is the GET confirmation endpoint for one script.
func filterDeleteConfirmURL(name string) string {
	return "/filters/delete/confirm?script=" + url.QueryEscape(name)
}

// filtersScriptURL is the filter editor showing name, the confirmation's
// Cancel target.
func filtersScriptURL(name string) string {
	return "/filters?script=" + url.QueryEscape(name)
}

// handleFilterDeleteConfirm renders the delete confirmation for one script, so
// Delete asks before it removes it from the mail server. The POST route it
// submits to is unchanged, and nothing here writes.
func (s *Server) handleFilterDeleteConfirm(w http.ResponseWriter, r *http.Request) {
	user, ok := UserFromContext(r.Context())
	if !ok {
		http.Redirect(w, r, "/login", http.StatusSeeOther)
		return
	}
	// A confirmation that cannot name its script sends the user back to the
	// editor with the reason, so the picker still works from there.
	name := strings.TrimSpace(r.URL.Query().Get("script"))
	showEditor := func(message string) {
		page := s.filtersView(r.Context(), user, name)
		page.Error = message
		s.renderFilters(w, r, page, http.StatusOK)
	}
	if name == "" {
		showEditor("Select a script to delete.")
		return
	}
	if s.filters == nil {
		showEditor("")
		return
	}
	snap, err := s.filters.Load(r.Context(), user.Username, user.Password, name)
	if err != nil {
		showEditor(filterError(r.Context(), s, "load filter script", err))
		return
	}
	active, found := false, false
	for _, script := range snap.Scripts {
		if script.Name == name {
			active, found = script.Active, true
			break
		}
	}
	if !found {
		showEditor("That script could not be found. Please reload the page and try again.")
		return
	}
	view := filterDeleteConfirmView{
		CSRFToken: user.CSRFToken,
		Name:      name,
		Active:    active,
		CancelURL: filtersScriptURL(name),
	}
	if err := s.render.Render(w, r, "filter-delete-confirm", view); err != nil {
		s.logger.ErrorContext(r.Context(), "render filter delete confirmation",
			"request_id", RequestID(r.Context()), "error", err)
		s.renderError(w, r, http.StatusInternalServerError, "")
	}
}

// handleFilterDelete removes a script (DELETESCRIPT) and re-renders.
func (s *Server) handleFilterDelete(w http.ResponseWriter, r *http.Request) {
	user, page, ok := s.beginFilterWrite(w, r)
	if !ok {
		return
	}
	name := strings.TrimSpace(r.FormValue("name"))
	if name == "" {
		page.Error = "Select a script to delete."
		s.renderFilters(w, r, page, http.StatusOK)
		return
	}
	if err := s.filters.Delete(r.Context(), user.Username, user.Password, name); err != nil {
		page.Error = filterError(r.Context(), s, "delete filter script", err)
		s.renderFilters(w, r, page, http.StatusOK)
		return
	}
	page.Notice = fmt.Sprintf("Script %q deleted.", name)
	s.reloadFilters(r.Context(), user, &page, "")
	s.renderFilters(w, r, page, http.StatusOK)
}

// handleFilterBuild services the rules builder: "add" appends an empty rule,
// "generate" renders the rules to Sieve and hands the result to the raw editor.
// Neither touches the server; the generated script is still saved with Save.
func (s *Server) handleFilterBuild(w http.ResponseWriter, r *http.Request) {
	_, page, ok := s.beginFilterWrite(w, r)
	if !ok {
		return
	}
	page.Rules = submittedRules(r)
	// Preserve the editor so an unsaved script is not lost when the builder is
	// adjusted.
	page.Script = r.FormValue("content")
	page.Selected = strings.TrimSpace(r.FormValue("name"))

	switch r.FormValue("builder_action") {
	case "add":
		if len(page.Rules) < maxBuilderRules {
			page.Rules = append(page.Rules, filterRuleForm{})
		}
		page.Notice = "Added a rule."
	case "generate":
		script, err := managesieve.BuildScript(rulesToModel(page.Rules))
		if err != nil {
			page.Error = "The rules builder could not generate Sieve: " + err.Error()
			break
		}
		page.Script = script
		page.Notice = "Generated Sieve from the rules; review it and save."
	default:
		page.Error = "Unknown builder action."
	}
	s.renderFilters(w, r, page, http.StatusOK)
}

// beginFilterWrite loads the authenticated user, parses the CSRF-guarded form
// and returns the page the write will re-render. It writes the response itself
// and reports false when the write must not proceed: on a CSRF failure, and when
// the store could not be read — a write's page cannot report a script's fate
// without knowing the account, so it fails fast with the load error and the
// submitted text rather than dialing a second time. A true return therefore
// implies a wired store and a loaded list.
func (s *Server) beginFilterWrite(w http.ResponseWriter, r *http.Request) (*AuthUser, filtersPage, bool) {
	user, ok := UserFromContext(r.Context())
	if !ok {
		http.Redirect(w, r, "/login", http.StatusSeeOther)
		return nil, filtersPage{}, false
	}
	if err := r.ParseForm(); err != nil || !validCSRF(r, user.CSRFToken) {
		s.renderError(w, r, http.StatusForbidden, sessionExpiredError)
		return nil, filtersPage{}, false
	}
	// A write's re-render carries the same script list the editor's picker shows,
	// so a rejected save or activate cannot land beside an empty "(no scripts
	// yet)" picker.
	submittedName := strings.TrimSpace(r.FormValue("name"))
	page := s.filtersView(r.Context(), user, submittedName)
	page.Rules = submittedRules(r)
	// The submitted textarea is echoed here rather than in each handler: a write's
	// page must never be missing the text the user typed, and the branch that
	// renders when the load above failed has no editor of its own.
	if content := r.FormValue("content"); content != "" {
		page.Script = content
		page.Submitted = true
	}
	if !page.Loaded {
		// Nothing was read from the store and nothing was sent to it: say that, and
		// keep the draft. Retrying is a fresh load, and the draft's form re-submits
		// to /filters/save once the server answers — both work without JS. With no
		// list there is no selection to take, so the submitted name is the name.
		page.Selected = submittedName
		s.renderFilters(w, r, page, http.StatusOK)
		return user, page, false
	}
	return user, page, true
}

// filtersView loads the account's scripts and builds the editor view model.
func (s *Server) filtersView(ctx context.Context, user *AuthUser, selected string) filtersPage {
	page := filtersPage{
		CSRFToken: user.CSRFToken,
		Available: s.filters != nil,
		Rules:     []filterRuleForm{{}},
	}
	if s.filters == nil {
		return page
	}
	s.reloadFilters(ctx, user, &page, selected)
	return page
}

// reloadFilters fills the page from the store, preserving the rules the builder
// already holds. A load failure is reported as an error rather than failing the
// page.
func (s *Server) reloadFilters(ctx context.Context, user *AuthUser, page *filtersPage, selected string) {
	if s.filters == nil {
		return
	}
	snap, err := s.filters.Load(ctx, user.Username, user.Password, selected)
	if err != nil {
		page.Loaded = false
		page.Error = filterError(ctx, s, "load filter scripts", err)
		return
	}
	page.Loaded = true
	// The load answered, so an earlier transport error is stale: a successful
	// Activate or Delete must not render "could not be reached" beside its notice.
	// Every path that sets a write error renders without calling this function.
	page.Error = ""
	page.Extensions = snap.Extensions
	page.Selected = snap.Selected
	page.Script = snap.Content
	page.Scripts = make([]filterScript, len(snap.Scripts))
	for i, sc := range snap.Scripts {
		page.Scripts[i] = filterScript{Name: sc.Name, Active: sc.Active, Selected: sc.Name == snap.Selected}
	}
}

// filterError turns a store error into a user-facing message and logs the
// underlying failure. A server refusal (typically a Sieve compile failure) is
// shown verbatim so a broken script is never silently dropped; a transport
// failure is reported as a reachability problem.
func filterError(ctx context.Context, s *Server, action string, err error) string {
	var serr *managesieve.ServerError
	if errors.As(err, &serr) {
		return serr.Response
	}
	// A name the Sieve protocol cannot carry is the user's to fix, so it gets a
	// sentence that says what to change rather than the generic failure line.
	if errors.Is(err, managesieve.ErrScriptName) {
		return "A script name cannot contain a line break or a NUL character."
	}
	s.logger.ErrorContext(ctx, action,
		"request_id", RequestID(ctx), "error", err)
	if errors.Is(err, managesieve.ErrDial) || errors.Is(err, managesieve.ErrConn) {
		return "The filter server could not be reached. Please try again."
	}
	return "The filter operation failed. Please try again."
}

// submittedRules parses the builder's indexed rule fields, capped at
// maxBuilderRules. At least one row is always returned so the builder renders.
func submittedRules(r *http.Request) []filterRuleForm {
	n, _ := strconv.Atoi(strings.TrimSpace(r.FormValue("rule_count")))
	n = min(max(n, 1), maxBuilderRules)
	rules := make([]filterRuleForm, 0, n)
	for i := range n {
		get := func(field string) string {
			return strings.TrimSpace(r.FormValue(field + "_" + strconv.Itoa(i)))
		}
		rules = append(rules, filterRuleForm{
			Field:   get("field"),
			Op:      get("op"),
			Key:     get("key"),
			Value:   get("value"),
			Action:  get("action"),
			Target:  get("target"),
			Message: get("message"),
			Stop:    r.FormValue("stop_"+strconv.Itoa(i)) != "",
		})
	}
	return rules
}

// rulesToModel maps the builder rows onto the generator's rule model.
func rulesToModel(rows []filterRuleForm) []managesieve.Rule {
	rules := make([]managesieve.Rule, len(rows))
	for i, row := range rows {
		rules[i] = row.rule()
	}
	return rules
}

// renderFilters renders the filter editor, logging a template failure rather
// than emitting a half-written response.
func (s *Server) renderFilters(w http.ResponseWriter, r *http.Request, view filtersPage, status int) {
	if err := s.render.RenderStatus(w, r, status, "filters", view); err != nil {
		s.logger.ErrorContext(r.Context(), "render filters page",
			"request_id", RequestID(r.Context()), "error", err)
		s.renderError(w, r, http.StatusInternalServerError, "")
	}
}
