package imap

import (
	"context"
	"fmt"

	"github.com/emersion/go-imap/v2"
)

// AppendSent APPENDs raw to the account's \Sent special-use folder with the
// \Seen flag, so a sent message is filed read and does not surface as unread.
// The folder is resolved through LIST discovery — the server's SPECIAL-USE
// attributes, else the name heuristics — and never a hardcoded name, so a
// renamed or localized Sent mailbox is still found. It fails when the account
// exposes no \Sent folder.
func (c *Conn) AppendSent(ctx context.Context, raw []byte) error {
	folder, ok := c.specialUseFolder(ctx, SpecialUseSent)
	if !ok {
		return fmt.Errorf("imap: no \\Sent folder discovered")
	}
	if err := c.appendTo(ctx, folder, raw, imap.FlagSeen); err != nil {
		return fmt.Errorf("imap: append sent to %q: %w", folder, err)
	}
	return nil
}
