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
func NewSender(cfg SenderConfig) Sender { return &webpushSender{cfg: cfg} }

// Send delivers payload to sub's endpoint. A 404 or 410 from the push service
// is the one durable verdict — the endpoint is gone — and comes back as
// ErrGone; anything else is ErrDelivery with the status for the log.
func (w *webpushSender) Send(ctx context.Context, sub Subscription, payload []byte) error {
	resp, err := webpush.SendNotificationWithContext(ctx, payload, sub.webpushSubscription(), &webpush.Options{
		HTTPClient:      w.client,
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
	// for the same endpoint (a browser re-subscribing renews keys in place).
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
