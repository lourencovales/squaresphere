package imap

import (
	"context"
	"fmt"

	"github.com/emersion/go-imap/v2"
)

// Quota is an account's mailbox quota as reported by GETQUOTAROOT for the
// STORAGE resource. Available is false when the server does not advertise QUOTA
// or reports no STORAGE resource; Used and Limit are then zero and a caller
// shows an "unavailable" state rather than an error.
type Quota struct {
	// Used is the STORAGE usage in bytes, or 0 when unavailable.
	Used int64
	// Limit is the STORAGE limit in bytes, or 0 when unavailable.
	Limit int64
	// Available reports whether the server supplied a STORAGE resource.
	Available bool
}

// QuotaRoot returns the STORAGE quota for mailbox, issuing GETQUOTAROOT on the
// connection. A server that does not advertise QUOTA is never asked: it yields
// an unavailable Quota with a nil error, so a caller can degrade gracefully
// instead of treating a server that cannot answer as a failure. A server that
// does advertise QUOTA but rejects the command is reported as an error, for the
// caller to log and ignore without failing its own work.
func (c *Client) QuotaRoot(mailbox string) (Quota, error) {
	caps, err := c.c.Capability().Wait()
	if err != nil {
		return Quota{}, fmt.Errorf("imap: quota: capability: %w", err)
	}
	if !caps.Has(imap.CapQuota) {
		return Quota{}, nil
	}
	data, err := c.c.GetQuotaRoot(mailbox).Wait()
	if err != nil {
		return Quota{}, fmt.Errorf("imap: quota root %s: %w", mailbox, err)
	}
	for _, d := range data {
		if res, ok := d.Resources[imap.QuotaResourceStorage]; ok {
			return Quota{Used: res.Usage, Limit: res.Limit, Available: true}, nil
		}
	}
	return Quota{}, nil
}

// QuotaRoot returns the STORAGE quota for mailbox under the pool's command
// timeout, and under ctx — whichever fires first — bounding BOTH the CAPABILITY
// probe and GETQUOTAROOT.
//
// The quota footer renders with the folder pane, so a server that answers
// CAPABILITY and then stalls on GETQUOTAROOT would otherwise hang the mailbox
// page with no error to time out on. The unbounded Client.QuotaRoot stays for
// callers that manage their own deadlines (the integration test dials directly).
func (c *Conn) QuotaRoot(ctx context.Context, mailbox string) (Quota, error) {
	return boundedValue(ctx, c.pool.commandTimeout, c.client, func() (Quota, error) {
		return c.client.QuotaRoot(mailbox)
	})
}
