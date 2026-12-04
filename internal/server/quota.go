package server

import (
	"context"

	"git.assilvestrar.club/lourenco/webmail/internal/mailbox"
)

// QuotaSource reports the account's mailbox quota for the folder pane. It is an
// optional extension of the FolderSource seam: a source that also implements it
// (the production PoolFolderSource) fills the pane, while a source without it
// renders the unavailable state. Quota is account-wide, so the method takes no
// mailbox.
type QuotaSource interface {
	Quota(ctx context.Context, username, password string) (mailbox.Quota, error)
}

// QuotaView is the folder pane's quota render model: the account's STORAGE
// usage and limit, or the unavailable state when the server does not report
// quota. An unavailable view is not an error; the pane shows a quiet notice
// instead.
type QuotaView struct {
	// Used is the STORAGE usage in bytes; meaningful only when Available.
	Used int64
	// Limit is the STORAGE limit in bytes; meaningful only when Available.
	Limit int64
	// Available reports whether the server supplied a STORAGE quota.
	Available bool
}

// UsedLabel renders the used bytes in binary units for the pane.
func (q QuotaView) UsedLabel() string { return humanSize(q.Used) }

// LimitLabel renders the limit in binary units for the pane.
func (q QuotaView) LimitLabel() string { return humanSize(q.Limit) }

// Percent is the used fraction of the limit as a whole number 0..100, for the
// progress bar. A limit that is zero or negative has no meaningful percentage,
// so it reports 0 rather than dividing by zero.
func (q QuotaView) Percent() int {
	if q.Limit <= 0 {
		return 0
	}
	return int(min(max(q.Used*100/q.Limit, 0), 100))
}

// quotaView reads the account's mailbox quota for the folder pane. Quota is a
// nicety: a source that does not implement QuotaSource, or a quota fetch that
// fails, yields the unavailable state and never fails the folder load.
func (s *Server) quotaView(ctx context.Context, user *AuthUser) QuotaView {
	src, ok := s.folders.(QuotaSource)
	if !ok {
		return QuotaView{}
	}
	q, err := src.Quota(ctx, user.Username, user.Password)
	if err != nil {
		s.logger.ErrorContext(ctx, "folder quota",
			"request_id", RequestID(ctx), "user", user.Username, "error", err)
		return QuotaView{}
	}
	return QuotaView{Used: q.Used, Limit: q.Limit, Available: q.Available}
}
