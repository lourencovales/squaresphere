package main

// fixture.go provisions the one piece of state the agenda route needs and no
// stylesheet can carry: a calendar event inside the agenda's forward window.
//
// /calendar?view=agenda renders a day heading only for a day that has an event,
// and the route's ready selector is that heading. With an empty window the page
// renders its empty state instantly and `.calendar-day` never matches, so the
// route's step spends its whole budget in WaitVisible and the run aborts with
// exit 2 and no metrics at all — for every route, not just this one.
//
// That is not an app defect: an empty agenda rendering "No events in the next 30
// days." is correct, and the page settles at once. Nor is it a timeout to raise:
// waiting longer cannot make a heading exist. It is a fixture the harness needs
// and never provisioned. The baseline's provenance used to say "one event in
// test1's calendar", which is a hand-made, date-sensitive precondition: the
// events that let the capture run on 2026-12-01 were yesterday's by 2026-12-02,
// the agenda window starts at today, and the guard stopped completing while
// nothing about the app had changed.
//
// So the run puts its own event in place through the app's own form and removes
// it again, the way cmd/smoke provisions the rows its checks need. The event is
// dated tomorrow at noon, which is inside [today, today+30) whenever the run
// starts, and it is named for a day that is never pinned: a date that ages out is
// exactly what broke this. Its title carries the module's `spike-event-` prefix,
// so a killed run's leftover is still deleted by cmd/smoke's sweep (see the
// README's prefix rule).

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

const (
	// agendaFixtureTitle names the event this run puts in the agenda's window. It
	// carries the probe's event prefix on purpose: a run that is killed between
	// creating it and removing it leaves a row the next smoke sweep can find.
	agendaFixtureTitle = "spike-event-geometry-agenda"
	// csrfFormField is the hidden input every write's form carries.
	csrfFormField = "csrf_token"
	// fixtureBudget bounds provisioning and cleanup together. The fixture is a
	// precondition, not the measurement, so it may never eat the run's lane.
	fixtureBudget = 60 * time.Second
	// fixtureRequestTimeout bounds one HTTP exchange with the app.
	fixtureRequestTimeout = 20 * time.Second
)

// agendaFixture is one signed-in HTTP session used only to put the agenda's
// required event in place and take it out again. It never logs the session
// cookie or the CSRF token.
type agendaFixture struct {
	http    *http.Client
	base    string
	cookies fixtureCookies
	token   string
	path    string
}

// fixtureCookies is the fixture session's own cookie store. net/http/cookiejar
// refuses to send the app's cookies over plain http: they are `__Host-` cookies,
// so they carry Secure, and the jar only returns a Secure cookie over https. A
// browser accepts them on 127.0.0.1 because it treats the loopback origin as
// trustworthy; this client is not a browser, so it keeps the store itself.
type fixtureCookies map[string]string

// absorb records the cookies a response set.
func (c fixtureCookies) absorb(resp *http.Response) {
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
func (c fixtureCookies) header() string {
	parts := make([]string, 0, len(c))
	for name, value := range c {
		parts = append(parts, name+"="+value)
	}
	slices.Sort(parts)
	return strings.Join(parts, "; ")
}

// provisionAgendaFixture puts one event inside the agenda's forward window and
// returns the release that removes it. release is safe to call once, after the
// capture; a cleanup failure is reported and never changes the run's verdict,
// because the event it leaves behind is a probe row the next sweep removes.
func provisionAgendaFixture(base, user, pass string) (release func(), err error) {
	ctx, cancel := context.WithTimeout(context.Background(), fixtureBudget)
	f := newAgendaFixture(base)
	path, err := f.ensure(ctx, user, pass)
	cancel()
	if err != nil {
		return nil, err
	}
	fmt.Fprintf(os.Stderr, "geometry: agenda fixture: %q is up at %s\n",
		agendaFixtureTitle, agendaFixtureStart().Format("Mon 2 Jan 15:04"))
	return func() {
		// Cleanup takes its own budget and its own session: the capture it follows
		// runs for a minute and opens forty browsers, each of which signs in, and
		// the app keeps only five sessions per user — this session is long gone by
		// the time the event is removed.
		ctx, cancel := context.WithTimeout(context.Background(), fixtureBudget)
		defer cancel()
		f := newAgendaFixture(base)
		if err := f.signIn(ctx, user, pass); err != nil {
			fmt.Fprintln(os.Stderr, "geometry: agenda fixture: cleanup: "+err.Error())
			return
		}
		f.path = path
		if err := f.remove(ctx); err != nil {
			fmt.Fprintln(os.Stderr, "geometry: agenda fixture: cleanup: "+err.Error())
		}
	}, nil
}

// agendaFixtureStart is the moment the fixture event sits at: tomorrow at noon
// in the harness's own zone. The agenda's window is [today, today+30) local, so
// a midday event one day ahead is inside it at every hour a run can start.
func agendaFixtureStart() time.Time {
	y, m, d := time.Now().AddDate(0, 0, 1).Date()
	return time.Date(y, m, d, 12, 0, 0, 0, time.Local)
}

// newAgendaFixture returns a client with its own cookie store. It follows no
// redirects and bounds every exchange.
func newAgendaFixture(base string) *agendaFixture {
	return &agendaFixture{
		base: base,
		http: &http.Client{
			Timeout: fixtureRequestTimeout,
			// Redirects are not followed: the sign-in answers 303 with the session
			// cookie on it, and a client that followed it would drop that cookie
			// (the standard client applies Set-Cookie through a Jar, which this
			// deliberately does not use).
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		},
		cookies: fixtureCookies{},
	}
}

// ensure signs in and returns the resource path of the fixture event, creating
// it only when an earlier killed run did not already leave one in the window.
func (f *agendaFixture) ensure(ctx context.Context, user, pass string) (string, error) {
	if err := f.signIn(ctx, user, pass); err != nil {
		return "", err
	}
	agenda, err := f.get(ctx, "/calendar?view=agenda")
	if err != nil {
		return "", err
	}
	if path := fixtureEventPath(agenda); path != "" {
		return path, nil
	}
	form, err := f.get(ctx, "/calendar/new")
	if err != nil {
		return "", err
	}
	start := agendaFixtureStart()
	values := url.Values{
		csrfFormField: {f.token},
		"title":       {agendaFixtureTitle},
		// The calendar and the organizer are single-option selects on the create
		// form; posting the rendered choice is what a browser submits.
		"calendar":  {fieldValue(form, "calendar")},
		"organizer": {fieldValue(form, "organizer")},
		"from":      {start.Format("2006-01-02T15:04")},
		"to":        {start.Add(time.Hour).Format("2006-01-02T15:04")},
		"timezone":  {"UTC"},
	}
	saved, err := f.post(ctx, "/calendar/save", values)
	if err != nil {
		return "", err
	}
	path := fixtureEventPath(saved)
	if path == "" {
		return "", fmt.Errorf("the calendar accepted the save but the agenda listed no %q event", agendaFixtureTitle)
	}
	return path, nil
}

// remove deletes the fixture event and confirms it is gone, so a cleanup that
// did not land says so instead of assuming it did.
func (f *agendaFixture) remove(ctx context.Context) error {
	if f.path == "" {
		return nil
	}
	if _, err := f.post(ctx, "/calendar/delete", url.Values{
		csrfFormField: {f.token},
		"path":        {f.path},
	}); err != nil {
		return err
	}
	agenda, err := f.get(ctx, "/calendar?view=agenda")
	if err != nil {
		return err
	}
	if path := fixtureEventPath(agenda); path != "" {
		return fmt.Errorf("the fixture event is still listed at %s", path)
	}
	return nil
}

// signIn posts the login form, then reads the calendar page to take the
// session's CSRF token from it.
func (f *agendaFixture) signIn(ctx context.Context, user, pass string) error {
	page, err := f.get(ctx, "/login")
	if err != nil {
		return err
	}
	token := csrfToken(page)
	if token == "" {
		return errors.New("the sign-in page carried no CSRF token")
	}
	if _, err := f.post(ctx, "/login", url.Values{
		"username":    {user},
		"password":    {pass},
		csrfFormField: {token},
	}); err != nil {
		return err
	}
	calendar, err := f.get(ctx, "/calendar")
	if err != nil {
		return err
	}
	// The calendar section is the evidence of a session: an unauthenticated client
	// is redirected to /login, which carries a CSRF token of its own, so a token
	// alone would pass while every write was refused.
	if !bytes.Contains(calendar, []byte(`id="calendar"`)) {
		return errors.New("/calendar did not render the calendar: the fixture session is not signed in")
	}
	f.token = csrfToken(calendar)
	if f.token == "" {
		return errors.New("the calendar page carried no CSRF token")
	}
	return nil
}

// get fetches path and returns the body.
func (f *agendaFixture) get(ctx context.Context, path string) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, f.base+path, nil)
	if err != nil {
		return nil, err
	}
	return f.do(req)
}

// post submits form to path. A write re-renders its page with a notice or an
// error and both answer 200, so callers read the page rather than the status.
func (f *agendaFixture) post(ctx context.Context, path string, form url.Values) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, f.base+path, strings.NewReader(form.Encode()))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	return f.do(req)
}

func (f *agendaFixture) do(req *http.Request) ([]byte, error) {
	if header := f.cookies.header(); header != "" {
		req.Header.Set("Cookie", header)
	}
	resp, err := f.http.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if cookies := resp.Header.Values("Set-Cookie"); len(cookies) > 0 {
		f.cookies.absorb(resp)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if err != nil {
		return nil, err
	}
	if resp.StatusCode >= http.StatusBadRequest {
		return nil, fmt.Errorf("%s %s answered %s", req.Method, req.URL.Path, resp.Status)
	}
	// Only the sign-in answers a redirect. Any other one is the app sending this
	// client to /login, which means the session is gone and a write that was
	// answered with the sign-in page did not happen.
	if resp.StatusCode >= http.StatusMultipleChoices && req.URL.Path != "/login" {
		return nil, fmt.Errorf("%s %s redirected to %s (the fixture session is gone)",
			req.Method, req.URL.Path, resp.Header.Get("Location"))
	}
	return body, nil
}

// fixtureEventPath returns the resource path of the fixture event as the agenda
// lists it, or "" when the page does not list one.
func fixtureEventPath(page []byte) string {
	doc, err := html.Parse(bytes.NewReader(page))
	if err != nil {
		return ""
	}
	for _, row := range elements(doc, "li", "calendar-event") {
		link := firstElement(row, "a", "title")
		if link == nil || strings.TrimSpace(textOf(link)) != agendaFixtureTitle {
			continue
		}
		return hrefQueryValue(attrOf(link, "href"), "path")
	}
	return ""
}

// csrfToken returns the page's CSRF token, or "" when it carries none.
func csrfToken(page []byte) string {
	doc, err := html.Parse(bytes.NewReader(page))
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

// fieldValue returns the value a form control named name would submit: an
// input's value, or a select's first option.
func fieldValue(page []byte, name string) string {
	doc, err := html.Parse(bytes.NewReader(page))
	if err != nil {
		return ""
	}
	for _, input := range elements(doc, "input", "") {
		if attrOf(input, "name") == name {
			return attrOf(input, "value")
		}
	}
	for _, selectEl := range elements(doc, "select", "") {
		if attrOf(selectEl, "name") != name {
			continue
		}
		if option := firstElement(selectEl, "option", ""); option != nil {
			return attrOf(option, "value")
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
	if found := elements(n, tag, class); len(found) > 0 {
		return found[0]
	}
	return nil
}

// hasClass reports whether n carries class.
func hasClass(n *html.Node, class string) bool {
	return slices.Contains(strings.Fields(attrOf(n, "class")), class)
}

// attrOf returns the value of n's attribute name.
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
