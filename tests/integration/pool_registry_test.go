// This file exercises the per-user pool registry in internal/imap against the
// provided mail server: that two sequential requests for the same user reuse
// one authenticated connection, and that the production FolderSource adapter
// lists the real folder tree. It skips when the shared dev environment is
// unavailable, so a plain `go test ./...` stays green without the dev services.
//
// It uses the test3 SELECT-only lane that pool_test.go already reserves.
package integration

import (
	"context"
	"testing"
	"time"

	"git.assilvestrar.club/lourenco/squaresphere/internal/imap"
	"git.assilvestrar.club/lourenco/squaresphere/internal/server"
)

// TestRegistryReusesConnectionAcrossRequests proves two sequential checkouts
// for the same user come back with the same authenticated client: the registry
// owns one pool, so the second request does not dial or log in again.
func TestRegistryReusesConnectionAcrossRequests(t *testing.T) {
	host, port, user, pass := registryAccountEnv(t)

	registry, err := imap.NewRegistry(imap.Config{Host: host, Port: port}, imap.RegistryOptions{
		Pool: imap.PoolOptions{MaxConns: 1},
	})
	if err != nil {
		t.Fatalf("NewRegistry: %v", err)
	}
	t.Cleanup(func() {
		if err := registry.Close(); err != nil {
			t.Logf("registry close: %v", err)
		}
	})

	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()

	first, err := registry.Acquire(ctx, user, pass)
	if err != nil {
		t.Fatalf("first Acquire: %v", err)
	}
	firstClient := first.Client()
	first.Release()

	second, err := registry.Acquire(ctx, user, pass)
	if err != nil {
		t.Fatalf("second Acquire: %v", err)
	}
	defer second.Release()

	if second.Client() != firstClient {
		t.Error("second request dialled a new connection; want the same pooled session reused")
	}
}

// TestPoolFolderSourceListsRealFolders proves the production FolderSource
// adapter renders the account's real mailboxes through the registry, so /mail
// lists real folders rather than an empty tree.
func TestPoolFolderSourceListsRealFolders(t *testing.T) {
	host, port, user, pass := registryAccountEnv(t)

	registry, err := imap.NewRegistry(imap.Config{Host: host, Port: port}, imap.RegistryOptions{})
	if err != nil {
		t.Fatalf("NewRegistry: %v", err)
	}
	t.Cleanup(func() {
		if err := registry.Close(); err != nil {
			t.Logf("registry close: %v", err)
		}
	})

	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()

	src := server.NewPoolFolderSource(registry)
	nodes, err := src.ListFolders(ctx, user, pass)
	if err != nil {
		t.Fatalf("ListFolders: %v", err)
	}
	if !hasFolder(nodes, "INBOX") {
		t.Errorf("folder tree %v is missing INBOX", folderNames(nodes))
	}

	// A second listing rides the same pooled connection without error.
	if _, err := src.ListFolders(ctx, user, pass); err != nil {
		t.Fatalf("second ListFolders: %v", err)
	}
}

// registryAccountEnv returns the IMAP host, port and the test3 SELECT-only
// lane's credentials through the suite's single lane resolver, skipping when
// the environment file is absent.
func registryAccountEnv(t *testing.T) (host string, port int, user, pass string) {
	t.Helper()
	acct := accountFor(t, lane3)
	return acct.host, acct.port, acct.user, acct.pass
}

// hasFolder reports whether the tree contains a folder with the given name.
func hasFolder(nodes []*server.FolderNode, name string) bool {
	for _, n := range nodes {
		if n.Name == name || hasFolder(n.Children, name) {
			return true
		}
	}
	return false
}

// folderNames flattens the tree for failure messages.
func folderNames(nodes []*server.FolderNode) []string {
	var names []string
	for _, n := range nodes {
		names = append(names, n.Name)
		names = append(names, folderNames(n.Children)...)
	}
	return names
}
