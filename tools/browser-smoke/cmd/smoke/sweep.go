package main

// sweep.go is the start-of-run cleanup the probe's own `defer`s cannot be.
//
// Every probe row the checks create is removed by a deferred cleanup, so a run
// that reaches its end leaves nothing behind. A run that is killed, times out
// (the watchdog exits) or crashes never reaches those defers, and its rows stay
// on the test account for good: one interrupted evening left 5 spike-contact-*
// contacts and 156 spike-event-*/spike-grid-* events behind. So before any
// check runs, the probe sweeps the previous run's debris: it signs in over HTTP,
// enumerates the address book, the calendar, the Sieve scripts and the settings
// identities, and deletes the rows carrying a probe prefix.
//
// Cleanup is not the thing under test, so it does not drive the UI: 156 events
// pressed through a browser would take minutes and could itself be interrupted,
// which is the failure being fixed. It talks to the app's own rendered forms
// instead — session cookie and CSRF token scraped from a page, then the same
// POST routes the buttons submit. A row is only ever deleted when its name
// carries a probe prefix; anything else is left alone and reported.
//
// It is bounded and loud: a whole-sweep budget, a per-request timeout, a cap on
// deletions, and a re-enumeration after the deletes so the line reports what is
// verifiably gone rather than what was attempted. A cleanup that could not
// finish prints FAILED and exits nothing silent — a silent best-effort cleanup
// is how this rotted in the first place.

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"slices"
	"strings"
	"time"

	"golang.org/x/net/html"
)

// The probe namespaces every row it writes with one of these prefixes, which is
// what makes a sweep possible at all: the sweep matches only these, so it can
// never delete a real contact, event, script or identity. A probe that writes a
// row without a prefix is invisible to it — see the README.
const (
	probeContactPrefix  = "spike-contact-"
	probeEventPrefix    = "spike-event-"
	probeGridPrefix     = "spike-grid-" // covers spike-grid- and spike-grid-click-
	probeFilterPrefix   = "spike-filter-"
	probeIdentityPrefix = "spike-identity-" // settings send-as identity rows
)

// sweepEventPrefixes are the prefixes an event title may carry. A title that
// matches none is left alone.
var sweepEventPrefixes = []string{probeEventPrefix, probeGridPrefix}

const (
	// sweepBudget bounds the whole sweep, so cleanup can never eat the probe's
	// own lane.
	sweepBudget = 120 * time.Second
	// sweepRequestTimeout bounds one HTTP exchange.
	sweepRequestTimeout = 10 * time.Second
	// sweepDeleteCap bounds how many rows one run will remove. The backlog this
	// exists for is a few hundred rows; a sweep that wants more than this is
	// reporting rather than deleting.
	sweepDeleteCap = 400
	// sweepAgendaSteps is how many agenda windows the calendar is read over: the
	// current window plus that many 30-day steps back, so roughly a year of
	// debris. The agenda renders every event in its window (the month grid hides
	// all but one per cell), which is why it is the view the sweep reads.
	sweepAgendaSteps = 13
	// sweepAgendaStepDays is the width of one agenda window (agendaWindowDays in
	// the app).
	sweepAgendaStepDays = 30
	// csrfFormField is the hidden input every write's form carries.
	csrfFormField = "csrf_token"
)

// sweepEvent is one calendar row the sweep may delete: the resource path the
// app's own delete form submits, plus the occurrence scope a recurring event's
// delete must carry.
type sweepEvent struct {
	title        string
	path         string
	recurrenceID string
}

// sweepIdentity is one settings row the sweep may delete: the id its own delete
// form submits, plus the display name that decided it was a probe row.
type sweepIdentity struct {
	id   string
	name string
}

// sweepFound is what one enumeration pass over the account found.
type sweepFound struct {
	contacts   []string // address-book paths
	events     []sweepEvent
	filters    []string // script names
	identities []sweepIdentity
}

// count is how many probe rows the pass found.
func (f sweepFound) count() int {
	return len(f.contacts) + len(f.events) + len(f.filters) + len(f.identities)
}

// leftovers names every probe row the pass found, surface by surface, so a
// sweep that could not remove one says which row and where instead of only how
// many survived.
func (f sweepFound) leftovers() []string {
	named := make([]string, 0, f.count())
	for _, path := range f.contacts {
		named = append(named, fmt.Sprintf("contact %q", path))
	}
	for _, event := range f.events {
		named = append(named, fmt.Sprintf("event %q", event.title))
	}
	for _, name := range f.filters {
		named = append(named, fmt.Sprintf("filter script %q", name))
	}
	for _, identity := range f.identities {
		named = append(named, fmt.Sprintf("identity %q", identity.name))
	}
	return named
}

// sweepClient is one signed-in HTTP session against the app, used only for
// cleanup. It never logs the session cookie or the CSRF token.
type sweepClient struct {
	http    *http.Client
	base    string
	cookies sweepCookies
	token   string
	deleted int
}

// sweepCookies is the sweep's own cookie store. net/http/cookiejar refuses to
// send the app's cookies over plain http: they are `__Host-` cookies, so they
// carry Secure, and the jar only returns a Secure cookie over https. A browser
// accepts them on http://127.0.0.1 because it treats the loopback origin as
// trustworthy; the sweep is not a browser, so it keeps the jar itself.
type sweepCookies map[string]string

// absorb records the cookies a response set.
func (c sweepCookies) absorb(resp *http.Response) {
	for _, line := range resp.Header.Values("Set-Cookie") {
		cookie, err := http.ParseSetCookie(line)
		if err != nil {
			continue
		}
		// An expired cookie is a deletion.
		if cookie.MaxAge < 0 || (!cookie.Expires.IsZero() && cookie.Expires.Before(time.Now())) {
			delete(c, cookie.Name)
			continue
		}
		c[cookie.Name] = cookie.Value
	}
}

// header is the Cookie header value for the recorded cookies.
func (c sweepCookies) header() string {
	parts := make([]string, 0, len(c))
	for name, value := range c {
		parts = append(parts, name+"="+value)
	}
	slices.Sort(parts)
	return strings.Join(parts, "; ")
}

// sweepResult is what one sweep did, category by category: how many rows of
// each kind it removed, how many probe rows it verified left, and what kept it
// from finishing. sweepProbeRows prints its one line from it; -selftest asserts
// on it, because a delete path that has never run is indistinguishable from one
// that throws.
type sweepResult struct {
	contacts   int // contacts removed
	events     int // calendar events removed
	filters    int // Sieve scripts removed
	identities int // settings identities removed
	left       int // probe rows still listed after the sweep
	// leftovers names the rows counted by left, surface by surface.
	leftovers []string
	problems  []string
}

// failed reports whether the sweep could not finish its job.
func (r sweepResult) failed() bool { return len(r.problems) > 0 }

// checkVerdict is the sweep as a check: the status the run's summary carries
// and the evidence line beside it. A sweep that left a probe row behind, or
// whose deletes the app refused, fails the run that follows it — the state it
// could not remove is exactly what makes a later check's row count or its
// "nothing left behind" assertion lie.
func (r sweepResult) checkVerdict() (status, evidence string) {
	evidence = r.countsLine()
	if r.failed() {
		return "FAIL", evidence + ": " + strings.Join(r.problems, "; ")
	}
	return "PASS", evidence
}

// countsLine is the sweep's one-line summary of what it removed and what it
// verified left. The two are kept apart on purpose: what this sweep removed is
// debris an earlier run left, and what is left is debris it could not — a sweep
// reports the second, it never deletes past it to make the line read zero.
func (r sweepResult) countsLine() string {
	return fmt.Sprintf("removed %d contacts, %d events, %d filter scripts, %d identities; verified %d probe rows left",
		r.contacts, r.events, r.filters, r.identities, r.left)
}

// sweepProbeRows removes the probe rows an interrupted run left behind and
// prints one line saying what it removed and what it verified. Failures are
// reported, never swallowed: the line and stderr say FAILED and why.
func sweepProbeRows(base, user, pass string) sweepResult {
	ctx, cancel := context.WithTimeout(context.Background(), sweepBudget)
	defer cancel()

	c := newSweepClient(base)
	if err := c.signIn(ctx, user, pass); err != nil {
		reportSweep("FAILED (sign-in: " + err.Error() + ")")
		return sweepResult{problems: []string{"sign-in: " + err.Error()}}
	}

	before, problems := c.scan(ctx)
	if before.count() > 0 {
		problems = append(problems, c.remove(ctx, before)...)
	}
	// Re-read the account so the line reports what is gone rather than what was
	// asked for: the deletes submit the same forms the buttons do, but only the
	// second pass can say they landed.
	after, afterProblems := c.scan(ctx)
	problems = append(problems, afterProblems...)

	result := sweepResult{
		contacts:   len(before.contacts) - len(after.contacts),
		events:     len(before.events) - len(after.events),
		filters:    len(before.filters) - len(after.filters),
		identities: len(before.identities) - len(after.identities),
		left:       after.count(),
		leftovers:  after.leftovers(),
	}
	if result.left > 0 {
		// Name the survivors: a row that is still listed is diagnosable, a count
		// of one row is not.
		problems = append(problems, fmt.Sprintf("%d probe rows still listed after the sweep: %s",
			result.left, strings.Join(result.leftovers, ", ")))
	}
	result.problems = problems
	if result.failed() {
		// The counts alone once read as "removed nothing" with the reason
		// unstated: name every problem, including the deletes the app refused.
		reportSweep("FAILED (" + result.countsLine() + "): " + strings.Join(problems, "; "))
		return result
	}
	reportSweep(result.countsLine())
	return result
}

// reportSweep prints the sweep's one line, and repeats a failure on stderr so a
// run that cannot clean up is never silent.
func reportSweep(line string) {
	fmt.Printf("SWEEP  %s\n", line)
	if strings.HasPrefix(line, "FAILED") {
		fmt.Fprintln(os.Stderr, "sweep:", line)
	}
}

// newSweepClient returns a client with its own cookie store. It follows no
// redirects and bounds every exchange.
func newSweepClient(base string) *sweepClient {
	return &sweepClient{
		base: base,
		http: &http.Client{
			Timeout: sweepRequestTimeout,
			// Redirects are not followed: the sign-in answers 303 with the session
			// cookie on it, and a client that followed it would drop that cookie
			// (the standard client applies Set-Cookie through a Jar, which the
			// sweep deliberately does not use). Each step absorbs the next.
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		},
		cookies: sweepCookies{},
	}
}

// signIn posts the login form, then reads the contacts page to take the
// session's CSRF token from it. It requires that page to be the address book,
// which is the evidence over HTTP that the session really is authenticated.
func (c *sweepClient) signIn(ctx context.Context, user, pass string) error {
	page, err := c.get(ctx, "/login")
	if err != nil {
		return err
	}
	token := csrfToken(page)
	if token == "" {
		return errors.New("the sign-in page carried no CSRF token")
	}
	form := url.Values{
		"username":    {user},
		"password":    {pass},
		csrfFormField: {token},
	}
	if _, err := c.post(ctx, "/login", form); err != nil {
		return err
	}
	signedIn, err := c.get(ctx, "/contacts")
	if err != nil {
		return err
	}
	// The contacts page is the evidence of a session: an unauthenticated client is
	// redirected to /login, which carries a CSRF token of its own, so a token
	// alone would pass while every write was refused.
	if !bytes.Contains(signedIn, []byte(`id="contacts"`)) {
		return errors.New("/contacts did not render the address book: the sweep is not signed in")
	}
	c.token = csrfToken(signedIn)
	if c.token == "" {
		return errors.New("the contacts page carried no CSRF token")
	}
	return nil
}

// get fetches path and returns the body.
func (c *sweepClient) get(ctx context.Context, path string) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.base+path, nil)
	if err != nil {
		return nil, err
	}
	return c.do(req)
}

// post submits form to path. Callers check the outcome by re-reading the
// account, because an app write re-renders its page with either a notice or an
// error and both answer 200.
func (c *sweepClient) post(ctx context.Context, path string, form url.Values) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.base+path, strings.NewReader(form.Encode()))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	return c.do(req)
}

func (c *sweepClient) do(req *http.Request) ([]byte, error) {
	if header := c.cookies.header(); header != "" {
		req.Header.Set("Cookie", header)
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if cookies := resp.Header.Values("Set-Cookie"); len(cookies) > 0 {
		c.cookies.absorb(resp)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if err != nil {
		return nil, err
	}
	// A write re-renders its page and answers 200; the sign-in answers 303 and is
	// not followed, so its cookie survives on the response the sweep reads.
	if resp.StatusCode >= http.StatusBadRequest {
		return nil, fmt.Errorf("%s %s answered %s", req.Method, req.URL.Path, resp.Status)
	}
	return body, nil
}

// scan enumerates the probe rows the account still holds. Problems are returned
// rather than dropped: a page the sweep could not read is a cleanup it could not
// complete.
func (c *sweepClient) scan(ctx context.Context) (sweepFound, []string) {
	var found sweepFound
	var problems []string
	contacts, err := c.scanContacts(ctx)
	if err != nil {
		problems = append(problems, "contacts: "+err.Error())
	}
	found.contacts = contacts
	events, err := c.scanEvents(ctx)
	if err != nil {
		problems = append(problems, "calendar: "+err.Error())
	}
	found.events = events
	filters, err := c.scanFilters(ctx)
	if err != nil {
		problems = append(problems, "filters: "+err.Error())
	}
	found.filters = filters
	identities, err := c.scanIdentities(ctx)
	if err != nil {
		problems = append(problems, "identities: "+err.Error())
	}
	found.identities = identities
	return found, problems
}

// scanContacts returns the address-book path of every contact whose display name
// carries the contact prefix.
func (c *sweepClient) scanContacts(ctx context.Context) ([]string, error) {
	body, err := c.get(ctx, "/contacts")
	if err != nil {
		return nil, err
	}
	doc, err := html.Parse(strings.NewReader(string(body)))
	if err != nil {
		return nil, err
	}
	var paths []string
	for _, row := range elements(doc, "li", "contact-row") {
		name := strings.TrimSpace(textOf(firstElement(row, "span", "contact-name")))
		if !strings.HasPrefix(name, probeContactPrefix) {
			continue
		}
		// The row's Edit button carries the contact's own path, which is what the
		// delete form submits.
		path := queryValue(row, "hx-get", "path")
		if path == "" {
			return nil, fmt.Errorf("contact row %q has no path to delete", name)
		}
		paths = append(paths, path)
	}
	return paths, nil
}

// scanEvents returns every event whose title carries an event prefix, read over
// the agenda windows that cover roughly the last year. The agenda renders every
// event in its window; the month grid would hide all but one per cell.
func (c *sweepClient) scanEvents(ctx context.Context) ([]sweepEvent, error) {
	seen := map[string]bool{}
	var events []sweepEvent
	today := time.Now().UTC()
	for step := range sweepAgendaSteps {
		anchor := today.AddDate(0, 0, -sweepAgendaStepDays*step)
		path := "/calendar?view=agenda&date=" + anchor.Format("2006-01-02")
		body, err := c.get(ctx, path)
		if err != nil {
			return nil, err
		}
		doc, err := html.Parse(strings.NewReader(string(body)))
		if err != nil {
			return nil, err
		}
		for _, row := range elements(doc, "li", "calendar-event") {
			link := firstElement(row, "a", "title")
			if link == nil {
				continue
			}
			title := strings.TrimSpace(textOf(link))
			if !slices.ContainsFunc(sweepEventPrefixes, func(prefix string) bool {
				return strings.HasPrefix(title, prefix)
			}) {
				continue
			}
			href := attrOf(link, "href")
			event := sweepEvent{
				title:        title,
				path:         hrefQueryValue(href, "path"),
				recurrenceID: hrefQueryValue(href, "recurrence_id"),
			}
			if event.path == "" {
				return nil, fmt.Errorf("event %q has no path to delete", title)
			}
			// One event can appear in two windows when its occurrences straddle a
			// boundary, and a repeated delete would fail on the second.
			if seen[event.path] {
				continue
			}
			seen[event.path] = true
			events = append(events, event)
		}
	}
	return events, nil
}

// scanFilters returns every Sieve script name carrying the filter prefix. The
// picker's option values are the names; the option text may add " (active)".
func (c *sweepClient) scanFilters(ctx context.Context) ([]string, error) {
	body, err := c.get(ctx, "/filters")
	if err != nil {
		return nil, err
	}
	doc, err := html.Parse(strings.NewReader(string(body)))
	if err != nil {
		return nil, err
	}
	selectNode := elementByID(doc, "filters-script-select")
	if selectNode == nil {
		// No picker means no script this account can see (no ManageSieve server, a
		// failed load, or no scripts yet): there is nothing to sweep.
		return nil, nil
	}
	var names []string
	for _, option := range elements(selectNode, "option", "") {
		name := attrOf(option, "value")
		if strings.HasPrefix(name, probeFilterPrefix) {
			names = append(names, name)
		}
	}
	return names, nil
}

// scanIdentities returns every send-as identity on the settings page whose
// display name carries the identity prefix. The page renders one form per
// stored row id, plus the add form, whose identity_id is 0 and which is not a
// row.
func (c *sweepClient) scanIdentities(ctx context.Context) ([]sweepIdentity, error) {
	body, err := c.get(ctx, "/settings")
	if err != nil {
		return nil, err
	}
	doc, err := html.Parse(strings.NewReader(string(body)))
	if err != nil {
		return nil, err
	}
	var identities []sweepIdentity
	for _, form := range elements(doc, "form", "identity-form") {
		id := formInputValue(form, "identity_id")
		if id == "" || id == "0" {
			// The add form posts identity_id 0: it is not a row to delete.
			continue
		}
		name := formInputValue(form, "display_name")
		if !strings.HasPrefix(name, probeIdentityPrefix) {
			continue
		}
		identities = append(identities, sweepIdentity{id: id, name: name})
	}
	return identities, nil
}

// formInputValue returns the value of the input named name inside form, or "".
func formInputValue(form *html.Node, name string) string {
	for _, input := range elements(form, "input", "") {
		if attrOf(input, "name") == name {
			return attrOf(input, "value")
		}
	}
	return ""
}

// remove deletes the rows a scan found, up to the per-run cap, and returns what
// it could not finish. Every write answers 200 with its own page plus either a
// notice or an error, so a delete is only reported as attempted: the refusal is
// read out of the re-rendered page, and the re-scan after remove is what says it
// landed. A delete that answered 200 with "The contact could not be deleted."
// and was read as success is exactly how a sweep came to print "removed 0 ...
// verified 1 probe rows left" with no reason attached.
func (c *sweepClient) remove(ctx context.Context, found sweepFound) []string {
	var problems []string
	for _, path := range found.contacts {
		if !c.take() {
			problems = append(problems, fmt.Sprintf("deletion cap (%d) reached", sweepDeleteCap))
			return problems
		}
		form := url.Values{csrfFormField: {c.token}, "path": {path}}
		body, err := c.post(ctx, "/contacts/delete", form)
		if err != nil {
			problems = append(problems, "delete contact: "+err.Error())
			continue
		}
		if msg := pageError(body); msg != "" {
			problems = append(problems, fmt.Sprintf("delete contact %q: %s", path, msg))
		}
	}
	for _, event := range found.events {
		if !c.take() {
			problems = append(problems, fmt.Sprintf("deletion cap (%d) reached", sweepDeleteCap))
			return problems
		}
		form := url.Values{csrfFormField: {c.token}, "path": {event.path}}
		if event.recurrenceID != "" {
			// A recurring event's delete must state its scope. Cleanup wants the whole
			// resource, not the one occurrence the agenda link happened to name; the
			// probe creates no recurring events, so this is the path a probe would
			// take if one ever did.
			form.Set("scope", "series")
		}
		body, err := c.post(ctx, "/calendar/delete", form)
		if err != nil {
			problems = append(problems, "delete event: "+err.Error())
			continue
		}
		if msg := pageError(body); msg != "" {
			problems = append(problems, fmt.Sprintf("delete event %q: %s", event.title, msg))
		}
	}
	for _, name := range found.filters {
		if !c.take() {
			problems = append(problems, fmt.Sprintf("deletion cap (%d) reached", sweepDeleteCap))
			return problems
		}
		form := url.Values{csrfFormField: {c.token}, "name": {name}}
		body, err := c.post(ctx, "/filters/delete", form)
		if err != nil {
			problems = append(problems, "delete filter script: "+err.Error())
			continue
		}
		if msg := pageError(body); msg != "" {
			problems = append(problems, fmt.Sprintf("delete filter script %q: %s", name, msg))
		}
	}
	for _, identity := range found.identities {
		if !c.take() {
			problems = append(problems, fmt.Sprintf("deletion cap (%d) reached", sweepDeleteCap))
			return problems
		}
		form := url.Values{csrfFormField: {c.token}, "identity_id": {identity.id}}
		body, err := c.post(ctx, "/settings/identities/delete", form)
		if err != nil {
			problems = append(problems, "delete identity: "+err.Error())
			continue
		}
		if msg := pageError(body); msg != "" {
			problems = append(problems, fmt.Sprintf("delete identity %q: %s", identity.name, msg))
		}
	}
	return problems
}

// take claims one deletion from the per-run cap.
func (c *sweepClient) take() bool {
	if c.deleted >= sweepDeleteCap {
		return false
	}
	c.deleted++
	return true
}

// csrfToken returns the CSRF token the page's forms carry.
func csrfToken(body []byte) string {
	doc, err := html.Parse(strings.NewReader(string(body)))
	if err != nil {
		return ""
	}
	for _, input := range elements(doc, "input", "") {
		if attrOf(input, "name") == csrfFormField {
			return attrOf(input, "value")
		}
	}
	return ""
}

// elements returns every element under n with the given tag that carries class
// (an empty class matches every element of the tag).
func elements(n *html.Node, tag, class string) []*html.Node {
	var out []*html.Node
	var walk func(*html.Node)
	walk = func(node *html.Node) {
		for child := node.FirstChild; child != nil; child = child.NextSibling {
			if child.Type == html.ElementNode && child.Data == tag {
				if class == "" || hasClass(child, class) {
					out = append(out, child)
				}
			}
			walk(child)
		}
	}
	walk(n)
	return out
}

// firstElement returns the first element under n matching tag and class, or nil.
func firstElement(n *html.Node, tag, class string) *html.Node {
	if n == nil {
		return nil
	}
	found := elements(n, tag, class)
	if len(found) == 0 {
		return nil
	}
	return found[0]
}

// elementByID returns the element whose id is id, or nil.
func elementByID(n *html.Node, id string) *html.Node {
	var found *html.Node
	var walk func(*html.Node)
	walk = func(node *html.Node) {
		for child := node.FirstChild; child != nil && found == nil; child = child.NextSibling {
			if child.Type == html.ElementNode && attrOf(child, "id") == id {
				found = child
				return
			}
			walk(child)
		}
	}
	walk(n)
	return found
}

// hasClass reports whether n's class attribute lists class.
func hasClass(n *html.Node, class string) bool {
	return slices.Contains(strings.Fields(attrOf(n, "class")), class)
}

// attrOf returns n's attribute value, or "".
func attrOf(n *html.Node, name string) string {
	if n == nil {
		return ""
	}
	for _, a := range n.Attr {
		if a.Key == name {
			return a.Val
		}
	}
	return ""
}

// textOf returns the concatenated text under n.
func textOf(n *html.Node) string {
	if n == nil {
		return ""
	}
	var b strings.Builder
	var walk func(*html.Node)
	walk = func(node *html.Node) {
		if node.Type == html.TextNode {
			b.WriteString(node.Data)
		}
		for child := node.FirstChild; child != nil; child = child.NextSibling {
			walk(child)
		}
	}
	walk(n)
	return b.String()
}

// queryValue returns the value of key in the query string of the href-like
// attribute attr on any element under n.
func queryValue(n *html.Node, attr, key string) string {
	var found string
	var walk func(*html.Node)
	walk = func(node *html.Node) {
		for child := node.FirstChild; child != nil && found == ""; child = child.NextSibling {
			if child.Type == html.ElementNode {
				if v := attrOf(child, attr); v != "" {
					found = hrefQueryValue(v, key)
				}
			}
			walk(child)
		}
	}
	walk(n)
	return found
}

// hrefQueryValue returns the value of key in href's query string.
func hrefQueryValue(href, key string) string {
	_, rawQuery, ok := strings.Cut(href, "?")
	if !ok {
		return ""
	}
	values, err := url.ParseQuery(rawQuery)
	if err != nil {
		return ""
	}
	return values.Get(key)
}

// sweepSelfTest proves every delete path the sweep owns, on demand (`-selftest`).
//
// The filter-script branch has never run in an ordinary sweep: no probe leaves a
// `spike-filter-*` script behind for it to find. A deletion path that has never
// executed is indistinguishable from one that throws immediately, and that is
// the wrong thing to leave untested in the tool that exists to clean up after
// failures. So this creates one prefix-namespaced row per category over the same
// HTTP routes the sweep deletes through, runs the normal sweep, and asserts that
// the sweep reported each category and that every row it created is gone.
//
// The rows it creates are ordinary probe rows: an interrupted selftest leaves
// debris the next run's sweep removes.
func sweepSelfTest(base, user, pass string) error {
	ctx, cancel := context.WithTimeout(context.Background(), sweepBudget)
	defer cancel()

	c := newSweepClient(base)
	if err := c.signIn(ctx, user, pass); err != nil {
		return fmt.Errorf("sign-in: %w", err)
	}

	// One run tag for all four rows, so a rerun never collides with the last.
	stamp := fmt.Sprintf("%s-%d", time.Now().Format("20060102-150405"), os.Getpid())
	contactName := probeContactPrefix + "selftest-" + stamp
	eventTitle := probeEventPrefix + "selftest-" + stamp
	filterName := probeFilterPrefix + "selftest-" + stamp
	identityName := probeIdentityPrefix + "selftest-" + stamp

	contactPath, err := c.createSelfTestContact(ctx, contactName)
	if err != nil {
		return fmt.Errorf("create contact %q: %w", contactName, err)
	}
	fmt.Printf("SELFTEST create contact       %s\n", contactName)
	if err := c.createSelfTestEvent(ctx, eventTitle); err != nil {
		return fmt.Errorf("create event %q: %w", eventTitle, err)
	}
	fmt.Printf("SELFTEST create event         %s\n", eventTitle)
	if err := c.createSelfTestFilter(ctx, filterName); err != nil {
		return fmt.Errorf("create filter script %q: %w", filterName, err)
	}
	fmt.Printf("SELFTEST create filter script %s\n", filterName)
	if err := c.createSelfTestIdentity(ctx, identityName); err != nil {
		return fmt.Errorf("create identity %q: %w", identityName, err)
	}
	fmt.Printf("SELFTEST create identity      %s\n", identityName)

	// The sweep under test, unchanged and with its usual line and bounds.
	swept := sweepProbeRows(base, user, pass)
	if swept.failed() {
		return fmt.Errorf("the sweep reported a failure: %s", strings.Join(swept.problems, "; "))
	}
	if swept.contacts < 1 || swept.events < 1 || swept.filters < 1 || swept.identities < 1 {
		return fmt.Errorf("the sweep reported removing %d contacts, %d events, %d filter scripts and %d identities, but the selftest created one of each",
			swept.contacts, swept.events, swept.filters, swept.identities)
	}

	// Assert the rows themselves are gone, rather than trusting the counts: the
	// selftest's own client re-reads the four surfaces.
	after, problems := c.scan(ctx)
	if len(problems) > 0 {
		return errors.New("re-read after the sweep: " + strings.Join(problems, "; "))
	}
	if slices.Contains(after.contacts, contactPath) {
		return fmt.Errorf("contact %q is still in the address book after the sweep", contactName)
	}
	if slices.ContainsFunc(after.events, func(event sweepEvent) bool { return event.title == eventTitle }) {
		return fmt.Errorf("event %q is still on the calendar after the sweep", eventTitle)
	}
	if slices.Contains(after.filters, filterName) {
		return fmt.Errorf("filter script %q is still on the account after the sweep", filterName)
	}
	if slices.ContainsFunc(after.identities, func(identity sweepIdentity) bool { return identity.name == identityName }) {
		return fmt.Errorf("identity %q is still on the settings page after the sweep", identityName)
	}
	fmt.Printf("SELFTEST verify contact       %s gone\n", contactName)
	fmt.Printf("SELFTEST verify event         %s gone\n", eventTitle)
	fmt.Printf("SELFTEST verify filter script %s gone\n", filterName)
	fmt.Printf("SELFTEST verify identity      %s gone\n", identityName)
	fmt.Println("SELFTEST PASS: all four delete paths created, swept and verified a probe row")
	return nil
}

// createSelfTestContact posts the address book's own save form and returns the
// path of the contact it created. The save route re-renders its section rather
// than redirecting, so the created path is read back from a second scan: the
// form submits no path, and the store assigns one.
func (c *sweepClient) createSelfTestContact(ctx context.Context, name string) (string, error) {
	before, err := c.scanContacts(ctx)
	if err != nil {
		return "", err
	}
	form := url.Values{
		csrfFormField:  {c.token},
		"display_name": {name},
		"emails":       {name + "@example.test"},
	}
	body, err := c.post(ctx, "/contacts/save", form)
	if err != nil {
		return "", err
	}
	if msg := pageError(body); msg != "" {
		return "", errors.New("the address book refused the create: " + msg)
	}
	after, err := c.scanContacts(ctx)
	if err != nil {
		return "", err
	}
	for _, path := range after {
		if !slices.Contains(before, path) {
			return path, nil
		}
	}
	return "", errors.New("the contact was not on the address book after its create")
}

// createSelfTestEvent posts the calendar's new-event form for one timed hour
// today, which is inside the agenda window the sweep reads.
func (c *sweepClient) createSelfTestEvent(ctx context.Context, title string) error {
	calendarPath, err := c.firstCalendarPath(ctx)
	if err != nil {
		return err
	}
	day := time.Now().UTC().Format("2006-01-02")
	form := url.Values{
		csrfFormField: {c.token},
		"title":       {title},
		"calendar":    {calendarPath},
		"timezone":    {"UTC"},
		"from":        {day + "T09:00"},
		"to":          {day + "T10:00"},
	}
	body, err := c.post(ctx, "/calendar/save", form)
	if err != nil {
		return err
	}
	if msg := pageError(body); msg != "" {
		return errors.New("the calendar refused the create: " + msg)
	}
	return nil
}

// createSelfTestIdentity posts the settings page's own add-identity form, so the
// row exists in the store the sweep reads and deletes through its own route.
func (c *sweepClient) createSelfTestIdentity(ctx context.Context, name string) error {
	form := url.Values{
		csrfFormField:  {c.token},
		"identity_id":  {"0"},
		"display_name": {name},
		"address":      {name + "@example.test"},
	}
	body, err := c.post(ctx, "/settings/identities", form)
	if err != nil {
		return err
	}
	if msg := pageError(body); msg != "" {
		return errors.New("the settings page refused the create: " + msg)
	}
	identities, err := c.scanIdentities(ctx)
	if err != nil {
		return err
	}
	if !slices.ContainsFunc(identities, func(identity sweepIdentity) bool { return identity.name == name }) {
		return errors.New("the identity was not on the settings page after its create")
	}
	return nil
}

// createSelfTestFilter posts the filters page's own save form with a script that
// compiles, so the row exists in the Sieve store the sweep reads.
func (c *sweepClient) createSelfTestFilter(ctx context.Context, name string) error {
	form := url.Values{
		csrfFormField: {c.token},
		"name":        {name},
		"content":     {"require \"fileinto\";\nif header :contains \"subject\" \"" + name + "\" { fileinto \"INBOX\"; }\n"},
	}
	body, err := c.post(ctx, "/filters/save", form)
	if err != nil {
		return err
	}
	if msg := pageError(body); msg != "" {
		return errors.New("the filters page refused the create: " + msg)
	}
	return nil
}

// firstCalendarPath returns the path of the first calendar the calendar page's
// legend offers, which is what the new-event form's select would submit. The
// legend is always rendered; the new-event form only while it is open.
func (c *sweepClient) firstCalendarPath(ctx context.Context) (string, error) {
	body, err := c.get(ctx, "/calendar")
	if err != nil {
		return "", err
	}
	doc, err := html.Parse(strings.NewReader(string(body)))
	if err != nil {
		return "", err
	}
	for _, input := range elements(doc, "input", "") {
		if attrOf(input, "name") == "calendar_path" {
			if path := attrOf(input, "value"); path != "" {
				return path, nil
			}
		}
	}
	return "", errors.New("/calendar listed no calendar to create an event in")
}

// pageError returns the text of the error paragraph a refused write renders, or
// "" when the page carries none. Every write route answers 200 with its own page
// plus an error notice, so the status alone cannot tell a refusal from a save.
func pageError(body []byte) string {
	doc, err := html.Parse(strings.NewReader(string(body)))
	if err != nil {
		return ""
	}
	for _, class := range []string{"contacts-error", "calendar-error", "filters-error", "settings-error", "settings-field-error"} {
		if node := firstElement(doc, "p", class); node != nil {
			return strings.TrimSpace(textOf(node))
		}
	}
	return ""
}
