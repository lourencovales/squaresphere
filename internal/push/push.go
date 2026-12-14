// Package push delivers Web Push notifications for calendar reminders
// (ADR-0031, ticket 6): RFC 8030 delivery, RFC 8291 aes128gcm payload
// encryption and RFC 8292 VAPID authentication, through the webpush-go
// library behind a narrow seam so tests fake the transport.
//
// The package owns the subscription model and the sender seam; the reminder
// sweep (internal/server) decides what is due and whom to tell, and the HTTP
// layer owns the subscribe/unsubscribe endpoints.
package push

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"syscall"
	"time"

	webpush "github.com/SherClockHolmes/webpush-go"
)

// Subscription is one browser's push registration: the endpoint the push
// service POSTs to and the client keys the RFC 8291 encryptor needs. It
// mirrors a push_subscriptions row.
type Subscription struct {
	ID        int64
	UserID    int64
	Endpoint  string
	P256dh    string
	Auth      string
	UserAgent string
}

// webpushSubscription converts the stored subscription to the library's wire
// shape.
func (s Subscription) webpushSubscription() *webpush.Subscription {
	return &webpush.Subscription{
		Endpoint: s.Endpoint,
		Keys: webpush.Keys{
			P256dh: s.P256dh,
			Auth:   s.Auth,
		},
	}
}

// ErrGone reports that the push service answered 404 or 410: the subscription
// is expired or revoked, and the caller must prune it. Any other status is a
// transient delivery failure, not a subscription verdict.
var ErrGone = errors.New("push: subscription is gone")

// ErrDelivery reports a transient push failure: the sweep logs it and carries
// on, and the next due reminder tries again.
var ErrDelivery = errors.New("push: delivery failed")

// ErrEndpoint reports that a subscription endpoint is not a permissible push
// service URL: RFC 8030 push services are HTTPS origins on the default port,
// and a URL carrying credentials or naming a non-public address is refused.
var ErrEndpoint = errors.New("push: endpoint is not a permitted push service URL")

// ErrEndpointBlocked reports that an endpoint resolved to an address the server
// will not connect to (private, loopback, link-local, multicast, or another
// non-public range). It is enforced at dial time, so a hostname that later
// resolves to an internal address is refused too.
var ErrEndpointBlocked = errors.New("push: endpoint address is not public")

// ErrEndpointTaken reports that the endpoint is already registered under
// another user. The endpoint is globally unique, but one account must not be
// able to repoint another account's subscription to itself.
var ErrEndpointTaken = errors.New("push: endpoint belongs to another account")

// Delivery bounds. The reminder sweep delivers sequentially, so one endpoint
// that accepts a connection and never answers must not hold the sweep open: the
// client has an overall timeout and the dialer a shorter one.
const (
	defaultSendTimeout = 10 * time.Second
	dialTimeout        = 5 * time.Second
)

// blockedEndpointPrefixes are ranges that netip's classification does not
// already flag, listed explicitly because a push service is a public internet
// host: carrier-grade NAT (RFC 6598), "this network", documentation,
// benchmarking, reserved, broadcast, and the IPv6 documentation prefix.
var blockedEndpointPrefixes = []netip.Prefix{
	netip.MustParsePrefix("100.64.0.0/10"),
	netip.MustParsePrefix("192.0.0.0/24"),
	netip.MustParsePrefix("192.0.2.0/24"),
	netip.MustParsePrefix("198.18.0.0/15"),
	netip.MustParsePrefix("198.51.100.0/24"),
	netip.MustParsePrefix("203.0.113.0/24"),
	netip.MustParsePrefix("240.0.0.0/4"),
	netip.MustParsePrefix("255.255.255.255/32"),
	netip.MustParsePrefix("2001:db8::/32"),
}

// ValidateEndpoint reports whether endpoint is a URL the server may deliver to:
// an absolute https URL with a non-empty host, no userinfo, on the default HTTPS
// port, and not an IP literal in a non-public range. A hostname is checked
// again at dial time, after resolution, by guardEndpointAddr.
func ValidateEndpoint(endpoint string) error {
	u, err := url.Parse(endpoint)
	if err != nil || !equalFoldASCII(u.Scheme, "https") || u.Hostname() == "" || u.User != nil {
		return fmt.Errorf("%w: %q must be an https URL with no credentials", ErrEndpoint, endpoint)
	}
	if port := u.Port(); port != "" && port != "443" {
		return fmt.Errorf("%w: %q must use the default https port", ErrEndpoint, endpoint)
	}
	if addr, err := netip.ParseAddr(u.Hostname()); err == nil && !publicEndpointAddr(addr) {
		return fmt.Errorf("%w: %q names a non-public address", ErrEndpoint, endpoint)
	}
	return nil
}

// equalFoldASCII compares two strings of ASCII bytes case-insensitively.
func equalFoldASCII(a, b string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range len(a) {
		ca, cb := a[i], b[i]
		if 'A' <= ca && ca <= 'Z' {
			ca += 'a' - 'A'
		}
		if 'A' <= cb && cb <= 'Z' {
			cb += 'a' - 'A'
		}
		if ca != cb {
			return false
		}
	}
	return true
}

// publicEndpointAddr reports whether addr is a public unicast address suitable
// for a push service endpoint. IPv4-mapped IPv6 addresses are unmapped first so
// a mapped loopback or private address cannot slip past the checks.
func publicEndpointAddr(addr netip.Addr) bool {
	if !addr.IsValid() {
		return false
	}
	addr = addr.Unmap()
	if !addr.IsGlobalUnicast() || addr.IsPrivate() || addr.IsLoopback() ||
		addr.IsLinkLocalUnicast() || addr.IsLinkLocalMulticast() ||
		addr.IsMulticast() || addr.IsUnspecified() {
		return false
	}
	for _, prefix := range blockedEndpointPrefixes {
		if prefix.Contains(addr) {
			return false
		}
	}
	return true
}

// guardEndpointAddr is the http.Transport Control hook: it sees each connection
// attempt's resolved address, so a hostname that rebinds to an internal address
// after validation is still refused. Returning ErrEndpointBlocked aborts the
// dial.
func guardEndpointAddr(_, address string, _ syscall.RawConn) error {
	host, _, err := net.SplitHostPort(address)
	if err != nil {
		return fmt.Errorf("%w: %s", ErrEndpointBlocked, address)
	}
	addr, err := netip.ParseAddr(host)
	if err != nil || !publicEndpointAddr(addr) {
		return fmt.Errorf("%w: %s", ErrEndpointBlocked, address)
	}
	return nil
}

// newEndpointClient returns the HTTP client push deliveries ride on: no proxy
// (a user-supplied URL must not be routed through an environment proxy), a
// dial-time public-address guard, no redirect following (a push service does
// not redirect, and a 3xx must not become a second request), and an overall
// timeout so a stalled endpoint cannot hold the reminder sweep.
func newEndpointClient() *http.Client {
	dialer := &net.Dialer{Timeout: dialTimeout, Control: guardEndpointAddr}
	return &http.Client{
		Timeout: defaultSendTimeout,
		Transport: &http.Transport{
			Proxy:                 nil,
			DialContext:           dialer.DialContext,
			TLSHandshakeTimeout:   dialTimeout,
			ResponseHeaderTimeout: defaultSendTimeout,
			MaxIdleConns:          8,
			IdleConnTimeout:       30 * time.Second,
		},
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
}

// Sender delivers one encrypted payload to one subscription. It reports
// ErrGone for an expired endpoint and ErrDelivery for anything else, so the
// sweep's prune decision is one errors.Is away. webpushSender implements it
// with the configured VAPID keypair; tests fake it.
type Sender interface {
	Send(ctx context.Context, sub Subscription, payload []byte) error
}

// SenderConfig carries the VAPID identity every delivery is authenticated
// with: the keypair from config ([push] vapid_public_key /
// vapid_private_key, base64url of the raw ECDSA P-256 keys) and the contact
// the push services reach on abuse or expiry. An empty PublicKey is the
// feature-off state; the sweep checks Enabled before it starts.
type SenderConfig struct {
	PublicKey  string
	PrivateKey string
	Subject    string
	TTL        int // seconds the push service may hold the message; reminders are short-lived
}

// webpushSender is the Sender over webpush-go: it hands the library the
// subscription, the JSON payload and the VAPID identity, and maps the push
// service's answer to the seam's two errors. The library performs the RFC
// 8291 encryption and the RFC 8292 VAPID signing; the status code is the
// subscription verdict the seam's contract is about.
type webpushSender struct {
	cfg SenderConfig
	// client is the HTTP transport the library's POST rides on. nil means
	// the library's own default; tests inject a stub to exercise the
	// status-to-verdict mapping without reaching a push service.
	client webpush.HTTPClient
}

// NewSender returns the production Sender for cfg.
func NewSender(cfg SenderConfig) Sender {
	return &webpushSender{cfg: cfg, client: newEndpointClient()}
}

// Send delivers payload to sub's endpoint. A 404 or 410 from the push service
// is the one durable verdict — the endpoint is gone — and comes back as
// ErrGone; anything else is ErrDelivery with the status for the log. The
// endpoint is validated again before the request, so a stored URL that predates
// the validation or was written by another path cannot be delivered to either.
func (w *webpushSender) Send(ctx context.Context, sub Subscription, payload []byte) error {
	if err := ValidateEndpoint(sub.Endpoint); err != nil {
		return fmt.Errorf("%w: %w", ErrDelivery, err)
	}
	client := w.client
	if client == nil {
		client = newEndpointClient()
	}
	resp, err := webpush.SendNotificationWithContext(ctx, payload, sub.webpushSubscription(), &webpush.Options{
		HTTPClient:      client,
		Subscriber:      w.cfg.Subject,
		VAPIDPublicKey:  w.cfg.PublicKey,
		VAPIDPrivateKey: w.cfg.PrivateKey,
		TTL:             w.cfg.TTL,
		Urgency:         webpush.UrgencyHigh, // a reminder is time-critical by definition
	})
	if err != nil {
		return fmt.Errorf("%w: %w", ErrDelivery, err)
	}
	defer resp.Body.Close()
	switch {
	case resp.StatusCode == 404 || resp.StatusCode == 410:
		return fmt.Errorf("%w: %d", ErrGone, resp.StatusCode)
	case resp.StatusCode >= 200 && resp.StatusCode < 300:
		return nil
	default:
		return fmt.Errorf("%w: status %d", ErrDelivery, resp.StatusCode)
	}
}

// Compile-time proof the adapter satisfies the seam.
var _ Sender = (*webpushSender)(nil)

// SealedSession is the credential sliver the reminder sweep needs from a
// user's most recent session: the vault-sealed password and the key id it was
// sealed under. The sweep decrypts it with the same vault the request path
// uses; the plaintext exists only inside that call.
type SealedSession struct {
	ID                string
	EncryptedPassword []byte
	KeyID             string
}

// Store is the push_subscriptions surface the endpoints and the sweep drive.
// *store.Store implements it; tests fake it.
type Store interface {
	// Subscriptions returns every live subscription for userID.
	Subscriptions(ctx context.Context, userID int64) ([]Subscription, error)
	// Users returns the ids of every user with at least one subscription,
	// which is the sweep's work list.
	Users(ctx context.Context) ([]int64, error)
	// Subscribe stores one subscription for userID, replacing any earlier row
	// for the same user and endpoint (a browser re-subscribing renews keys in
	// place). An endpoint registered to another user is refused with
	// ErrEndpointTaken rather than reassigned.
	Subscribe(ctx context.Context, userID int64, sub Subscription) error
	// Unsubscribe removes one endpoint for userID. A missing row is not an
	// error: unsubscribing twice is idempotent.
	Unsubscribe(ctx context.Context, userID int64, endpoint string) error
	// Touch stamps the subscription as last used, so the settings page can
	// show a live one.
	Touch(ctx context.Context, id int64) error
	// Delete removes one subscription row, the sweep's prune.
	Delete(ctx context.Context, id int64) error
}
