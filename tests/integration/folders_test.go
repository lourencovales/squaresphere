package integration

import (
	"net"
	"strconv"
	"testing"
	"time"

	"git.assilvestrar.club/lourenco/squaresphere/internal/imap"
)

// TestFoldersListSpecialUse runs folder discovery against the provided mail
// server: it logs in as test1, issues IMAP LIST, and asserts the four
// special-use folders the server provisions are recognized. It skips when the
// shared dev environment file is absent.
func TestFoldersListSpecialUse(t *testing.T) {
	loadDevEnv(t)

	host := requireEnv(t, "SQUARESPHERE_IMAP_HOST")
	port, err := strconv.Atoi(requireEnv(t, "SQUARESPHERE_IMAP_PORT"))
	if err != nil {
		t.Fatalf("SQUARESPHERE_IMAP_PORT: %v", err)
	}
	user := requireEnv(t, "SQUARESPHERE_TEST1_USER")
	pass := requireEnv(t, "SQUARESPHERE_TEST1_PASS")

	c, err := imap.Dial(imap.Config{
		Host:   host,
		Port:   port,
		Dialer: &net.Dialer{Timeout: 10 * time.Second},
	})
	if err != nil {
		t.Fatalf("dial %s:%d: %v", host, port, err)
	}
	defer c.Close()

	if err := c.Login(user, pass); err != nil {
		t.Fatalf("login %s: %v", user, err)
	}

	roots, err := c.ListFolders()
	if err != nil {
		t.Fatalf("ListFolders: %v", err)
	}

	byUse := map[imap.SpecialUse]string{}
	for _, f := range flattenFolders(roots) {
		if f.SpecialUse != imap.SpecialUseNone {
			byUse[f.SpecialUse] = f.Name
		}
	}
	for _, want := range []imap.SpecialUse{
		imap.SpecialUseSent,
		imap.SpecialUseDrafts,
		imap.SpecialUseTrash,
		imap.SpecialUseJunk,
	} {
		if byUse[want] == "" {
			t.Errorf("special-use role %d not recognized; listed folders: %v", want, folderTreeNames(roots))
		}
	}
	if _, ok := byUse[imap.SpecialUseNone]; ok {
		t.Errorf("a folder was assigned SpecialUseNone as a role; listed folders: %v", folderTreeNames(roots))
	}
}

// flattenFolders returns every folder in the tree, parents before children.
func flattenFolders(roots []*imap.Folder) []*imap.Folder {
	var all []*imap.Folder
	for _, root := range roots {
		all = append(all, root)
		all = append(all, flattenFolders(root.Children)...)
	}
	return all
}

// folderTreeNames renders the tree as slash-joined paths for diagnostics.
func folderTreeNames(roots []*imap.Folder) []string {
	var names []string
	for _, root := range roots {
		names = append(names, fmtNode(root))
	}
	return names
}

func fmtNode(f *imap.Folder) string {
	name := f.Name
	for _, child := range f.Children {
		name += " -> " + fmtNode(child)
	}
	return name
}
