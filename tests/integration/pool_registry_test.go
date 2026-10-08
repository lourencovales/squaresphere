// This file exercises the per-user pool registry in internal/imap against the
// provided mail server: that two sequential requests for the same user reuse
// one authenticated connection, and that the production FolderSource adapter
// lists the real folder tree. It skips when the shared dev environment is
// unavailable, so a plain `go test ./...` stays green without the dev services.
//
// It is deliberately self-contained: it does not call the loaders in
// dev_env_test.go/imap_wrapper_test.go/fixtures_test.go/pool_test.go, so those
// tickets stay independent. It uses the test3 SELECT-only lane that
// pool_test.go already reserves.
package integration

import (
	"context"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"

	"git.assilvestrar.club/lourenco/webmail/internal/imap"
	"git.assilvestrar.club/lourenco/webmail/internal/server"
)

// registryEnvPath is the shared, uncommitted dev/test environment file. Only the
// path is referenced here; credential values never enter the repository.
const registryEnvPath = "/home/claude/webmail-dev/dev.env"

// registryAccount is the SELECT-only test account the registry tests use.
const registryAccount = "3"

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

// registryAccountEnv loads the shared dev environment and returns the IMAP
// host, port and the SELECT-only test account's credentials, skipping when the
// environment file is absent.
func registryAccountEnv(t *testing.T) (host string, port int, user, pass string) {
	t.Helper()
	loadRegistryEnv(t)

	host = os.Getenv("WEBMAIL_IMAP_HOST")
	if host == "" {
		t.Skip("WEBMAIL_IMAP_HOST not set")
	}
	p, err := strconv.Atoi(os.Getenv("WEBMAIL_IMAP_PORT"))
	if err != nil {
		t.Fatalf("WEBMAIL_IMAP_PORT: %v", err)
	}
	user = os.Getenv("WEBMAIL_TEST" + registryAccount + "_USER")
	pass = os.Getenv("WEBMAIL_TEST" + registryAccount + "_PASS")
	if user == "" || pass == "" {
		t.Fatalf("dev environment is missing credentials for test%s", registryAccount)
	}
	return host, p, user, pass
}

// loadRegistryEnv loads the shared dev environment, setting only variables the
// caller has not already supplied. It skips the test when the file is absent.
func loadRegistryEnv(t *testing.T) {
	t.Helper()
	if os.Getenv("WEBMAIL_TEST1_USER") != "" {
		return
	}
	data, err := os.ReadFile(registryEnvPath)
	if err != nil {
		t.Skipf("dev environment unavailable: %v (see docs/dev-environment.md)", err)
	}
	for line := range strings.SplitSeq(string(data), "\n") {
		assignment, ok := strings.CutPrefix(strings.TrimSpace(line), "export ")
		if !ok {
			continue
		}
		name, value, ok := strings.Cut(assignment, "=")
		if !ok {
			continue
		}
		name = strings.TrimSpace(name)
		value = strings.Trim(strings.TrimSpace(value), `"'`)
		if _, exists := os.LookupEnv(name); !exists {
			t.Setenv(name, value)
		}
	}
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
