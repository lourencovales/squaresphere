package imap

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/emersion/go-imap/v2"
)

// SpecialUse is a mailbox's well-known role from RFC 6154. It is reported by the
// server's SPECIAL-USE attributes, or inferred from the mailbox name when the
// server does not advertise SPECIAL-USE.
type SpecialUse uint8

const (
	// SpecialUseNone marks a folder with no recognized special-use role.
	SpecialUseNone SpecialUse = iota
	// SpecialUseSent is the folder holding sent messages.
	SpecialUseSent
	// SpecialUseDrafts is the folder holding drafts.
	SpecialUseDrafts
	// SpecialUseTrash is the folder holding deleted messages.
	SpecialUseTrash
	// SpecialUseJunk is the folder holding spam.
	SpecialUseJunk
	// SpecialUseArchive is the folder holding archived messages. It is last
	// because the values above are shipped: the folder list renders the role as
	// data-special-use, so inserting one would renumber the others.
	SpecialUseArchive
)

// Folder is one mailbox discovered by Client.ListFolders. The hierarchy is
// derived from each folder's Name and Delimiter, so a server with a non-slash
// delimiter nests identically.
type Folder struct {
	// Name is the mailbox's full name as the server reports it, e.g. "INBOX.Work".
	Name string
	// Delimiter is the hierarchy delimiter the server reports for this mailbox,
	// or 0 when the server reports no hierarchy (NIL).
	Delimiter rune
	// SpecialUse is the folder's RFC 6154 role, or SpecialUseNone when the
	// server reports none and the name matches no known role.
	SpecialUse SpecialUse
	// Unseen is the mailbox's UNSEEN count as its LIST-STATUS STATUS response
	// reported, or 0 when the server does not advertise LIST-STATUS (no STATUS
	// was requested) or reported none. A folder with zero unread and a folder
	// whose count is unknown both render no badge, so one field serves both.
	Unseen uint32
	// Children are the folders nested directly beneath this one, in the order
	// the server reported them.
	Children []*Folder
}

// ListFolders issues IMAP LIST and returns the account's top-level mailboxes,
// each carrying its nested Children. Servers advertising SPECIAL-USE are asked
// to return the special-use attributes; servers that do not are relied on for
// name-based inference instead. The returned tree preserves the server's order.
func (c *Client) ListFolders() ([]*Folder, error) {
	opts := &imap.ListOptions{}
	caps, err := c.c.Capability().Wait()
	if err == nil {
		if caps.Has(imap.CapSpecialUse) {
			opts.ReturnSpecialUse = true
		}
		// One LIST answers the whole tree's unread counts when the server
		// advertises LIST-STATUS (RFC 5819); the counts ride each LIST response
		// as its own STATUS line, so the sidebar's badges cost no per-folder
		// STATUS. A server without the extension gets the plain LIST, and the
		// folders carry no counts (ADR-0031's probe table).
		if caps.Has(imap.CapListStatus) {
			opts.ReturnStatus = &imap.StatusOptions{NumUnseen: true}
		}
	}
	data, err := c.c.List("", "*", opts).Collect()
	if err != nil {
		return nil, fmt.Errorf("imap: list mailboxes: %w", err)
	}
	return buildFolderTree(data), nil
}

// ListFolders lists the account's mailboxes under the pool's command timeout,
// and under ctx — whichever fires first.
//
// The bound is the point. LIST is issued while rendering the folder pane, so a
// server that accepts the connection and then stalls mid-LIST would otherwise
// hold that render open indefinitely — and, unlike a refused connection, a stall
// never produces an error to time out on. This mirrors every other pooled
// command (see boundedWait).
func (c *Conn) ListFolders(ctx context.Context) ([]*Folder, error) {
	return boundedValue(ctx, c.pool.commandTimeout, c.client, func() ([]*Folder, error) {
		return c.client.ListFolders()
	})
}

// errCreateNoName reports a CREATE with no mailbox name. A name is the whole
// command, so an empty one is a caller bug rather than a server round trip.
var errCreateNoName = errors.New("imap: create requires a mailbox name")

// CreateConn is the connection subset creating a mailbox needs: the LIST that
// makes CREATE idempotent and the CREATE itself. It is an interface so the flow
// can be unit-tested, and *Conn implements it.
type CreateConn interface {
	ListFolders(ctx context.Context) ([]*Folder, error)
	CreateMailbox(ctx context.Context, name string) error
}

// FolderCreator creates a mailbox that does not exist yet. It is the seam the
// attention folders are ensured through (D8, D13): a folder already present is
// reused instead of re-created, so a second use is not an error.
type FolderCreator struct{}

// Create makes sure a top-level mailbox named name exists. It lists first and
// returns without a command when an existing mailbox carries exactly that name:
// the answer to "does it already exist" comes from LIST rather than from parsing
// the server's own already-exists error text, which every server words
// differently. A mailbox nested under another one has a qualified name
// ("INBOX.Reply Later"), so it does not count as the top-level name and CREATE
// still runs.
func (FolderCreator) Create(ctx context.Context, conn CreateConn, name string) error {
	if name == "" {
		return errCreateNoName
	}
	existing, err := conn.ListFolders(ctx)
	if err != nil {
		return fmt.Errorf("imap: create %q: %w", name, err)
	}
	if slices.ContainsFunc(existing, func(f *Folder) bool { return f.Name == name }) {
		return nil
	}
	if err := conn.CreateMailbox(ctx, name); err != nil {
		return fmt.Errorf("imap: create %q: %w", name, err)
	}
	return nil
}

// CreateMailbox issues IMAP CREATE for a top-level mailbox named name, bounded
// by ctx and the pool's command timeout like every other pooled command.
func (c *Conn) CreateMailbox(ctx context.Context, name string) error {
	return boundedWait(ctx, c.pool.commandTimeout, c.client, func() error {
		return c.client.c.Create(name, nil).Wait()
	})
}

// buildFolderTree links the flat LIST response into a tree using each mailbox's
// delimiter. A mailbox whose parent is absent from the response is a root, so an
// incomplete listing is never dropped.
func buildFolderTree(data []*imap.ListData) []*Folder {
	byName := make(map[string]*Folder, len(data))
	folders := make([]*Folder, 0, len(data))
	for _, d := range data {
		f := &Folder{
			Name:       d.Mailbox,
			Delimiter:  d.Delim,
			SpecialUse: folderSpecialUse(d),
		}
		if d.Status != nil && d.Status.NumUnseen != nil {
			f.Unseen = *d.Status.NumUnseen
		}
		folders = append(folders, f)
		byName[d.Mailbox] = f
	}

	var roots []*Folder
	for _, f := range folders {
		parent := parentFolderName(f.Name, f.Delimiter)
		p, ok := byName[parent]
		if parent == "" || !ok || p == f {
			roots = append(roots, f)
			continue
		}
		p.Children = append(p.Children, f)
	}
	return roots
}

// parentFolderName returns the full name of a mailbox's parent, or "" when the
// mailbox is top-level or the server reports no hierarchy.
func parentFolderName(name string, delim rune) string {
	if delim == 0 {
		return ""
	}
	idx := strings.LastIndexFunc(name, func(r rune) bool { return r == delim })
	if idx <= 0 {
		return ""
	}
	return name[:idx]
}

// folderSpecialUse prefers the server's SPECIAL-USE attribute and falls back to
// the mailbox name when none is present. The fallback is deliberate even on a
// SPECIAL-USE server: a server that advertises the capability may still leave a
// mailbox untagged (RFC 6154 tags are optional per mailbox), so a user folder
// literally named "Trash" on such a server is classified as Trash by name. The
// name-based role is the more useful default for the app than treating a
// conventionally-named folder as an ordinary one.
func folderSpecialUse(d *imap.ListData) SpecialUse {
	if use, ok := specialUseFromAttrs(d.Attrs); ok {
		return use
	}
	return specialUseFromName(d.Mailbox, d.Delim)
}

// specialUseFromAttrs maps the RFC 6154 attributes to their roles.
func specialUseFromAttrs(attrs []imap.MailboxAttr) (SpecialUse, bool) {
	for _, attr := range attrs {
		switch attr {
		case imap.MailboxAttrSent:
			return SpecialUseSent, true
		case imap.MailboxAttrDrafts:
			return SpecialUseDrafts, true
		case imap.MailboxAttrTrash:
			return SpecialUseTrash, true
		case imap.MailboxAttrJunk:
			return SpecialUseJunk, true
		case imap.MailboxAttrArchive:
			return SpecialUseArchive, true
		}
	}
	return SpecialUseNone, false
}

// specialUseNames maps case-insensitive leaf names to a role. It is the
// fallback for servers that do not advertise SPECIAL-USE.
var specialUseNames = map[string]SpecialUse{
	"sent":             SpecialUseSent,
	"sent items":       SpecialUseSent,
	"sent messages":    SpecialUseSent,
	"sent mail":        SpecialUseSent,
	"drafts":           SpecialUseDrafts,
	"draft":            SpecialUseDrafts,
	"trash":            SpecialUseTrash,
	"deleted":          SpecialUseTrash,
	"deleted items":    SpecialUseTrash,
	"deleted messages": SpecialUseTrash,
	"junk":             SpecialUseJunk,
	"spam":             SpecialUseJunk,
	"junk e-mail":      SpecialUseJunk,
	"junk email":       SpecialUseJunk,
	"bulk mail":        SpecialUseJunk,
	"archive":          SpecialUseArchive,
	"archives":         SpecialUseArchive,
}

// specialUseFromName infers a role from a mailbox's leaf name.
func specialUseFromName(name string, delim rune) SpecialUse {
	leaf := name
	if delim != 0 {
		if idx := strings.LastIndexFunc(name, func(r rune) bool { return r == delim }); idx >= 0 {
			leaf = name[idx+1:]
		}
	}
	return specialUseNames[strings.ToLower(strings.TrimSpace(leaf))]
}
