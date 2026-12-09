package imap_test

import (
	"bufio"
	"crypto/tls"
	"fmt"
	"net"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"

	"git.assilvestrar.club/lourenco/squaresphere/internal/imap"
)

func TestListFoldersBuildsNestedTree(t *testing.T) {
	srv := newListingServer(t, listingConfig{
		delim: "/",
		mailboxes: []fakeMailbox{
			{name: "INBOX"},
			{name: "Archive", attrs: []string{`\HasChildren`}},
			{name: "Archive/2025", attrs: []string{`\HasChildren`}},
			{name: "Archive/2025/Q1"},
		},
	})

	roots := listFolders(t, srv)
	assertFolderNames(t, "roots", roots, "INBOX", "Archive")

	archive := findFolder(t, roots, "Archive")
	if archive.Delimiter != '/' {
		t.Errorf("Archive delimiter = %q, want '/'", archive.Delimiter)
	}
	if got := folderNames(archive.Children); !slices.Equal(got, []string{"Archive/2025"}) {
		t.Fatalf("Archive children = %v, want [Archive/2025]", got)
	}
	year := archive.Children[0]
	if got := folderNames(year.Children); !slices.Equal(got, []string{"Archive/2025/Q1"}) {
		t.Errorf("Archive/2025 children = %v, want [Archive/2025/Q1]", got)
	}
	if len(year.Children[0].Children) != 0 {
		t.Errorf("Archive/2025/Q1 children = %v, want none", folderNames(year.Children[0].Children))
	}
}

func TestListFoldersHonoursNonSlashDelimiter(t *testing.T) {
	srv := newListingServer(t, listingConfig{
		delim: ".",
		mailboxes: []fakeMailbox{
			{name: "INBOX"},
			{name: "INBOX.Work", attrs: []string{`\HasChildren`}},
			{name: "INBOX.Work.Reports"},
		},
	})

	roots := listFolders(t, srv)
	assertFolderNames(t, "roots", roots, "INBOX")

	inbox := roots[0]
	if inbox.Delimiter != '.' {
		t.Fatalf("INBOX delimiter = %q, want '.'", inbox.Delimiter)
	}
	if got := folderNames(inbox.Children); !slices.Equal(got, []string{"INBOX.Work"}) {
		t.Fatalf("INBOX children = %v, want [INBOX.Work]", got)
	}
	work := inbox.Children[0]
	if got := folderNames(work.Children); !slices.Equal(got, []string{"INBOX.Work.Reports"}) {
		t.Errorf("INBOX.Work children = %v, want [INBOX.Work.Reports]", got)
	}
}

func TestListFoldersReadsSpecialUseAttributes(t *testing.T) {
	srv := newListingServer(t, listingConfig{
		delim:               "/",
		advertiseSpecialUse: true,
		mailboxes: []fakeMailbox{
			{name: "INBOX"},
			{name: "Gesendet", attrs: []string{`\Sent`}},
			{name: "Entwürfe", attrs: []string{`\Drafts`}},
			{name: "Papierkorb", attrs: []string{`\Trash`}},
			{name: "Spamverdacht", attrs: []string{`\Junk`}},
			{name: "Altes", attrs: []string{`\Archive`}},
		},
	})

	roots := listFolders(t, srv)
	assertSpecialUse(t, roots, "Altes", imap.SpecialUseArchive)
	assertSpecialUse(t, roots, "Gesendet", imap.SpecialUseSent)
	assertSpecialUse(t, roots, "Entwürfe", imap.SpecialUseDrafts)
	assertSpecialUse(t, roots, "Papierkorb", imap.SpecialUseTrash)
	assertSpecialUse(t, roots, "Spamverdacht", imap.SpecialUseJunk)
	assertSpecialUse(t, roots, "INBOX", imap.SpecialUseNone)

	if got := srv.listCommand(); !strings.Contains(got, "RETURN (SPECIAL-USE)") {
		t.Errorf("LIST command = %q, want it to request RETURN (SPECIAL-USE) from a SPECIAL-USE server", got)
	}
}

func TestListFoldersFallsBackToNamesWithoutSpecialUse(t *testing.T) {
	srv := newListingServer(t, listingConfig{
		delim: "/",
		mailboxes: []fakeMailbox{
			{name: "INBOX"},
			{name: "Sent"},
			{name: "Drafts"},
			{name: "Trash"},
			{name: "Junk"},
		},
	})

	roots := listFolders(t, srv)
	assertSpecialUse(t, roots, "Sent", imap.SpecialUseSent)
	assertSpecialUse(t, roots, "Drafts", imap.SpecialUseDrafts)
	assertSpecialUse(t, roots, "Trash", imap.SpecialUseTrash)
	assertSpecialUse(t, roots, "Junk", imap.SpecialUseJunk)
	assertSpecialUse(t, roots, "INBOX", imap.SpecialUseNone)

	if got := srv.listCommand(); strings.Contains(got, "RETURN") {
		t.Errorf("LIST command = %q, want no RETURN option against a server without SPECIAL-USE", got)
	}
}

// TestListFoldersClassifiesUntaggedMailboxByNameOnSpecialUseServer pins the
// documented fallback: a server that advertises SPECIAL-USE may still leave a
// mailbox untagged (RFC 6154 tags are optional per mailbox), so an untagged
// "Trash" is still classified by name rather than treated as an ordinary
// folder.
func TestListFoldersClassifiesUntaggedMailboxByNameOnSpecialUseServer(t *testing.T) {
	srv := newListingServer(t, listingConfig{
		delim:               "/",
		advertiseSpecialUse: true,
		mailboxes: []fakeMailbox{
			{name: "INBOX"},
			{name: "Gesendet", attrs: []string{`\Sent`}},
			{name: "Trash"}, // advertised capability, but this mailbox is untagged
		},
	})

	roots := listFolders(t, srv)
	assertSpecialUse(t, roots, "Gesendet", imap.SpecialUseSent)
	assertSpecialUse(t, roots, "Trash", imap.SpecialUseTrash)
	assertSpecialUse(t, roots, "INBOX", imap.SpecialUseNone)

	if got := srv.listCommand(); !strings.Contains(got, "RETURN (SPECIAL-USE)") {
		t.Errorf("LIST command = %q, want it to request RETURN (SPECIAL-USE)", got)
	}
}

func TestListFoldersReturnsErrorWhenListIsRejected(t *testing.T) {
	for _, status := range []string{"NO", "BAD"} {
		t.Run(status, func(t *testing.T) {
			srv := newListingServer(t, listingConfig{
				delim:     "/",
				listErr:   status,
				mailboxes: []fakeMailbox{{name: "INBOX"}},
			})

			folders, err := dialLogin(t, srv).ListFolders()
			if err == nil {
				t.Fatalf("ListFolders = %v, want an error when the server rejects LIST", folders)
			}
			if folders != nil {
				t.Errorf("ListFolders returned %v alongside the error, want no folders", folders)
			}
			if !strings.Contains(err.Error(), "list mailboxes") {
				t.Errorf("error = %v, want it wrapped with the list-mailboxes context", err)
			}
		})
	}
}

// listingConfig configures the fake LIST server.
type listingConfig struct {
	delim               string
	advertiseSpecialUse bool
	// advertiseListStatus makes CAPABILITY advertise LIST-STATUS (RFC 5819), so
	// a test can drive the RETURN STATUS request and its unseen counts.
	advertiseListStatus bool
	// unseen maps a mailbox name to the UNSEEN count the fake server reports in
	// its per-mailbox STATUS response when the client asked for one.
	unseen map[string]uint32
	// listErr, when set, is the status ("NO" or "BAD") the fake server returns
	// to LIST instead of a mailbox listing.
	listErr string
	// createErr, when set, is the status the fake server returns to CREATE
	// instead of accepting the mailbox.
	createErr string
	mailboxes []fakeMailbox
}

// fakeMailbox is one mailbox the fake server reports, with optional attributes.
type fakeMailbox struct {
	name  string
	attrs []string
}

// listingServer is a minimal implicit-TLS IMAP server that answers CAPABILITY,
// LOGIN, LIST, CREATE and LOGOUT for the folder-discovery tests. It records the
// raw LIST and CREATE commands so a test can assert whether SPECIAL-USE was
// requested and whether a CREATE was sent at all.
type listingServer struct {
	host string
	port int

	mu         sync.Mutex
	listCmd    string
	createCmds []string
}

func newListingServer(t *testing.T, cfg listingConfig) *listingServer {
	t.Helper()

	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	tlsLn := tls.NewListener(ln, selfSignedTLSConfig(t))
	s := &listingServer{}
	go func() {
		for {
			conn, err := tlsLn.Accept()
			if err != nil {
				return // listener closed at cleanup
			}
			go s.serve(conn, cfg)
		}
	}()
	t.Cleanup(func() { tlsLn.Close() })

	host, portStr, err := net.SplitHostPort(ln.Addr().String())
	if err != nil {
		t.Fatalf("split addr: %v", err)
	}
	port, err := strconv.Atoi(portStr)
	if err != nil {
		t.Fatalf("parse port: %v", err)
	}
	s.host, s.port = host, port
	return s
}

func (s *listingServer) config() imap.Config {
	return imap.Config{
		Host:      s.host,
		Port:      s.port,
		TLSConfig: &tls.Config{InsecureSkipVerify: true},
	}
}

func (s *listingServer) listCommand() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.listCmd
}

// createCommands returns the raw CREATE commands the server read, in order, so a
// test can prove both that CREATE ran and that it did not.
func (s *listingServer) createCommands() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]string(nil), s.createCmds...)
}

func (s *listingServer) serve(conn net.Conn, cfg listingConfig) {
	defer conn.Close()

	if _, err := conn.Write([]byte("* OK [CAPABILITY IMAP4rev1] fake ready\r\n")); err != nil {
		return
	}
	br := bufio.NewReader(conn)
	for {
		line, err := br.ReadString('\n')
		if err != nil {
			return
		}
		tag, rest, _ := strings.Cut(strings.TrimSpace(line), " ")
		command, _, _ := strings.Cut(rest, " ")

		switch strings.ToUpper(command) {
		case "CAPABILITY":
			caps := "IMAP4rev1"
			if cfg.advertiseSpecialUse {
				caps += " LIST-EXTENDED SPECIAL-USE"
			}
			if cfg.advertiseListStatus {
				caps += " LIST-STATUS"
			}
			fmt.Fprintf(conn, "* CAPABILITY %s\r\n%s OK CAPABILITY completed\r\n", caps, tag)
		case "LOGIN":
			fmt.Fprintf(conn, "%s OK LOGIN completed\r\n", tag)
		case "LIST":
			s.mu.Lock()
			s.listCmd = strings.TrimSpace(line)
			s.mu.Unlock()
			if cfg.listErr != "" {
				fmt.Fprintf(conn, "%s %s LIST failed\r\n", tag, cfg.listErr)
				continue
			}
			for _, mbox := range cfg.mailboxes {
				fmt.Fprintf(conn, "* LIST (%s) %q %q\r\n", strings.Join(mbox.attrs, " "), cfg.delim, mbox.name)
				if strings.Contains(strings.ToUpper(s.listCmd), "RETURN (STATUS") {
					fmt.Fprintf(conn, "* STATUS %q (UNSEEN %d)\r\n", mbox.name, cfg.unseen[mbox.name])
				}
			}
			fmt.Fprintf(conn, "%s OK LIST completed\r\n", tag)
		case "CREATE":
			s.mu.Lock()
			s.createCmds = append(s.createCmds, strings.TrimSpace(line))
			s.mu.Unlock()
			if cfg.createErr != "" {
				fmt.Fprintf(conn, "%s %s CREATE failed\r\n", tag, cfg.createErr)
				continue
			}
			fmt.Fprintf(conn, "%s OK CREATE completed\r\n", tag)
		case "LOGOUT":
			fmt.Fprintf(conn, "* BYE Logging out\r\n%s OK LOGOUT completed\r\n", tag)
			return
		default:
			fmt.Fprintf(conn, "%s OK completed\r\n", tag)
		}
	}
}

// dialLogin dials the fake server and authenticates, returning the ready client.
func dialLogin(t *testing.T, srv *listingServer) *imap.Client {
	t.Helper()
	c, err := imap.Dial(srv.config())
	if err != nil {
		t.Fatalf("Dial: %v", err)
	}
	t.Cleanup(func() { c.Close() })
	if err := c.Login("alice", "s3cret"); err != nil {
		t.Fatalf("Login: %v", err)
	}
	return c
}

// listFolders dials the fake server, logs in and runs ListFolders.
func listFolders(t *testing.T, srv *listingServer) []*imap.Folder {
	t.Helper()
	c := dialLogin(t, srv)
	roots, err := c.ListFolders()
	if err != nil {
		t.Fatalf("ListFolders: %v", err)
	}
	return roots
}

// findFolder returns the top-level folder with the given name.
func findFolder(t *testing.T, roots []*imap.Folder, name string) *imap.Folder {
	t.Helper()
	for _, f := range roots {
		if f.Name == name {
			return f
		}
	}
	t.Fatalf("folder %q not found among roots %v", name, folderNames(roots))
	return nil
}

func assertFolderNames(t *testing.T, what string, folders []*imap.Folder, want ...string) {
	t.Helper()
	if got := folderNames(folders); !slices.Equal(got, want) {
		t.Errorf("%s = %v, want %v", what, got, want)
	}
}

func assertSpecialUse(t *testing.T, roots []*imap.Folder, name string, want imap.SpecialUse) {
	t.Helper()
	f := findFolder(t, roots, name)
	if f.SpecialUse != want {
		t.Errorf("%s special use = %d, want %d", name, f.SpecialUse, want)
	}
}

func folderNames(folders []*imap.Folder) []string {
	return slices.Collect(func(yield func(string) bool) {
		for _, f := range folders {
			if !yield(f.Name) {
				return
			}
		}
	})
}

// TestFolderCreatorCreatesMissingMailbox proves the first half of D13: a folder
// the account does not have is created with IMAP CREATE, by its exact top-level
// name.
func TestFolderCreatorCreatesMissingMailbox(t *testing.T) {
	srv := newListingServer(t, listingConfig{
		delim:     "/",
		mailboxes: []fakeMailbox{{name: "INBOX"}},
	})

	if err := (imap.FolderCreator{}).Create(t.Context(), createConn(t, srv), "Reply Later"); err != nil {
		t.Fatalf("Create: %v", err)
	}

	cmds := srv.createCommands()
	if len(cmds) != 1 {
		t.Fatalf("CREATE commands = %v, want exactly one", cmds)
	}
	if !strings.Contains(cmds[0], "CREATE") || !strings.Contains(cmds[0], `"Reply Later"`) {
		t.Errorf("CREATE command = %q, want the exact top-level name", cmds[0])
	}
}

// TestFolderCreatorReusesAnExistingMailbox proves the second half: an account
// that already has the folder gets no CREATE at all, so a second use is not an
// already-exists error and the server's own error text is never parsed.
func TestFolderCreatorReusesAnExistingMailbox(t *testing.T) {
	srv := newListingServer(t, listingConfig{
		delim:     "/",
		mailboxes: []fakeMailbox{{name: "INBOX"}, {name: "Set Aside"}},
	})

	if err := (imap.FolderCreator{}).Create(t.Context(), createConn(t, srv), "Set Aside"); err != nil {
		t.Fatalf("Create: %v", err)
	}

	if cmds := srv.createCommands(); len(cmds) != 0 {
		t.Errorf("CREATE commands = %v, want none for an existing folder", cmds)
	}
}

// TestFolderCreatorOnlyMatchesATopLevelExactName proves a mailbox that is nested
// under another one — and therefore carries a qualified name — does not stand in
// for the top-level folder: the attention folders are never created inside a
// hierarchy.
func TestFolderCreatorOnlyMatchesATopLevelExactName(t *testing.T) {
	srv := newListingServer(t, listingConfig{
		delim: "/",
		mailboxes: []fakeMailbox{
			{name: "INBOX", attrs: []string{`\HasChildren`}},
			{name: "INBOX/Reply Later"},
		},
	})

	if err := (imap.FolderCreator{}).Create(t.Context(), createConn(t, srv), "Reply Later"); err != nil {
		t.Fatalf("Create: %v", err)
	}

	if cmds := srv.createCommands(); len(cmds) != 1 {
		t.Errorf("CREATE commands = %v, want one for the missing top-level folder", cmds)
	}
}

// TestFolderCreatorReportsACreateFailure proves a rejected CREATE is returned
// with the folder's name, so the handler can say which folder is missing and
// leave the messages where they are.
func TestFolderCreatorReportsACreateFailure(t *testing.T) {
	srv := newListingServer(t, listingConfig{
		delim:     "/",
		createErr: "NO",
		mailboxes: []fakeMailbox{{name: "INBOX"}},
	})

	err := (imap.FolderCreator{}).Create(t.Context(), createConn(t, srv), "Reply Later")
	if err == nil {
		t.Fatal("Create error = nil, want the rejected CREATE reported")
	}
	if !strings.Contains(err.Error(), `create "Reply Later"`) {
		t.Errorf("error = %v, want it to name the folder it could not create", err)
	}
}

// TestFolderCreatorReportsAListFailure proves the idempotence check is not
// skipped when LIST fails: without knowing whether the folder exists, no CREATE
// is sent and the failure is reported.
func TestFolderCreatorReportsAListFailure(t *testing.T) {
	srv := newListingServer(t, listingConfig{
		delim:     "/",
		listErr:   "NO",
		mailboxes: []fakeMailbox{{name: "INBOX"}},
	})

	if err := (imap.FolderCreator{}).Create(t.Context(), createConn(t, srv), "Reply Later"); err == nil {
		t.Fatal("Create error = nil, want the failed LIST reported")
	}
	if cmds := srv.createCommands(); len(cmds) != 0 {
		t.Errorf("CREATE commands = %v, want none when the existence check failed", cmds)
	}
}

// TestFolderCreatorRejectsAnEmptyName proves a nameless CREATE never reaches the
// server: the name is the whole command.
func TestFolderCreatorRejectsAnEmptyName(t *testing.T) {
	srv := newListingServer(t, listingConfig{delim: "/", mailboxes: []fakeMailbox{{name: "INBOX"}}})

	if err := (imap.FolderCreator{}).Create(t.Context(), createConn(t, srv), ""); err == nil {
		t.Fatal("Create of an empty name error = nil, want a refusal")
	}
	if cmds := srv.createCommands(); len(cmds) != 0 {
		t.Errorf("CREATE commands = %v, want none for an empty name", cmds)
	}
}

// createConn checks a pooled connection out of the fake LIST server: the seam the
// folder creator drives, which a bare *imap.Client is not.
func createConn(t *testing.T, srv *listingServer) *imap.Conn {
	t.Helper()
	p, err := imap.NewPool(srv.config(), "alice", "s3cret", imap.PoolOptions{MaxConns: 1})
	if err != nil {
		t.Fatalf("NewPool: %v", err)
	}
	t.Cleanup(func() {
		if err := p.Close(); err != nil {
			t.Logf("pool close: %v", err)
		}
	})
	conn, err := p.Acquire(t.Context())
	if err != nil {
		t.Fatalf("Acquire: %v", err)
	}
	t.Cleanup(conn.Release)
	return conn
}

// TestListFoldersCarriesUnseenCountsWhenAdvertised proves the LIST-STATUS
// integration: a server advertising LIST-STATUS is asked for RETURN STATUS
// (UNSEEN), and each folder carries the count its STATUS response reported.
func TestListFoldersCarriesUnseenCountsWhenAdvertised(t *testing.T) {
	srv := newListingServer(t, listingConfig{
		delim:               "/",
		advertiseListStatus: true,
		mailboxes:           []fakeMailbox{{name: "INBOX"}, {name: "Sent"}},
		unseen:              map[string]uint32{"INBOX": 3, "Sent": 0},
	})

	folders, err := dialLogin(t, srv).ListFolders()
	if err != nil {
		t.Fatalf("ListFolders: %v", err)
	}
	if cmd := srv.listCommand(); !strings.Contains(strings.ToUpper(cmd), "RETURN (STATUS") {
		t.Errorf("LIST command %q does not ask for RETURN STATUS on a LIST-STATUS server", cmd)
	}
	byName := map[string]*imap.Folder{}
	for _, f := range folders {
		byName[f.Name] = f
	}
	if got := byName["INBOX"].Unseen; got != 3 {
		t.Errorf("INBOX Unseen = %d, want 3", got)
	}
	if got := byName["Sent"].Unseen; got != 0 {
		t.Errorf("Sent Unseen = %d, want 0", got)
	}
}

// TestListFoldersSkipsUnseenWhenNotAdvertised proves the probe gates the
// request: a server without LIST-STATUS is never sent RETURN STATUS, and the
// folders carry no counts (the degradation the contract promises).
func TestListFoldersSkipsUnseenWhenNotAdvertised(t *testing.T) {
	srv := newListingServer(t, listingConfig{
		delim:     "/",
		mailboxes: []fakeMailbox{{name: "INBOX"}},
		unseen:    map[string]uint32{"INBOX": 7},
	})

	folders, err := dialLogin(t, srv).ListFolders()
	if err != nil {
		t.Fatalf("ListFolders: %v", err)
	}
	if cmd := srv.listCommand(); strings.Contains(strings.ToUpper(cmd), "RETURN (STATUS") {
		t.Errorf("LIST command %q asks for RETURN STATUS on a server without LIST-STATUS", cmd)
	}
	for _, f := range folders {
		if f.Unseen != 0 {
			t.Errorf("%s Unseen = %d, want 0: no STATUS was requested", f.Name, f.Unseen)
		}
	}
}
