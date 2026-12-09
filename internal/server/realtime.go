// This file implements the realtime HTTP surface: a server-sent-event stream
// that each open mail page holds, subscribing the browser session to its user's
// update bus and announcing every watched mailbox's changes as named events the
// page's own elements refresh from.
//
// It is an SSE stream served through the vendored first-party htmx hx-sse
// extension (ADR-0031): the connection element holds hx-sse:connect, the
// endpoint answers text/event-stream, and each change is one named event
// carrying the mailbox that changed. The swaps are not server-rendered into
// the stream: the page's own elements re-fetch their regions through ordinary
// htmx GETs, which carry the view state the user is actually looking at —
// folder, page and quick filter at the moment of the refresh, not at the moment
// the connection opened. That is what makes a persistent stream correct where
// the old long poll needed to re-arm with fresh state every cycle: a stream
// that rendered swaps itself would render them for the view the browser had
// when it connected, which in-page navigation silently invalidates.
//
// The stream ends when the client disconnects or the user's watchers stop
// (logout, or the last session's grace period); the extension reconnects on its
// own backoff and the fresh connect re-syncs the folder, so no event is
// silently lost across a reconnect.

package server

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

// defaultRealtimeHeartbeat is how often the stream writes a keepalive comment.
// It keeps intermediaries from closing an idle stream and re-arms the
// response's write deadline, so the stream is bounded by its own write budget
// rather than by the listener's absolute WriteTimeout. Fifteen seconds sits
// well under common proxy idle timeouts, and each heartbeat is a comment line
// no event handler sees.
const defaultRealtimeHeartbeat = 15 * time.Second

// realtimeWriteBudget is how long any single write to the stream — heartbeat or
// event — has to reach the client. Each write re-arms it, so a client that
// keeps reading is never cut off however long the stream runs, and one that
// stops reading is detected one budget later instead of pinning the goroutine
// and the watcher's subscription until the socket dies.
const realtimeWriteBudget = 40 * time.Second

// realtimeEvent is the SSE event name a mailbox change arrives as. It bubbles
// from the hx-sse:connect element to body, where the realtime script picks it
// up and decides whether the page's regions should refresh.
const realtimeEvent = "webmail:change"

// composingHeader is dead with the long poll — the compose script set it on
// each poll request, and a stream is one request — but its purpose survives in
// the realtime script, which drops change events while the compose form owns
// the message pane (static/realtime.js). No server-side state is kept.

// handleMailEvents serves the browser session's realtime stream. It subscribes
// the session to the user's update bus through the watcher manager, announces
// one change event per mailbox event the user's watchers publish, and keeps the
// connection alive with heartbeats until the client or the bus goes away.
func (s *Server) handleMailEvents(w http.ResponseWriter, r *http.Request) {
	user, ok := UserFromContext(r.Context())
	if !ok {
		http.Redirect(w, r, "/login", http.StatusSeeOther)
		return
	}
	folder := strings.TrimSpace(r.URL.Query().Get("folder"))
	if folder == "" {
		folder = defaultFolder
	}

	h := w.Header()
	h.Set("Content-Type", "text/event-stream")
	h.Set("Cache-Control", "no-cache")
	// A reverse proxy must not buffer the stream, or events arrive only when
	// the buffer fills (docs/deployment.md notes the header for operators).
	h.Set("X-Accel-Buffering", "no")

	if s.realtime == nil {
		// No watcher lifecycle is wired: hold an empty stream rather than
		// answering an error. An error status would put the extension into its
		// reconnect backoff for a condition that never changes, while an open,
		// silent stream costs one parked connection and no loop.
		w.WriteHeader(http.StatusOK)
		s.streamHeartbeats(w, r)
		return
	}

	sub, release, started, watching, err := s.realtime.AcquireFresh(user.Username, user.Password, folder)
	if err != nil {
		s.logger.ErrorContext(r.Context(), "realtime: acquire watcher",
			"request_id", RequestID(r.Context()), "user", user.Username, "error", err)
		s.renderError(w, r, http.StatusInternalServerError, "")
		return
	}
	defer release()

	w.WriteHeader(http.StatusOK)

	// The reconnect pacing, once, in the server's own voice. The 30 s here is
	// deliberately slower than the old poll's re-arm was: every reconnect whose
	// Last-Event-ID says it missed events pays a folder re-sync on connect, so a
	// fast backoff on a flapping link would turn each drop into a sync storm
	// against the connection budget. The cost is a darker window after a drop
	// — up to 30 s — where the old poll went dark until reload; reconnecting is
	// strictly better than that, and the pacing is what keeps it sustainable.
	if _, err := io.WriteString(w, "retry: 30000\n\n"); err != nil {
		return
	}
	if f := w.(http.Flusher); f != nil {
		f.Flush()
	}

	// One immediate sync when the connection could have missed something: a
	// watcher that was just (re)started, a folder the watcher cap left
	// unwatched, or a client announcing — through Last-Event-ID — that it
	// reconnected after receiving events. Re-arms of a live, already-running
	// watcher skip both, so a reconnect cannot hot-loop an immediate-swap
	// response.
	if started || !watching || r.Header.Get("Last-Event-ID") != "" {
		if s.reconcile(r.Context(), user, folder) {
			s.writeChangeEvent(w, folder, 0)
		}
	}

	seq := 0
	for {
		_ = setWriteDeadline(w, realtimeWriteBudget)
		select {
		case <-r.Context().Done():
			// The browser navigated away or closed the page; release without
			// writing to a dead connection.
			return
		case <-time.After(s.realtimeHeartbeat()):
			if _, err := io.WriteString(w, ": keepalive\n\n"); err != nil {
				return
			}
			if f := w.(http.Flusher); f != nil {
				f.Flush()
			}
		case ev, ok := <-sub.Events():
			if !ok {
				// The user's watchers stopped (logout or expiry): end the
				// stream so the extension reconnects and the next connection
				// rebuilds what it needs while the session is still active.
				return
			}
			seq++
			s.writeChangeEvent(w, ev.Mailbox, seq)
		}
	}
}

// writeChangeEvent writes one named change event carrying the mailbox that
// changed, with the monotonic id the extension tracks for Last-Event-ID
// replay. The mailbox name is stripped of CR, LF and NUL first: SSE frames are
// line-delimited, so a name carrying a line break could forge a second frame
// in the user's own stream. The name comes from the user's own folders, so
// the risk is self-inflicted only; the strip is cheap insurance.
// A write failure means the client is gone; the caller's select loop notices
// on its next write and returns.
func (s *Server) writeChangeEvent(w http.ResponseWriter, mailbox string, seq int) {
	frame := ""
	if seq > 0 {
		frame += fmt.Sprintf("id: %d\n", seq)
	}
	frame += fmt.Sprintf("event: %s\ndata: %s\n\n", realtimeEvent, sanitizeFrameToken(mailbox))
	if _, err := io.WriteString(w, frame); err != nil {
		return
	}
	if f := w.(http.Flusher); f != nil {
		f.Flush()
	}
}

// sanitizeFrameToken strips the bytes that could break an SSE frame's line
// structure: CR, LF and NUL. The mailbox names the frame carries come from the
// user's own folder tree, so nothing here is user-hostile input in the usual
// sense — the strip keeps a hostile mailbox name from forging extra frames in
// its owner's stream, which is as far as this value can reach.
//
// These frames are written with io.WriteString rather than html/template
// deliberately: an SSE stream is a wire protocol, not an HTML document, and
// the template engine has no frame concept. The strip above is the escaping
// this format needs — the linter's html-escaping rule does not apply here.
func sanitizeFrameToken(s string) string {
	return strings.Map(func(r rune) rune {
		switch r {
		case '\r', '\n', 0:
			return -1
		}
		return r
	}, s)
}

// streamHeartbeats serves the watcher-less stream's heartbeats until the
// client disconnects. It exists so a deployment without the realtime manager
// keeps one honest, silent stream per page rather than an error loop.
func (s *Server) streamHeartbeats(w http.ResponseWriter, r *http.Request) {
	for {
		_ = setWriteDeadline(w, realtimeWriteBudget)
		select {
		case <-r.Context().Done():
			return
		case <-time.After(s.realtimeHeartbeat()):
			if _, err := io.WriteString(w, ": keepalive\n\n"); err != nil {
				return
			}
			if f := w.(http.Flusher); f != nil {
				f.Flush()
			}
		}
	}
}

// reconcile brings the folder's cache up to date and reports whether the sync
// changed it, so the stream can skip an event when nothing moved. A sync
// failure is logged and treated as no change: the cached list is still served.
func (s *Server) reconcile(ctx context.Context, user *AuthUser, folder string) bool {
	if s.messages == nil {
		return false
	}
	q := MessageQuery{
		UserID:   user.ID,
		Username: user.Username,
		Password: user.Password,
		Mailbox:  folder,
		PageSize: defaultMessagePageSize,
	}
	syncCtx, cancel := context.WithTimeout(ctx, coldSyncTimeout)
	defer cancel()
	changed, err := s.messages.SyncFolder(syncCtx, q)
	if err != nil {
		s.logger.WarnContext(ctx, "realtime: sync folder",
			"request_id", RequestID(ctx), "user", user.Username, "folder", folder, "error", err)
	}
	// This connection has just asked the server about the folder, so stamp the
	// warm revalidate backoff with it: the render right after reads the same
	// folder, and one connect must not pay for two round trips.
	s.warmRevalidateDue(user.ID, folder)
	return changed
}

// realtimeHeartbeat is the stream's heartbeat interval: the production
// constant, or the shortened one a test sets through withRealtimeHeartbeat.
func (s *Server) realtimeHeartbeat() time.Duration {
	if s.realtimeWait > 0 {
		return s.realtimeWait
	}
	return defaultRealtimeHeartbeat
}

// withRealtimeHeartbeat shortens the stream's heartbeat interval. It exists
// only so a test can prove the stream's deadline behaviour without waiting the
// production 15 s; no configuration reaches it and production must never call
// it.
func withRealtimeHeartbeat(interval time.Duration) Option {
	return func(s *Server) { s.realtimeWait = interval }
}
