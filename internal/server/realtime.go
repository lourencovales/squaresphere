// This file implements the realtime HTTP surface: a long-poll endpoint that
// each open mail page holds, subscribing the browser session to its user's
// update bus and answering one mailbox-change event with htmx out-of-band swaps
// that refresh the folder badges and the open message list.
//
// It is a long poll rather than an SSE stream because the vendored htmx bundle
// ships no SSE extension and the app vendors its browser assets (ADR-0006): a
// blocking GET the page re-arms with hx-trigger="load" gets the same event-driven
// behaviour with no new client dependency and degrades to a plain 204 when the
// realtime manager is not wired. The request blocks until an event, the timeout,
// or the client disconnects; the one folder it cannot watch — the watcher cap
// leaves it without an IDLE connection — is reconciled at the start of every poll
// instead, so it still updates on the page's own cadence.
package server

import (
	"context"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// defaultRealtimeTimeout bounds one long poll. It stays well under the common
// 60s proxy idle timeout, and the page re-arms on every expiry.
const defaultRealtimeTimeout = 25 * time.Second

// realtimeWriteSlack is how much longer than its own wait a long poll's write
// deadline is. A poll that legitimately waits defaultRealtimeTimeout is answered
// at that point, so the response needs the wait plus the time to render and
// write the re-armed fragment; ten seconds is slack for a slow render, and it is
// what makes the poll independent of the listener's absolute WriteTimeout
// instead of merely shorter than it.
const realtimeWriteSlack = 10 * time.Second

// composingHeader marks a request made while a compose form owns the message
// pane. The compose script sets it, so the handler can skip swaps that would
// otherwise replace the in-progress form.
const composingHeader = "X-Webmail-Composing"

// realtimeTarget identifies the mailbox page a browser session is watching,
// including the quick filter it is showing: a swap that ignored the filter would
// replace a narrowed list with the whole folder. Its Folder and Page are exported
// so the poller template can read them.
type realtimeTarget struct {
	Folder string
	Page   int
	Filter listFilter
}

// UpdatesURL is the long-poll endpoint that re-arms this page's realtime
// subscription, carrying the filter the list is showing so a swap cannot widen
// it.
func (t realtimeTarget) UpdatesURL() string {
	v := url.Values{}
	v.Set("folder", t.Folder)
	v.Set("page", strconv.Itoa(t.Page))
	t.Filter.setValues(v)
	return "/mail/updates?" + v.Encode()
}

// realtimeSwaps is the long-poll response for one change event: the re-armed
// poller plus the folder tree and message list to swap out of band.
type realtimeSwaps struct {
	realtimeTarget
	Folders  []*FolderNode
	Messages MessagePage
}

// composing reports whether the request was made while a compose form is open.
func composing(r *http.Request) bool { return r.Header.Get(composingHeader) == "1" }

// handleMailUpdates holds the browser session's long poll. It subscribes to the
// user's update bus through the watcher manager and answers the first event for
// the page's mailbox with OOB swaps. A timeout or a stopped watcher re-arms the
// poller with no swaps, and a compose in progress is left untouched.
func (s *Server) handleMailUpdates(w http.ResponseWriter, r *http.Request) {
	user, ok := UserFromContext(r.Context())
	if !ok {
		http.Redirect(w, r, "/login", http.StatusSeeOther)
		return
	}
	folder := strings.TrimSpace(r.URL.Query().Get("folder"))
	if folder == "" {
		folder = defaultFolder
	}
	page := pageNumber(r)
	filter := listFilterFromQuery(r.URL.Query())
	if filter.active() {
		// A filtered list is always page 1, the same rule the list handler applies,
		// so the re-armed poll cannot ask for a page the filter never shows.
		page = 1
	}
	target := realtimeTarget{Folder: folder, Page: page, Filter: filter}

	if s.realtime == nil {
		// No watcher lifecycle is wired: nothing to report, and answering 204
		// leaves the page as it is rather than re-arming in a tight loop.
		w.WriteHeader(http.StatusNoContent)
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

	// Reconcile once when the watcher was (re)started: that is the only moment a
	// change could have been missed while no watcher was live — mail delivered
	// during a restart, or an external expunge. A folder the watcher cap left
	// unwatched is reconciled on every poll instead: no event can ever arrive for
	// it, so this poll's own cadence is what keeps it current, and a folder that
	// is past the cap updates indefinitely rather than going silently stale.
	// Re-arms of a live, already-running watcher skip both, so an immediate-swap
	// answer cannot re-arm into another reconcile and hot-loop. A compose in
	// progress is left alone so the reconcile cannot clobber the draft.
	if (started || !watching) && s.messages != nil && !composing(r) && s.reconcile(r.Context(), user, folder) {
		s.renderRealtime(w, r, "realtime-swaps", s.realtimeSwaps(r.Context(), user, target))
		return
	}

	timer := time.NewTimer(s.realtimeTimeout())
	defer timer.Stop()
	// The response is bounded from here by the poll's own wait plus realtimeWriteSlack,
	// through http.ResponseController, so the server-level WriteTimeout never ends a
	// poll that is still waiting legitimately. renderRealtime re-arms the same
	// deadline before it writes, because a reconcile can run between the wait and
	// the fragment.
	_ = setWriteDeadline(w, s.realtimeTimeout()+realtimeWriteSlack)
	for {
		select {
		case <-r.Context().Done():
			// The browser navigated away or closed the page; release without
			// writing to a dead connection.
			return
		case <-timer.C:
			s.renderRealtime(w, r, "realtime", target)
			return
		case ev, ok := <-sub.Events():
			if !ok {
				// The user's watchers stopped (logout or expiry): re-arm so the
				// next poll rebuilds it while the session is still active.
				s.renderRealtime(w, r, "realtime", target)
				return
			}
			if ev.Mailbox != folder {
				// Another mailbox's change; keep waiting for this one.
				continue
			}
			if composing(r) {
				// A compose form owns the message pane. Re-arm without swapping
				// so an update cannot clobber it.
				s.renderRealtime(w, r, "realtime", target)
				return
			}
			s.reconcile(r.Context(), user, folder)
			s.renderRealtime(w, r, "realtime-swaps", s.realtimeSwaps(r.Context(), user, target))
			return
		}
	}
}

// reconcile brings the folder's cache up to date and reports whether the sync
// changed it, so the poll can skip a re-render when nothing moved. A sync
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
	// This poll has just asked the server about the folder, so stamp the warm
	// revalidate backoff with it: the swap render right after reads the same
	// folder, and one poll must not pay for two round trips.
	s.warmRevalidateDue(user.ID, folder)
	return changed
}

// realtimeSwaps rebuilds the folder tree and message list for the OOB response,
// showing the same quick filter the page's list was showing. It does not sync:
// the caller reconciles first, so a sync that changed nothing does not pay for a
// render.
func (s *Server) realtimeSwaps(ctx context.Context, user *AuthUser, target realtimeTarget) realtimeSwaps {
	out := realtimeSwaps{realtimeTarget: target}
	folders, selected := s.folderTree(ctx, user, target.Folder)
	out.Folders = folders
	out.Messages = s.messagePage(ctx, user, selected, target.Page, target.Filter)
	return out
}

// realtimeTimeout returns the long-poll bound: the production constant, or the
// shortened one a test sets through withRealtimeWait.
func (s *Server) realtimeTimeout() time.Duration {
	if s.realtimeWait > 0 {
		return s.realtimeWait
	}
	return defaultRealtimeTimeout
}

// withRealtimeWait shortens the long-poll bound. It exists only so a test can
// prove the poll's deadline behaviour without waiting the production 25 s; no
// configuration reaches it and production must never call it.
func withRealtimeWait(wait time.Duration) Option {
	return func(s *Server) { s.realtimeWait = wait }
}

// renderRealtime renders a long-poll fragment. An htmx request gets the
// fragment alone; anything else gets the full page layout.
//
// The write deadline is re-armed here rather than left to the poll's arm-time
// value: the swap paths run a folder reconcile (bounded by coldSyncTimeout)
// before rendering, and that sync must not spend the response's write budget.
func (s *Server) renderRealtime(w http.ResponseWriter, r *http.Request, name string, data any) {
	_ = setWriteDeadline(w, s.realtimeTimeout()+realtimeWriteSlack)
	if err := s.render.Render(w, r, name, data); err != nil {
		s.logger.ErrorContext(r.Context(), "render realtime",
			"request_id", RequestID(r.Context()), "error", err)
		s.renderError(w, r, http.StatusInternalServerError, "")
	}
}
