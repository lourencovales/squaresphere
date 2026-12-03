package server

import (
	"context"
	"time"
)

// warmRevalidateInterval is how long a warm folder's cache is trusted before
// selecting the folder revalidates it against the server.
//
// The cost this trades against: a warm folder is served from the envelope cache
// with no IMAP round trip, and the IDLE watcher pushes changes to the folder on
// screen, so most views need no validation. But a folder the watcher cap left
// unwatched — or a change this app did not make and the watcher missed — stays
// wrong forever: a message another client expunged keeps its row (the ghost of
// e07d0bd and 10110da) with nothing asking the server about it. Syncing on every
// view would fix that at one SELECT plus STATUS per view on the hot path, which
// the ticket rejects. Spacing it by a minimum interval gives a folder viewed ten
// times a minute one round trip a minute instead of ten, and bounds the staleness
// at this interval — long enough that the round trip is noise, short enough that
// a folder a reader keeps open is never visibly wrong for long. Two minutes was
// chosen against the 25s long poll: several polls' worth of live updates still
// land first, so this is a safety net, not the update path.
const warmRevalidateInterval = 2 * time.Minute

// revalidateKey identifies the cache one revalidate stamp belongs to. It is per
// user and folder, never global: one account's view of a folder says nothing
// about another's cache, and a stamp shared across users would let one reader's
// view suppress another's revalidation.
type revalidateKey struct {
	userID int64
	folder string
}

// warmRevalidateDue reports whether folder's cache may be revalidated now, and
// marks it as revalidated in the same call, so a burst of concurrent views of
// one folder cannot each start a round trip.
func (s *Server) warmRevalidateDue(userID int64, folder string) bool {
	now := s.now()
	s.revalidateMu.Lock()
	defer s.revalidateMu.Unlock()
	if last, ok := s.revalidated[revalidateKey{userID, folder}]; ok && now.Sub(last) < warmRevalidateInterval {
		return false
	}
	if s.revalidated == nil {
		s.revalidated = make(map[revalidateKey]time.Time)
	}
	s.revalidated[revalidateKey{userID, folder}] = now
	return true
}

// now is the clock the revalidate backoff reads. A server built without a test
// clock uses the wall clock.
func (s *Server) now() time.Time {
	if s.nowFunc != nil {
		return s.nowFunc()
	}
	return time.Now()
}

// revalidateWarmFolder asks the server about one warm folder, within the
// interval warmRevalidateDue enforces, and reports whether the cache changed so
// the caller re-reads the list it is about to render. A failed revalidation is
// logged and swallowed: the cached rows are still served, because a stale row is
// better than no list, and the stamp stays set so a broken server is not asked
// again on the next view.
func (s *Server) revalidateWarmFolder(ctx context.Context, user *AuthUser, folder string, q MessageQuery) bool {
	if s.messages == nil {
		return false
	}
	s.logger.DebugContext(ctx, "message list: revalidating a warm folder",
		"request_id", RequestID(ctx), "user", user.Username, "folder", folder)
	syncCtx, cancel := context.WithTimeout(ctx, coldSyncTimeout)
	defer cancel()
	changed, err := s.messages.SyncFolder(syncCtx, q)
	if err != nil {
		s.logger.WarnContext(ctx, "message list: revalidate a warm folder",
			"request_id", RequestID(ctx), "user", user.Username, "folder", folder, "error", err)
		return false
	}
	if changed {
		// The cache moved, so this is a rebuild decision, which the log-level
		// policy keeps to one info line. The per-view poll above is debug.
		s.logger.InfoContext(ctx, "message list: warm folder revalidated",
			"request_id", RequestID(ctx), "user", user.Username, "folder", folder)
	}
	return changed
}
