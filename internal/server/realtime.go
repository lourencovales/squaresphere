// This file implements the realtime HTTP surface: a long-poll endpoint that
// each open mail page holds, subscribing the browser session to its user's
// update bus and answering one mailbox-change event with htmx out-of-band swaps
// that refresh the folder badges and the open message list.
//
// It is a long poll rather than an SSE stream because the vendored htmx bundle
// ships no SSE extension and the app vendors its browser assets (ADR-0006): a
// blocking GET the page re-arms with hx-trigger="load" gets the same event-driven
// behaviour with no new client dependency and degrades to a plain 204 when the
// realtime manager is not wired. There is no polling fallback: the request
// blocks until an event, the timeout, or the client disconnects.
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

// composingHeader marks a request made while a compose form owns the message
// pane. The compose script sets it, so the handler can skip swaps that would
// otherwise replace the in-progress form.
const composingHeader = "X-Webmail-Composing"

// realtimeTarget identifies the mailbox page a browser session is watching.
// Its Folder and Page are exported so the poller template can read them.
type realtimeTarget struct {
	Folder string
	Page   int
}

// UpdatesURL is the long-poll endpoint that re-arms this page's realtime
// subscription.
func (t realtimeTarget) UpdatesURL() string {
	return "/mail/updates?folder=" + url.QueryEscape(t.Folder) + "&page=" + strconv.Itoa(t.Page)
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
	target := realtimeTarget{Folder: folder, Page: page}

	if s.realtime == nil {
		// No watcher lifecycle is wired: nothing to report, and answering 204
		// leaves the page as it is rather than re-arming in a tight loop.
		w.WriteHeader(http.StatusNoContent)
		return
	}

	sub, release, err := s.realtime.Acquire(user.Username, user.Password, folder)
	if err != nil {
		s.logger.ErrorContext(r.Context(), "realtime: acquire watcher",
			"request_id", RequestID(r.Context()), "user", user.Username, "error", err)
		http.Error(w, "internal server error", http.StatusInternalServerError)
		return
	}
	defer release()

	timer := time.NewTimer(s.realtimeTimeout())
	defer timer.Stop()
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
			swaps := s.realtimeSwaps(r.Context(), user, folder, page)
			s.renderRealtime(w, r, "realtime-swaps", swaps)
			return
		}
	}
}

// realtimeSwaps re-syncs the changed folder and rebuilds the folder tree and
// message list for the OOB response. A sync failure is logged and the cached
// list is still rendered: a slightly stale list beats no update at all.
func (s *Server) realtimeSwaps(ctx context.Context, user *AuthUser, folder string, page int) realtimeSwaps {
	out := realtimeSwaps{realtimeTarget: realtimeTarget{Folder: folder, Page: page}}
	if s.messages != nil {
		q := MessageQuery{
			UserID:   user.ID,
			Username: user.Username,
			Password: user.Password,
			Mailbox:  folder,
			Page:     page,
			PageSize: defaultMessagePageSize,
		}
		syncCtx, cancel := context.WithTimeout(ctx, coldSyncTimeout)
		err := s.messages.SyncFolder(syncCtx, q)
		cancel()
		if err != nil {
			s.logger.WarnContext(ctx, "realtime: sync folder",
				"request_id", RequestID(ctx), "user", user.Username, "folder", folder, "error", err)
		}
	}
	folders, selected := s.folderTree(ctx, user, folder)
	out.Folders = folders
	out.Messages = s.messagePage(ctx, user, selected, page)
	return out
}

// realtimeTimeout returns the long-poll bound.
func (s *Server) realtimeTimeout() time.Duration { return defaultRealtimeTimeout }

// renderRealtime renders a long-poll fragment. An htmx request gets the
// fragment alone; anything else gets the full page layout.
func (s *Server) renderRealtime(w http.ResponseWriter, r *http.Request, name string, data any) {
	if err := s.render.Render(w, r, name, data); err != nil {
		s.logger.ErrorContext(r.Context(), "render realtime",
			"request_id", RequestID(r.Context()), "error", err)
		http.Error(w, "internal server error", http.StatusInternalServerError)
	}
}
