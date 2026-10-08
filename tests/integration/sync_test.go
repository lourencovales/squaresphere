// This file exercises the cold initial sync (internal/imap/sync.go) end to end
// against the provided mail server and the local Postgres cluster: it seeds a
// dedicated mailbox with more than two pages of messages, syncs it cold, and
// asserts every message is cached and the second page is exactly right.
//
// It is deliberately self-contained so the other integration tickets stay
// independent, and it skips cleanly when the shared dev environment is absent.
// It uses the test2 lane (the fixture tests use test1 and seed only test1).
package integration

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"net"
	"os"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	goimap "github.com/emersion/go-imap/v2"
	"github.com/emersion/go-imap/v2/imapclient"
	"github.com/jackc/pgx/v5/pgxpool"

	"git.assilvestrar.club/lourenco/webmail/internal/cache"
	"git.assilvestrar.club/lourenco/webmail/internal/imap"
	"git.assilvestrar.club/lourenco/webmail/internal/store"
)

// syncEnvPath is the shared, uncommitted dev/test environment file. Only the
// path is referenced here; credential values never enter the repository.
const syncEnvPath = "/home/claude/webmail-dev/dev.env"

// syncAccountSuffix is the provisioned test account lane this test owns.
const syncAccountSuffix = "2"

// syncMailbox is a scratch mailbox the test creates and removes, so it never
// depends on INBOX being empty nor disturbs another lane.
const syncMailbox = "SyncPageTest"

// syncMessageCount seeds more than two pages at syncPageSize.
const (
	syncMessageCount = 200
	syncPageSize     = 50
)

// TestInitialSyncPaginates syncs a 200-message mailbox cold and checks that the
// cache holds every message and that page two matches the newest-first order.
func TestInitialSyncPaginates(t *testing.T) {
	host, port, user, pass := syncAccountEnv(t)
	pool := syncTestPool(t)
	ctx := t.Context()

	userID := syncCreateUser(t, pool, "sync-initial")

	client := syncDial(t, host, port, user, pass)
	base := time.Date(2026, 2, 1, 12, 0, 0, 0, time.UTC)
	uids := syncSeedMailbox(t, client, syncMailbox, base, syncMessageCount)
	t.Cleanup(func() { syncRemoveMailbox(t, host, port, user, pass, syncMailbox) })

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

	lease, err := registry.Acquire(ctx, user, pass)
	if err != nil {
		t.Fatalf("Acquire: %v", err)
	}

	envelopes := cache.NewEnvelopeRepository(pool)
	index := cache.NewIndexRepository(pool)
	syncer := imap.NewSyncer(syncEnvelopeStore{repo: envelopes}, syncIndexStore{repo: index})
	result, err := syncer.Sync(ctx, lease, userID, syncMailbox, syncPageSize)
	lease.Release()
	if err != nil {
		t.Fatalf("Sync: %v", err)
	}

	if result.Exists != syncMessageCount || result.Cached != syncMessageCount {
		t.Errorf("result = %+v, want exists and cached %d", result, syncMessageCount)
	}

	all, err := envelopes.List(ctx, userID, syncMailbox, result.UIDValidity, syncMessageCount+1, 0)
	if err != nil {
		t.Fatalf("list all: %v", err)
	}
	if len(all) != syncMessageCount {
		t.Fatalf("cached %d envelopes, want %d", len(all), syncMessageCount)
	}

	// APPEND assigns ascending UIDs, so the newest-first list is their reverse.
	want := slices.Clone(uids)
	slices.Reverse(want)
	for i, e := range all {
		if e.UID != uint32(want[i]) {
			t.Fatalf("row %d uid = %d, want %d (newest-first order)", i, e.UID, want[i])
		}
	}

	secondPage, err := envelopes.List(ctx, userID, syncMailbox, result.UIDValidity, syncPageSize, syncPageSize)
	if err != nil {
		t.Fatalf("list second page: %v", err)
	}
	if len(secondPage) != syncPageSize {
		t.Fatalf("second page has %d rows, want %d", len(secondPage), syncPageSize)
	}
	wantSecond := want[syncPageSize : 2*syncPageSize]
	for i, e := range secondPage {
		if e.UID != uint32(wantSecond[i]) {
			t.Errorf("second page row %d uid = %d, want %d", i, e.UID, wantSecond[i])
		}
	}

	// The seeded subjects are decoded and cached, not left as raw headers.
	if got := string(all[0].Envelope); !strings.Contains(got, fmt.Sprintf("Sync message %03d", syncMessageCount-1)) {
		t.Errorf("newest envelope = %s, want the last seeded subject", got)
	}

	// The mailbox index records the baseline a later reconnect compares against.
	state, err := index.Get(ctx, userID, syncMailbox)
	if err != nil {
		t.Fatalf("index Get: %v", err)
	}
	if state.UIDValidity != result.UIDValidity || state.Exists != syncMessageCount {
		t.Errorf("index = %+v, want uidvalidity %d and exists %d", state, result.UIDValidity, syncMessageCount)
	}
}

// syncEnvelopeStore adapts cache.EnvelopeRepository to imap.EnvelopeWriter.
type syncEnvelopeStore struct {
	repo *cache.EnvelopeRepository
}

func (s syncEnvelopeStore) Upsert(ctx context.Context, record imap.EnvelopeRecord) error {
	return s.repo.Upsert(ctx, cache.Envelope{
		UserID:       record.UserID,
		Mailbox:      record.Mailbox,
		UIDValidity:  record.UIDValidity,
		UID:          record.UID,
		Flags:        record.Flags,
		Envelope:     record.Envelope,
		ModSeq:       record.ModSeq,
		Size:         record.Size,
		InternalDate: record.InternalDate,
	})
}

// DeleteMailbox adapts cache.EnvelopeRepository.DeleteMailbox to the seam.
func (s syncEnvelopeStore) DeleteMailbox(ctx context.Context, userID int64, mailbox string) (int64, error) {
	return s.repo.DeleteMailbox(ctx, userID, mailbox)
}

// syncIndexStore adapts cache.IndexRepository to imap.IndexStore.
type syncIndexStore struct {
	repo *cache.IndexRepository
}

// Get adapts cache.IndexRepository.Get, translating the cache's not-found
// sentinel into the syncer's so a fresh mailbox is a cold sync.
func (s syncIndexStore) Get(ctx context.Context, userID int64, mailbox string) (imap.MailboxState, error) {
	state, err := s.repo.Get(ctx, userID, mailbox)
	if errors.Is(err, cache.ErrNotFound) {
		return imap.MailboxState{}, imap.ErrNotIndexed
	}
	if err != nil {
		return imap.MailboxState{}, err
	}
	return imap.MailboxState{
		UserID:        state.UserID,
		Mailbox:       state.Mailbox,
		UIDValidity:   state.UIDValidity,
		UIDNext:       state.UIDNext,
		HighestModSeq: state.HighestModSeq,
		Exists:        state.Exists,
	}, nil
}

func (s syncIndexStore) Update(ctx context.Context, state imap.MailboxState) error {
	return s.repo.Update(ctx, cache.MailboxState{
		UserID:        state.UserID,
		Mailbox:       state.Mailbox,
		UIDValidity:   state.UIDValidity,
		UIDNext:       state.UIDNext,
		HighestModSeq: state.HighestModSeq,
		Exists:        state.Exists,
	})
}

// syncSeedMailbox recreates the named scratch mailbox and APPENDs count
// messages with strictly increasing internal dates, returning their UIDs in
// append order.
func syncSeedMailbox(t *testing.T, c *imapclient.Client, mailbox string, base time.Time, count int) []goimap.UID {
	t.Helper()
	if err := c.Delete(mailbox).Wait(); err != nil {
		t.Logf("delete pre-existing %q: %v", mailbox, err)
	}
	if err := c.Create(mailbox, nil).Wait(); err != nil {
		t.Fatalf("create %q: %v", mailbox, err)
	}

	uids := make([]goimap.UID, 0, count)
	for i := range count {
		raw := fmt.Appendf(nil,
			"From: Sender %d <sender%d@example.test>\r\n"+
				"To: test2@assilvestrar.club\r\n"+
				"Subject: Sync message %03d\r\n"+
				"Date: %s\r\n"+
				"Message-ID: <sync-%03d@example.test>\r\n"+
				"\r\n"+
				"body %d\r\n",
			i, i, i, base.Add(time.Duration(i)*time.Minute).Format(time.RFC1123Z), i, i)

		cmd := c.Append(mailbox, int64(len(raw)), &goimap.AppendOptions{Time: base.Add(time.Duration(i) * time.Minute)})
		if _, err := cmd.Write(raw); err != nil {
			t.Fatalf("append %d: %v", i, err)
		}
		if err := cmd.Close(); err != nil {
			t.Fatalf("append %d close: %v", i, err)
		}
		data, err := cmd.Wait()
		if err != nil {
			t.Fatalf("append %d wait: %v", i, err)
		}
		uids = append(uids, data.UID)
	}
	return uids
}

// syncRemoveMailbox deletes the named scratch mailbox after expunging its
// messages, opening its own connection so it still runs if the test connection
// is gone.
func syncRemoveMailbox(t *testing.T, host string, port int, user, pass, mailbox string) {
	t.Helper()
	c, err := imapclient.DialTLS(net.JoinHostPort(host, strconv.Itoa(port)), &imapclient.Options{
		TLSConfig: &tls.Config{ServerName: host},
		Dialer:    &net.Dialer{Timeout: 10 * time.Second},
	})
	if err != nil {
		t.Logf("cleanup dial: %v", err)
		return
	}
	defer func() { _ = c.Close() }()
	if err := c.Login(user, pass).Wait(); err != nil {
		t.Logf("cleanup login: %v", err)
		return
	}
	if _, err := c.Select(mailbox, nil).Wait(); err != nil {
		// The mailbox is already gone; that is a successful cleanup.
		t.Logf("cleanup select %q: %v", mailbox, err)
		return
	}
	var all goimap.UIDSet
	all.AddRange(1, 0) // 1:* — every message
	if _, err := c.Store(all, &goimap.StoreFlags{Op: goimap.StoreFlagsAdd, Silent: true, Flags: []goimap.Flag{goimap.FlagDeleted}}, nil).Collect(); err != nil {
		t.Logf("cleanup store deleted: %v", err)
	}
	if _, err := c.UIDExpunge(all).Collect(); err != nil {
		t.Logf("cleanup expunge: %v", err)
	}
	if err := c.Unselect().Wait(); err != nil {
		t.Logf("cleanup unselect: %v", err)
	}
	if err := c.Delete(mailbox).Wait(); err != nil {
		t.Logf("cleanup delete %q: %v", mailbox, err)
	}
}

// syncAccountEnv loads the shared dev environment and returns the IMAP host,
// port and the test2 lane's credentials, skipping when the file is absent.
func syncAccountEnv(t *testing.T) (host string, port int, user, pass string) {
	t.Helper()
	syncLoadEnv(t)

	host = os.Getenv("WEBMAIL_IMAP_HOST")
	if host == "" {
		t.Skip("WEBMAIL_IMAP_HOST not set")
	}
	p, err := strconv.Atoi(os.Getenv("WEBMAIL_IMAP_PORT"))
	if err != nil {
		t.Fatalf("WEBMAIL_IMAP_PORT: %v", err)
	}
	user = os.Getenv("WEBMAIL_TEST" + syncAccountSuffix + "_USER")
	pass = os.Getenv("WEBMAIL_TEST" + syncAccountSuffix + "_PASS")
	if user == "" || pass == "" {
		t.Fatalf("dev environment is missing credentials for test%s", syncAccountSuffix)
	}
	return host, p, user, pass
}

// syncLoadEnv loads the shared dev environment, setting only variables the
// caller has not already supplied. It skips the test when the file is absent.
func syncLoadEnv(t *testing.T) {
	t.Helper()
	if os.Getenv("WEBMAIL_TEST1_USER") != "" {
		return
	}
	data, err := os.ReadFile(syncEnvPath)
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

// syncTestPool returns a pool resolving unqualified names to a freshly migrated
// private schema, skipping when the dev DSN is absent.
func syncTestPool(t *testing.T) *pgxpool.Pool {
	t.Helper()
	dsn := os.Getenv("WEBMAIL_POSTGRES_DSN")
	if dsn == "" {
		t.Skip("WEBMAIL_POSTGRES_DSN is not set; skipping Postgres-backed sync test")
	}
	ctx := t.Context()
	schema := fmt.Sprintf("sync_test_%d", time.Now().UnixNano())

	admin, err := pgxpool.New(ctx, dsn)
	if err != nil {
		t.Fatalf("connect admin pool: %v", err)
	}
	if _, err := admin.Exec(ctx, "CREATE SCHEMA "+schema); err != nil {
		admin.Close()
		t.Fatalf("create schema %s: %v", schema, err)
	}
	t.Cleanup(func() {
		dropCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if _, err := admin.Exec(dropCtx, "DROP SCHEMA "+schema+" CASCADE"); err != nil {
			t.Errorf("drop schema %s: %v", schema, err)
		}
		admin.Close()
	})

	cfg, err := pgxpool.ParseConfig(dsn)
	if err != nil {
		t.Fatalf("parse dsn: %v", err)
	}
	cfg.ConnConfig.RuntimeParams["search_path"] = schema
	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		t.Fatalf("connect test pool: %v", err)
	}
	t.Cleanup(pool.Close)

	if err := store.New(pool).Migrate(ctx); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	return pool
}

// syncCreateUser inserts a user and returns its id.
func syncCreateUser(t *testing.T, pool *pgxpool.Pool, username string) int64 {
	t.Helper()
	var id int64
	if err := pool.QueryRow(t.Context(),
		`INSERT INTO users (username) VALUES ($1) RETURNING id`, username).Scan(&id); err != nil {
		t.Fatalf("insert user %q: %v", username, err)
	}
	return id
}

// syncDial opens an implicit-TLS IMAP connection and logs in.
func syncDial(t *testing.T, host string, port int, user, pass string) *imapclient.Client {
	t.Helper()
	c, err := imapclient.DialTLS(net.JoinHostPort(host, strconv.Itoa(port)), &imapclient.Options{
		TLSConfig: &tls.Config{ServerName: host},
		Dialer:    &net.Dialer{Timeout: 10 * time.Second},
	})
	if err != nil {
		t.Fatalf("dial IMAP: %v", err)
	}
	t.Cleanup(func() {
		if err := c.Logout().Wait(); err != nil {
			t.Logf("logout: %v", err)
		}
	})
	if err := c.Login(user, pass).Wait(); err != nil {
		t.Fatalf("login: %v", err)
	}
	return c
}
