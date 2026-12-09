// Package calendar implements Squaresphere's calendar as a CalDAV client.
// CalDAV is the source of truth: calendars and their events live on the server
// (Radicale behind nginx, per ticket 15) and nothing is stored locally. The
// agenda reads an agenda window with a live calendar-query time-range REPORT
// per render (ticket 03): Radicale applies the time-range filter server-side,
// so there is no mirror and no reconciliation.
//
// Every request authenticates with the session's mail username/password from
// the password vault, so the calendar needs no second credential. The
// credentials are held only inside the per-user HTTP client and are never
// logged.
package calendar

import (
	"bytes"
	"context"
	"encoding/xml"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"time"

	ical "github.com/emersion/go-ical"
	gowebdav "github.com/emersion/go-webdav"
	gocaldav "github.com/emersion/go-webdav/caldav"

	"git.assilvestrar.club/lourenco/squaresphere/internal/dav"
)

// defaultTimeout bounds a single CalDAV request so a slow or unreachable server
// cannot hold a Squaresphere request open indefinitely.
const defaultTimeout = 15 * time.Second

// defaultCalendarName is the collection name created when the user has no
// calendar yet.
const defaultCalendarName = "calendar"

// wellKnownPath is the RFC 6764 CalDAV bootstrapping path on the configured
// host.
const wellKnownPath = "/.well-known/caldav"

// Calendar is one CalDAV calendar collection as the UI reads it. Path is the
// collection resource path and is the stable identity.
type Calendar struct {
	Path                  string
	Name                  string
	Description           string
	SupportedComponentSet []string
}

// Object is one calendar resource (typically a VEVENT with its recurrences)
// and its iCalendar data. Path is the CalDAV resource path; ETag guards an
// edit against a concurrent change.
type Object struct {
	Path string
	ETag string
	Data *ical.Calendar
}

// Store is a per-user calendar client.
type Store interface {
	// ListCalendars returns the user's calendars, creating a default one when
	// the user has none.
	ListCalendars(ctx context.Context) ([]Calendar, error)
	// QueryObjects returns the objects in calendarPath that overlap [start,
	// end). The time-range filter is applied server-side.
	QueryObjects(ctx context.Context, calendarPath string, start, end time.Time) ([]Object, error)
	// GetObject returns one object by its CalDAV resource path.
	GetObject(ctx context.Context, path string) (Object, error)
	// PutObject writes cal at path, creating or overwriting it, and returns the
	// stored object with the server-assigned path and ETag.
	PutObject(ctx context.Context, path string, cal *ical.Calendar) (Object, error)
	// DeleteObject removes the object at path.
	DeleteObject(ctx context.Context, path string) error
}

// Factory builds per-user Stores from the session's mail credentials.
type Factory struct {
	endpoint     string
	calendarName string
	client       *http.Client
	discovery    *http.Client
	logger       *slog.Logger
}

// NewFactory returns a Factory for the CalDAV endpoint. endpoint is the URL
// from config.caldav.url; it may be a host/base URL or a collection URL. The
// user's calendar home is discovered from it, and a default calendar is created
// (Extended MKCOL) when the user has none.
func NewFactory(endpoint string) *Factory {
	return &Factory{
		endpoint:     endpoint,
		calendarName: defaultCalendarName,
		client:       &http.Client{Timeout: defaultTimeout},
		// discovery re-issues PROPFIND across redirects itself, so it must see
		// the 3xx rather than let net/http follow it and downgrade the method.
		discovery: &http.Client{
			Timeout: defaultTimeout,
			CheckRedirect: func(*http.Request, []*http.Request) error {
				return http.ErrUseLastResponse
			},
		},
		logger: slog.Default(),
	}
}

// WithLogger sets the logger that reports an observable discovery fallback. A
// nil logger keeps the default.
func (f *Factory) WithLogger(logger *slog.Logger) *Factory {
	if logger != nil {
		f.logger = logger
	}
	return f
}

// WithCalendarName sets the collection name created when the user has no
// calendar. An empty name keeps the default.
func (f *Factory) WithCalendarName(name string) *Factory {
	if name != "" {
		f.calendarName = name
	}
	return f
}

// ForUser returns a Store authenticated with username and password. The
// password is used only for the duration of the returned Store's requests.
func (f *Factory) ForUser(username, password string) Store {
	c := &client{factory: f, username: username}
	// CRUD keeps the shared client's redirect handling; discovery uses its own
	// method-preserving client. Both carry the same basic-auth credentials.
	c.dav, c.initErr = gocaldav.NewClient(
		dav.NewStatusRecorder(gowebdav.HTTPClientWithBasicAuth(f.client, username, password)),
		f.endpoint,
	)
	c.auth = gowebdav.HTTPClientWithBasicAuth(f.discovery, username, password)
	return c
}

// client is one user's Store.
type client struct {
	factory  *Factory
	username string
	dav      *gocaldav.Client

	// auth is the per-user basic-auth transport for raw discovery PROPFINDs and
	// the MKCOL that creates a missing calendar. It carries the password, which
	// the client never stores or logs.
	auth gowebdav.HTTPClient

	// initErr is the client-construction failure (a malformed endpoint),
	// surfaced on first use instead of from ForUser, which has no error return.
	initErr error
}

// ListCalendars returns the user's calendars, creating a default one when the
// user has none.
func (c *client) ListCalendars(ctx context.Context) ([]Calendar, error) {
	if c.initErr != nil {
		return nil, c.initErr
	}
	calendars, err := c.listCalendars(ctx)
	if err != nil {
		// A deployment that points caldav.url directly at a calendar collection
		// still works: use the configured path as the sole calendar. The
		// fallback is logged rather than silently serving an empty list.
		fallback := dav.EndpointPath(c.factory.endpoint)
		c.factory.logger.WarnContext(ctx,
			"caldav: discovery did not yield a calendar; falling back to the configured path",
			"error", err,
			"endpoint", dav.RedactedURL(c.factory.endpoint),
			"fallback_path", fallback,
		)
		return []Calendar{{Path: fallback}}, nil
	}
	return calendars, nil
}

// listCalendars discovers the calendar home and enumerates the calendars under
// it, creating the configured default when none exists.
func (c *client) listCalendars(ctx context.Context) ([]Calendar, error) {
	home, err := c.discoverer().HomeSet(ctx)
	if err != nil {
		return nil, err
	}
	calendars, err := c.dav.FindCalendars(ctx, home)
	if err != nil {
		return nil, fmt.Errorf("caldav: list calendars: %w", err)
	}
	if len(calendars) > 0 {
		return calendarsFrom(calendars), nil
	}
	// No calendar exists yet: create the default, then re-list so the result
	// reflects the server's own copy rather than the requested name.
	if _, err := c.discoverer().Create(ctx, home); err != nil {
		return nil, err
	}
	calendars, err = c.dav.FindCalendars(ctx, home)
	if err != nil {
		return nil, fmt.Errorf("caldav: list calendars: %w", err)
	}
	return calendarsFrom(calendars), nil
}

// QueryObjects returns the objects in calendarPath overlapping [start, end).
func (c *client) QueryObjects(ctx context.Context, calendarPath string, start, end time.Time) ([]Object, error) {
	if c.initErr != nil {
		return nil, c.initErr
	}
	if calendarPath == "" {
		return nil, errors.New("caldav: calendar path must not be empty")
	}
	if !start.Before(end) {
		return nil, fmt.Errorf("caldav: window start %s is not before end %s", start, end)
	}
	query := &gocaldav.CalendarQuery{
		CompRequest: gocaldav.CalendarCompRequest{
			Name:     ical.CompCalendar,
			AllProps: true,
			AllComps: true,
		},
		CompFilter: gocaldav.CompFilter{
			Name: ical.CompCalendar,
			Comps: []gocaldav.CompFilter{{
				Name:  ical.CompEvent,
				Start: start,
				End:   end,
			}},
		},
	}
	objects, err := c.dav.QueryCalendar(ctx, calendarPath, query)
	if err != nil {
		return nil, fmt.Errorf("caldav: query objects: %w", err)
	}
	return objectsFrom(objects), nil
}

// GetObject returns one object by its resource path.
func (c *client) GetObject(ctx context.Context, path string) (Object, error) {
	if c.initErr != nil {
		return Object{}, c.initErr
	}
	if path == "" {
		return Object{}, errors.New("caldav: object path must not be empty")
	}
	if err := c.checkResourcePath(ctx, path); err != nil {
		return Object{}, err
	}
	object, err := c.dav.GetCalendarObject(ctx, path)
	if err != nil {
		return Object{}, fmt.Errorf("caldav: get object: %w", err)
	}
	return objectFrom(object), nil
}

// PutObject writes cal at path, creating or overwriting it.
func (c *client) PutObject(ctx context.Context, path string, cal *ical.Calendar) (Object, error) {
	if c.initErr != nil {
		return Object{}, c.initErr
	}
	if path == "" {
		return Object{}, errors.New("caldav: object path must not be empty")
	}
	if cal == nil {
		return Object{}, errors.New("caldav: object data must not be nil")
	}
	if err := c.checkResourcePath(ctx, path); err != nil {
		return Object{}, err
	}
	written, err := c.dav.PutCalendarObject(ctx, path, cal, nil)
	if err != nil {
		return Object{}, fmt.Errorf("caldav: put object: %w", err)
	}
	object := Object{Path: path, ETag: written.ETag, Data: cal}
	// The server's Location header wins when present, so the returned path is
	// the canonical resource path.
	if written.Path != "" {
		object.Path = written.Path
	}
	return object, nil
}

// DeleteObject removes the object at path. As for contacts, an object the
// server no longer has is already in the state the caller asked for, so a 404
// settles as success (see dav.DeleteResource) while every other failure still
// surfaces.
func (c *client) DeleteObject(ctx context.Context, path string) error {
	if c.initErr != nil {
		return c.initErr
	}
	if path == "" {
		return errors.New("caldav: object path must not be empty")
	}
	if err := c.checkResourcePath(ctx, path); err != nil {
		return err
	}
	if err := dav.DeleteResource(ctx, c.dav, path); err != nil {
		return fmt.Errorf("caldav: delete object: %w", err)
	}
	return nil
}

// checkResourcePath rejects an object path that does not live inside one of the
// user's own calendars. go-webdav resolves a leading-slash path against the
// configured DAV host, so without this check a path taken from a request could
// address any object on the shared server (see dav.ValidateResourcePath). The
// calendars are the ones ListCalendars reports, so the check and the rendered
// agenda agree on what the user owns.
func (c *client) checkResourcePath(ctx context.Context, path string) error {
	if path == "" {
		return errors.New("caldav: object path must not be empty")
	}
	if c.initErr != nil {
		return c.initErr
	}
	calendars, err := c.ListCalendars(ctx)
	if err != nil {
		return fmt.Errorf("caldav: %w", err)
	}
	paths := make([]string, 0, len(calendars))
	for _, calendar := range calendars {
		paths = append(paths, calendar.Path)
	}
	if err := dav.ValidateResourcePath(paths, path); err != nil {
		return fmt.Errorf("caldav: %w", err)
	}
	return nil
}

// discoverer builds the shared RFC 6764 discoverer for the user's endpoint.
func (c *client) discoverer() dav.Discoverer {
	configured, _ := url.Parse(c.factory.endpoint)
	d := dav.Discoverer{
		HTTP:       c.auth,
		Configured: configured,
		Collection: calDAVCollection,
		Name:       c.factory.calendarName,
	}
	if configured != nil {
		d.WellKnown = configured.ResolveReference(&url.URL{Path: wellKnownPath})
	}
	return d
}

// calDAVCollection is the CalDAV shape of a discoverable collection.
var calDAVCollection = dav.Collection{
	HomeSetProp:    "calendar-home-set",
	HomeSetNS:      "urn:ietf:params:xml:ns:caldav",
	ResourceMarker: "calendar",
	MKCOLBody:      calendarMKCOLBody,
}

// calendarMKCOLBody is the RFC 5689 body that creates a calendar collection:
// a collection whose resourcetype also carries cal:calendar, restricted to
// VEVENT components. Radicale does not enforce the component set, so only
// VEVENT is sent.
func calendarMKCOLBody(displayName string) []byte {
	var b bytes.Buffer
	b.WriteString(xml.Header)
	b.WriteString(`<d:mkcol xmlns:d="DAV:" xmlns:cal="urn:ietf:params:xml:ns:caldav">`)
	b.WriteString(`<d:set><d:prop><d:resourcetype><d:collection/><cal:calendar/></d:resourcetype>`)
	b.WriteString(`<cal:supported-calendar-component-set><cal:comp name="VEVENT"/></cal:supported-calendar-component-set>`)
	b.WriteString(`<d:displayname>`)
	_ = xml.EscapeText(&b, []byte(displayName))
	b.WriteString(`</d:displayname></d:prop></d:set></d:mkcol>`)
	return b.Bytes()
}

// calendarsFrom maps the library's calendar type onto the UI's model.
func calendarsFrom(calendars []gocaldav.Calendar) []Calendar {
	out := make([]Calendar, 0, len(calendars))
	for i := range calendars {
		out = append(out, Calendar{
			Path:                  calendars[i].Path,
			Name:                  calendars[i].Name,
			Description:           calendars[i].Description,
			SupportedComponentSet: calendars[i].SupportedComponentSet,
		})
	}
	return out
}

// objectsFrom maps the library's object type onto the UI's model.
func objectsFrom(objects []gocaldav.CalendarObject) []Object {
	out := make([]Object, 0, len(objects))
	for i := range objects {
		out = append(out, objectFrom(&objects[i]))
	}
	return out
}

// objectFrom maps one library object onto the UI's model.
func objectFrom(object *gocaldav.CalendarObject) Object {
	return Object{
		Path: object.Path,
		ETag: object.ETag,
		Data: object.Data,
	}
}
