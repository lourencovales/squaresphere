package server

import (
	"context"
	"errors"
	"testing"

	goimap "github.com/emersion/go-imap/v2"

	"git.assilvestrar.club/lourenco/webmail/internal/imap"
	"git.assilvestrar.club/lourenco/webmail/internal/mailbox"
	"git.assilvestrar.club/lourenco/webmail/internal/mailparse"
)

// fakeMessageConn is the borrowed connection stand-in for one message open.
type fakeMessageConn struct {
	mailbox     string
	uidValidity uint32
	opened      *imap.OpenedMessage
	selectErr   error
	openErr     error

	selected []string
	gotUID   goimap.UID
	released int
}

func (c *fakeMessageConn) Mailbox() string { return c.mailbox }

func (c *fakeMessageConn) Select(_ context.Context, mailbox string) (*goimap.SelectData, error) {
	c.selected = append(c.selected, mailbox)
	if c.selectErr != nil {
		return nil, c.selectErr
	}
	c.mailbox = mailbox
	return &goimap.SelectData{}, nil
}

func (c *fakeMessageConn) OpenMessage(_ context.Context, uid goimap.UID, _ imap.OpenOptions) (*imap.OpenedMessage, error) {
	c.gotUID = uid
	if c.openErr != nil {
		return nil, c.openErr
	}
	return c.opened, nil
}

func (c *fakeMessageConn) UIDValidity() uint32 { return c.uidValidity }

func (c *fakeMessageConn) Release() { c.released++ }

// fakeMessageBorrower hands out one fake connection, or the borrow error.
type fakeMessageBorrower struct {
	conn messageConn
	err  error
}

func (b fakeMessageBorrower) Borrow(context.Context, string, string) (messageConn, error) {
	return b.conn, b.err
}

// TestPoolMessageSourceSelectsTheRequestedMailbox proves the adapter opens the
// message on the right folder: a borrowed connection sitting in INBOX is
// re-selected to the query's folder, and the lease is released afterwards.
func TestPoolMessageSourceSelectsTheRequestedMailbox(t *testing.T) {
	opened := &imap.OpenedMessage{UID: 42, Flags: 9, Message: &mailparse.Message{Plain: "body"}}
	conn := &fakeMessageConn{mailbox: "INBOX", uidValidity: 700, opened: opened}
	s := &PoolMessageSource{borrower: fakeMessageBorrower{conn: conn}}

	got, err := s.OpenMessage(t.Context(), MessageOpenQuery{
		Username: "alice", Password: "s3cret", Mailbox: "Archive", UID: 42,
	})
	if err != nil {
		t.Fatalf("OpenMessage: %v", err)
	}
	if len(conn.selected) != 1 || conn.selected[0] != "Archive" {
		t.Errorf("selected = %v, want [Archive]", conn.selected)
	}
	if conn.gotUID != 42 {
		t.Errorf("opened uid = %d, want 42", conn.gotUID)
	}
	if got.UID != 42 || got.Flags != 9 || got.UIDValidity != 700 || got.Message != opened.Message {
		t.Errorf("opened message = %+v, want uid 42, flags 9, uidvalidity 700 and the parsed message", got)
	}
	if conn.released != 1 {
		t.Errorf("release count = %d, want 1", conn.released)
	}
}

// TestPoolMessageSourceSkipsSelectWhenAlreadyThere proves the adapter does not
// re-issue SELECT when the borrowed connection already sits in the folder: the
// pool hands back the last-selected mailbox.
func TestPoolMessageSourceSkipsSelectWhenAlreadyThere(t *testing.T) {
	conn := &fakeMessageConn{mailbox: "Archive", opened: &imap.OpenedMessage{UID: 7}}
	s := &PoolMessageSource{borrower: fakeMessageBorrower{conn: conn}}

	if _, err := s.OpenMessage(t.Context(), MessageOpenQuery{Mailbox: "Archive", UID: 7}); err != nil {
		t.Fatalf("OpenMessage: %v", err)
	}
	if len(conn.selected) != 0 {
		t.Errorf("selected = %v, want no SELECT", conn.selected)
	}
}

// TestPoolMessageSourceReleasesTheLeaseOnFailure proves the failure paths do not
// leak a pooled connection: a failed SELECT or FETCH, and a failed borrow, are
// all returned with the lease released where one was taken.
func TestPoolMessageSourceReleasesTheLeaseOnFailure(t *testing.T) {
	selectErr := errors.New("select refused")
	conn := &fakeMessageConn{mailbox: "INBOX", selectErr: selectErr}
	s := &PoolMessageSource{borrower: fakeMessageBorrower{conn: conn}}
	if _, err := s.OpenMessage(t.Context(), MessageOpenQuery{Mailbox: "Archive"}); !errors.Is(err, selectErr) {
		t.Errorf("select failure = %v, want %v", err, selectErr)
	}
	if conn.released != 1 {
		t.Errorf("release count after a failed SELECT = %d, want 1", conn.released)
	}

	openErr := errors.New("fetch refused")
	conn = &fakeMessageConn{mailbox: "Archive", openErr: openErr}
	s = &PoolMessageSource{borrower: fakeMessageBorrower{conn: conn}}
	if _, err := s.OpenMessage(t.Context(), MessageOpenQuery{Mailbox: "Archive"}); !errors.Is(err, openErr) {
		t.Errorf("open failure = %v, want %v", err, openErr)
	}
	if conn.released != 1 {
		t.Errorf("release count after a failed FETCH = %d, want 1", conn.released)
	}

	borrowErr := errors.New("no connection")
	s = &PoolMessageSource{borrower: fakeMessageBorrower{err: borrowErr}}
	if _, err := s.OpenMessage(t.Context(), MessageOpenQuery{Mailbox: "Archive"}); !errors.Is(err, borrowErr) {
		t.Errorf("borrow failure = %v, want %v", err, borrowErr)
	}
}

// fakePartConn is the borrowed connection stand-in for one part download.
type fakePartConn struct {
	mailbox     string
	part        *imap.DownloadedPart
	selectErr   error
	downloadErr error

	selected []string
	gotOpts  imap.PartOptions
	released int
}

func (c *fakePartConn) Mailbox() string { return c.mailbox }

func (c *fakePartConn) Select(_ context.Context, mailbox string) (*goimap.SelectData, error) {
	c.selected = append(c.selected, mailbox)
	if c.selectErr != nil {
		return nil, c.selectErr
	}
	c.mailbox = mailbox
	return &goimap.SelectData{}, nil
}

func (c *fakePartConn) DownloadPart(_ context.Context, _ goimap.UID, _ string, opts imap.PartOptions) (*imap.DownloadedPart, error) {
	c.gotOpts = opts
	if c.downloadErr != nil {
		return nil, c.downloadErr
	}
	return c.part, nil
}

func (c *fakePartConn) Release() { c.released++ }

type fakePartBorrower struct {
	conn partConn
	err  error
}

func (b fakePartBorrower) Borrow(context.Context, string, string) (partConn, error) {
	return b.conn, b.err
}

// TestPoolPartSourceMapsTheDownloadAndCapsIt proves the part adapter hands the
// handler the fields it renders and always sets the total-bytes cap, so one
// request cannot stream unbounded data.
func TestPoolPartSourceMapsTheDownloadAndCapsIt(t *testing.T) {
	part := &imap.DownloadedPart{
		ContentType: "application/pdf",
		Filename:    "report.pdf",
		Size:        2048,
		Bytes:       []byte("%PDF-1.7"),
		Truncated:   true,
	}
	conn := &fakePartConn{mailbox: "INBOX", part: part}
	s := &PoolPartSource{borrower: fakePartBorrower{conn: conn}}

	got, err := s.OpenPart(t.Context(), PartQuery{
		Username: "alice", Password: "s3cret", Mailbox: "Archive", UID: 5, Section: "2",
	})
	if err != nil {
		t.Fatalf("OpenPart: %v", err)
	}
	if len(conn.selected) != 1 || conn.selected[0] != "Archive" {
		t.Errorf("selected = %v, want [Archive]", conn.selected)
	}
	if got.ContentType != "application/pdf" || got.Filename != "report.pdf" ||
		got.Size != 2048 || string(got.Bytes) != "%PDF-1.7" || !got.Truncated {
		t.Errorf("part = %+v, want the download's fields mapped through", got)
	}
	if conn.gotOpts.MaxTotalBytes != imap.DefaultPartBytes {
		t.Errorf("MaxTotalBytes = %d, want the shared default %d", conn.gotOpts.MaxTotalBytes, imap.DefaultPartBytes)
	}
	if conn.released != 1 {
		t.Errorf("release count = %d, want 1", conn.released)
	}
}

// TestPoolPartSourceReleasesTheLeaseOnFailure proves the part adapter does not
// leak a connection when the select or the download fails.
func TestPoolPartSourceReleasesTheLeaseOnFailure(t *testing.T) {
	selectErr := errors.New("select refused")
	conn := &fakePartConn{mailbox: "INBOX", selectErr: selectErr}
	s := &PoolPartSource{borrower: fakePartBorrower{conn: conn}}
	if _, err := s.OpenPart(t.Context(), PartQuery{Mailbox: "Archive"}); !errors.Is(err, selectErr) {
		t.Errorf("select failure = %v, want %v", err, selectErr)
	}
	if conn.released != 1 {
		t.Errorf("release count after a failed SELECT = %d, want 1", conn.released)
	}

	downloadErr := errors.New("fetch refused")
	conn = &fakePartConn{mailbox: "Archive", downloadErr: downloadErr}
	s = &PoolPartSource{borrower: fakePartBorrower{conn: conn}}
	if _, err := s.OpenPart(t.Context(), PartQuery{Mailbox: "Archive"}); !errors.Is(err, downloadErr) {
		t.Errorf("download failure = %v, want %v", err, downloadErr)
	}
	if conn.released != 1 {
		t.Errorf("release count after a failed FETCH = %d, want 1", conn.released)
	}

	borrowErr := errors.New("no connection")
	s = &PoolPartSource{borrower: fakePartBorrower{err: borrowErr}}
	if _, err := s.OpenPart(t.Context(), PartQuery{Mailbox: "Archive"}); !errors.Is(err, borrowErr) {
		t.Errorf("borrow failure = %v, want %v", err, borrowErr)
	}
}

// fakeFolderConn is the borrowed connection stand-in for the folder operations.
type fakeFolderConn struct {
	folders   []*imap.Folder
	listErr   error
	createErr error
	quota     imap.Quota
	quotaErr  error

	created  []string
	released int
}

func (c *fakeFolderConn) ListFolders(context.Context) ([]*imap.Folder, error) {
	if c.listErr != nil {
		return nil, c.listErr
	}
	return c.folders, nil
}

func (c *fakeFolderConn) CreateMailbox(_ context.Context, name string) error {
	if c.createErr != nil {
		return c.createErr
	}
	c.created = append(c.created, name)
	return nil
}

func (c *fakeFolderConn) QuotaRoot(_ context.Context, _ string) (imap.Quota, error) {
	if c.quotaErr != nil {
		return imap.Quota{}, c.quotaErr
	}
	return c.quota, nil
}

func (c *fakeFolderConn) Release() { c.released++ }

type fakeFolderBorrower struct {
	conn folderConn
	err  error
}

func (b fakeFolderBorrower) Borrow(context.Context, string, string) (folderConn, error) {
	return b.conn, b.err
}

// TestPoolFolderSourceMapsTheNestedTree proves the folder listing preserves
// nesting and special-use roles for the sidebar, and releases the lease.
func TestPoolFolderSourceMapsTheNestedTree(t *testing.T) {
	conn := &fakeFolderConn{folders: []*imap.Folder{{
		Name:       "INBOX",
		SpecialUse: imap.SpecialUseSent,
		Children:   []*imap.Folder{{Name: "INBOX.Reply Later"}},
	}}}
	s := &PoolFolderSource{borrower: fakeFolderBorrower{conn: conn}}

	nodes, err := s.ListFolders(t.Context(), "alice", "s3cret")
	if err != nil {
		t.Fatalf("ListFolders: %v", err)
	}
	if len(nodes) != 1 || nodes[0].Name != "INBOX" || nodes[0].SpecialUse != mailbox.SpecialUseSent {
		t.Fatalf("nodes = %+v, want INBOX with its role", nodes)
	}
	if len(nodes[0].Children) != 1 || nodes[0].Children[0].Name != "INBOX.Reply Later" {
		t.Errorf("children = %+v, want the nested mailbox", nodes[0].Children)
	}
	if conn.released != 1 {
		t.Errorf("release count = %d, want 1", conn.released)
	}
}

// TestPoolFolderSourceReportsAListingFailure proves a failed LIST is returned
// with the lease released.
func TestPoolFolderSourceReportsAListingFailure(t *testing.T) {
	listErr := errors.New("list refused")
	conn := &fakeFolderConn{listErr: listErr}
	s := &PoolFolderSource{borrower: fakeFolderBorrower{conn: conn}}

	if _, err := s.ListFolders(t.Context(), "alice", "s3cret"); !errors.Is(err, listErr) {
		t.Errorf("ListFolders failure = %v, want %v", err, listErr)
	}
	if conn.released != 1 {
		t.Errorf("release count = %d, want 1", conn.released)
	}
}

// TestPoolFolderSourceEnsuresOnlyAMissingFolder proves the attention-folder
// create lists first and only issues CREATE when the mailbox is absent.
func TestPoolFolderSourceEnsuresOnlyAMissingFolder(t *testing.T) {
	conn := &fakeFolderConn{folders: []*imap.Folder{{Name: "INBOX"}}}
	s := &PoolFolderSource{borrower: fakeFolderBorrower{conn: conn}}

	if err := s.EnsureFolder(t.Context(), "alice", "s3cret", "INBOX.Reply Later"); err != nil {
		t.Fatalf("EnsureFolder: %v", err)
	}
	if len(conn.created) != 1 || conn.created[0] != "INBOX.Reply Later" {
		t.Errorf("created = %v, want the missing attention folder", conn.created)
	}

	conn.created = nil
	if err := s.EnsureFolder(t.Context(), "alice", "s3cret", "INBOX"); err != nil {
		t.Fatalf("EnsureFolder(existing): %v", err)
	}
	if len(conn.created) != 0 {
		t.Errorf("created = %v, want no CREATE for an existing mailbox", conn.created)
	}
	if conn.released != 2 {
		t.Errorf("release count = %d, want one per borrow", conn.released)
	}
}

// TestPoolFolderSourceReadsTheQuota proves the quota extension borrows the same
// pooled connection and returns the root's STORAGE figures.
func TestPoolFolderSourceReadsTheQuota(t *testing.T) {
	want := mailbox.Quota{Used: 1024, Limit: 4096, Available: true}
	conn := &fakeFolderConn{quota: imap.Quota{Used: want.Used, Limit: want.Limit, Available: want.Available}}
	s := &PoolFolderSource{borrower: fakeFolderBorrower{conn: conn}}

	got, err := s.Quota(t.Context(), "alice", "s3cret")
	if err != nil {
		t.Fatalf("Quota: %v", err)
	}
	if got != want {
		t.Errorf("quota = %+v, want %+v", got, want)
	}
	if conn.released != 1 {
		t.Errorf("release count = %d, want 1", conn.released)
	}
}

// TestPoolFolderSourceReportsBorrowFailures proves every folder operation
// returns a checkout failure rather than dereferencing a nil connection.
func TestPoolFolderSourceReportsBorrowFailures(t *testing.T) {
	borrowErr := errors.New("no connection")
	s := &PoolFolderSource{borrower: fakeFolderBorrower{err: borrowErr}}

	if _, err := s.ListFolders(t.Context(), "alice", "s3cret"); !errors.Is(err, borrowErr) {
		t.Errorf("ListFolders = %v, want %v", err, borrowErr)
	}
	if err := s.EnsureFolder(t.Context(), "alice", "s3cret", "X"); !errors.Is(err, borrowErr) {
		t.Errorf("EnsureFolder = %v, want %v", err, borrowErr)
	}
	if _, err := s.Quota(t.Context(), "alice", "s3cret"); !errors.Is(err, borrowErr) {
		t.Errorf("Quota = %v, want %v", err, borrowErr)
	}
}

// TestPoolFolderSourceReportsAQuotaFailure proves an unsupported or failed
// QUOTA is returned rather than shown as a zero-byte quota.
func TestPoolFolderSourceReportsAQuotaFailure(t *testing.T) {
	quotaErr := errors.New("quota unsupported")
	conn := &fakeFolderConn{quotaErr: quotaErr}
	s := &PoolFolderSource{borrower: fakeFolderBorrower{conn: conn}}

	if _, err := s.Quota(t.Context(), "alice", "s3cret"); !errors.Is(err, quotaErr) {
		t.Errorf("Quota = %v, want %v", err, quotaErr)
	}
	if conn.released != 1 {
		t.Errorf("release count = %d, want 1", conn.released)
	}
}
