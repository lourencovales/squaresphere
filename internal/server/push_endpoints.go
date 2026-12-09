// This file implements the Web Push subscription endpoints (ADR-0031, ticket
// 6): the browser's PushManager.subscribe result is POSTed here and stored
// under the session's user, and the settings page's unsubscribe removes it.
// Both are authenticated mutations, so both run the same CSRF check as every
// other write.
package server

import (
	"net/http"
	"strings"

	"git.assilvestrar.club/lourenco/squaresphere/internal/push"
)

// maxSubscribeBody caps a subscribe POST. A PushSubscription object is a few
// hundred bytes; the cap stops a hostile client from streaming an unbounded
// body at the endpoint.
const maxSubscribeBody = 8 << 10

// registerPushEndpoints wires the two push routes. Called from routes(); the
// endpoints exist even when push is unconfigured — subscribing then answers
// with the feature-off notice the settings page already shows, rather than a
// confusing 404.
func (s *Server) registerPushEndpoints(reg routeRegistrar) {
	reg.Handle("POST /push/subscribe", s.requireAuth(http.HandlerFunc(s.handlePushSubscribe)))
	reg.Handle("POST /push/unsubscribe", s.requireAuth(http.HandlerFunc(s.handlePushUnsubscribe)))
}

// handlePushSubscribe stores the browser's push subscription for the session's
// user. The request body is exactly what PushManager.subscribe resolved to.
func (s *Server) handlePushSubscribe(w http.ResponseWriter, r *http.Request) {
	user, ok := UserFromContext(r.Context())
	if !ok {
		http.Redirect(w, r, "/login", http.StatusSeeOther)
		return
	}
	// The body cap lands before ParseForm, so it bounds what the handler
	// reads; a chunked request has no ContentLength to check after the fact.
	r.Body = http.MaxBytesReader(w, r.Body, maxSubscribeBody)
	if err := r.ParseForm(); err != nil || !validCSRF(r, user.CSRFToken) {
		s.renderError(w, r, http.StatusForbidden, sessionExpiredError)
		return
	}
	if s.pushStore == nil {
		s.renderError(w, r, http.StatusServiceUnavailable, "Push notifications are not available.")
		return
	}
	// The subscription travels as a form, like every other POST this app
	// takes: the CSRF check reads the parsed form, and the browser-side flow
	// serializes the PushSubscription into flat fields.
	endpoint := strings.TrimSpace(r.PostFormValue("endpoint"))
	p256dh := strings.TrimSpace(r.PostFormValue("keys_p256dh"))
	auth := strings.TrimSpace(r.PostFormValue("keys_auth"))
	body := struct{ Endpoint, P256dh, Auth string }{endpoint, p256dh, auth}
	if body.Endpoint == "" || !strings.HasPrefix(body.Endpoint, "https://") {
		// RFC 8030: a push service is an HTTPS origin. Anything else is not a
		// subscription, and a non-HTTPS endpoint would be a delivery target
		// this server cannot trust.
		s.renderError(w, r, http.StatusBadRequest, "The subscription's endpoint is not valid.")
		return
	}
	if body.P256dh == "" || body.Auth == "" {
		s.renderError(w, r, http.StatusBadRequest, "The subscription's keys are missing.")
		return
	}
	err := s.pushStore.Subscribe(r.Context(), user.ID, push.Subscription{
		Endpoint:  body.Endpoint,
		P256dh:    body.P256dh,
		Auth:      body.Auth,
		UserAgent: truncateUA(r.UserAgent()),
	})
	if err != nil {
		s.logger.ErrorContext(r.Context(), "push: subscribe",
			"request_id", RequestID(r.Context()), "user", user.Username, "error", err)
		s.renderError(w, r, http.StatusInternalServerError, "")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// handlePushUnsubscribe removes one endpoint for the session's user.
func (s *Server) handlePushUnsubscribe(w http.ResponseWriter, r *http.Request) {
	user, ok := UserFromContext(r.Context())
	if !ok {
		http.Redirect(w, r, "/login", http.StatusSeeOther)
		return
	}
	if err := r.ParseForm(); err != nil || !validCSRF(r, user.CSRFToken) {
		s.renderError(w, r, http.StatusForbidden, sessionExpiredError)
		return
	}
	if s.pushStore == nil {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	endpoint := strings.TrimSpace(r.PostFormValue("endpoint"))
	if endpoint == "" {
		s.renderError(w, r, http.StatusBadRequest, "No subscription was named.")
		return
	}
	if err := s.pushStore.Unsubscribe(r.Context(), user.ID, endpoint); err != nil {
		s.logger.ErrorContext(r.Context(), "push: unsubscribe",
			"request_id", RequestID(r.Context()), "user", user.Username, "error", err)
		s.renderError(w, r, http.StatusInternalServerError, "")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// truncateUA caps the user agent the subscription stores, on the same principle
// as the session row's user agent: browsers send a few hundred bytes.
func truncateUA(ua string) string {
	if len(ua) > 512 {
		return ua[:512]
	}
	return ua
}
