// This file exercises message search end to end against the provided mail
// server and the local Postgres cluster: it seeds a scratch mailbox with known
// messages, then finds a known corpus message twice — once from the IMAP
// fallback while the cache is cold, and once from the warm envelope cache after
// a sync. It also proves a body search, which the cache does not index, always
// takes the fallback.
//
// It is self-contained (its own pool, registry, seeding and cleanup) and skips
// cleanly when the shared dev environment is absent. It uses the test3 lane, so
// it never disturbs the fixture (test1) or sync (test2) tickets.
package integration

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"net"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"

	goimap "github.com/emersion/go-imap/v2"
	"github.com/emersion/go-imap/v2/imapclient"
	"github.com/jackc/pgx/v5/pgxpool"

	"git.assilvestrar.club/lourenco/webmail/internal/cache"
	"git.assilvestrar.club/lourenco/webmail/internal/imap"
	"git.assilvestrar.club/lourenco/webmail/internal/server"
	"git.assilvestrar.club/lourenco/webmail/internal/store"
)

// searchEnvPath is the shared, uncommitted dev/test environment file. Only the
// path is referenced here; credential values never enter the repository.
const searchEnvPath = "/home/claude/webmail-dev/dev.env"

// searchAccountSuffix is the provisioned test account lane this test owns.
const searchAccountSuffix = "3"

// searchMailbox is a scratch mailbox the test creates and removes, so it never
// depends on INBOX being empty nor disturbs another lane.
const searchMailbox = "SearchPageTest"

// searchMessageCount is how many messages the test seeds.
const searchMessageCount = 5

// TestSearchWarmCacheAndFallback finds a known message from the IMAP fallback
// while the cache is cold, then from the warm cache after a sync, and proves a
// body search always falls back.
func TestSearchWarmCacheAndFallback(t *testing.T) {
	host, port, user, pass := searchAccountEnv(t)
	pool := searchTestPool(t)
	ctx := t.Context()

	userID := searchCreateUser(t, pool, "search-warm-cold")

	client := searchDial(t, host, port, user, pass)
	base := time.Date(2026, 3, 1, 9, 0, 0, 0, time.UTC)
	uids := searchSeedMailbox(t, client, searchMailbox, base, searchMessageCount)
	t.Cleanup(func() { searchRemoveMailbox(t, host, port, user, pass, searchMailbox) })
	// The scratch mailbox was just created, so its UIDs are 1..count. The
	// "needle" message is index 1.
	wantUID := uids[1]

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

	envelopes := cache.NewEnvelopeRepository(pool)
	index := cache.NewIndexRepository(pool)
	searcher := server.NewCachedSearchStore(registry, index, envelopes)

	// Cold: the envelope cache has no index row, so the fallback answers from
	// IMAP SEARCH/SORT directly.
	cold, err := searcher.Search(ctx, server.SearchQuery{
		UserID: userID, Username: user, Password: pass, Mailbox: searchMailbox,
		Subject: "needle",
	}, 50, 0)
	if err != nil {
		t.Fatalf("cold search: %v", err)
	}
	if cold.Source != server.SearchSourceServer {
		t.Errorf("cold search source = %v, want server (IMAP fallback)", cold.Source)
	}
	if len(cold.Messages) != 1 || cold.Messages[0].UID != uint32(wantUID) {
		t.Fatalf("cold search messages = %+v, want only uid %d", cold.Messages, wantUID)
	}

	// Warm: sync the mailbox, then the same query is served from the cache.
	lease, err := registry.Acquire(ctx, user, pass)
	if err != nil {
		t.Fatalf("Acquire: %v", err)
	}
	syncer := imap.NewSyncer(searchEnvelopeStore{repo: envelopes}, searchIndexStore{repo: index})
	if _, err := syncer.Sync(ctx, lease, userID, searchMailbox, imap.DefaultSyncPageSize); err != nil {
		lease.Release()
		t.Fatalf("Sync: %v", err)
	}
	lease.Release()

	warm, err := searcher.Search(ctx, server.SearchQuery{
		UserID: userID, Username: user, Password: pass, Mailbox: searchMailbox,
		Subject: "needle",
	}, 50, 0)
	if err != nil {
		t.Fatalf("warm search: %v", err)
	}
	if warm.Source != server.SearchSourceCache {
		t.Errorf("warm search source = %v, want cache", warm.Source)
	}
	if len(warm.Messages) != 1 || warm.Messages[0].UID != uint32(wantUID) {
		t.Fatalf("warm search messages = %+v, want only uid %d", warm.Messages, wantUID)
	}
	if got := warm.Messages[0].Subject; !strings.Contains(got, "needle") {
		t.Errorf("warm result subject = %q, want the needle message", got)
	}

	// A body search is not cache-indexable, so it always takes the fallback,
	// warm cache or not.
	body, err := searcher.Search(ctx, server.SearchQuery{
		UserID: userID, Username: user, Password: pass, Mailbox: searchMailbox,
		Text: "zebracrossing",
	}, 50, 0)
	if err != nil {
		t.Fatalf("body search: %v", err)
	}
	if body.Source != server.SearchSourceServer {
		t.Errorf("body search source = %v, want server (cache does not index bodies)", body.Source)
	}
	if len(body.Messages) != 1 || body.Messages[0].UID != uint32(wantUID) {
		t.Fatalf("body search messages = %+v, want only uid %d", body.Messages, wantUID)
	}
}

// searchSeedMailbox recreates the named scratch mailbox and APPENDs count
// messages. Message index 1 carries the searchable subject and body markers, and
// the last message is flagged and left unseen. It returns the appended UIDs.
func searchSeedMailbox(t *testing.T, c *imapclient.Client, mailbox string, base time.Time, count int) []goimap.UID {
	t.Helper()
	if err := c.Delete(mailbox).Wait(); err != nil {
		t.Logf("delete pre-existing %q: %v", mailbox, err)
	}
	if err := c.Create(mailbox, nil).Wait(); err != nil {
		t.Fatalf("create %q: %v", mailbox, err)
	}

	uids := make([]goimap.UID, 0, count)
	for i := range count {
		subject := fmt.Sprintf("Search message %03d", i)
		body := fmt.Sprintf("ordinary body %d", i)
		if i == 1 {
			subject = "Search message 001 needle"
			body = "the body contains a zebracrossing marker"
		}
		raw := fmt.Appendf(nil,
			"From: Sender %d <sender%d@example.test>\r\n"+
				"To: search3@assilvestrar.club\r\n"+
				"Subject: %s\r\n"+
				"Date: %s\r\n"+
				"Message-ID: <search-%03d@example.test>\r\n"+
				"\r\n"+
				"%s\r\n",
			i, i, subject, base.Add(time.Duration(i)*time.Minute).Format(time.RFC1123Z), i, body)

		opts := &goimap.AppendOptions{Time: base.Add(time.Duration(i) * time.Minute)}
		if i == count-1 {
			opts.Flags = []goimap.Flag{goimap.FlagFlagged}
		}
		cmd := c.Append(mailbox, int64(len(raw)), opts)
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

// searchEnvelopeStore adapts cache.EnvelopeRepository to imap.EnvelopeWriter.
type searchEnvelopeStore struct {
	repo *cache.EnvelopeRepository
}

func (s searchEnvelopeStore) Upsert(ctx context.Context, record imap.EnvelopeRecord) error {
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

func (s searchEnvelopeStore) DeleteMailbox(ctx context.Context, userID int64, mailbox string) (int64, error) {
	return s.repo.DeleteMailbox(ctx, userID, mailbox)
}

// searchIndexStore adapts cache.IndexRepository to imap.IndexStore.
type searchIndexStore struct {
	repo *cache.IndexRepository
}

func (s searchIndexStore) Get(ctx context.Context, userID int64, mailbox string) (imap.MailboxState, error) {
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

func (s searchIndexStore) Update(ctx context.Context, state imap.MailboxState) error {
	return s.repo.Update(ctx, cache.MailboxState{
		UserID:        state.UserID,
		Mailbox:       state.Mailbox,
		UIDValidity:   state.UIDValidity,
		UIDNext:       state.UIDNext,
		HighestModSeq: state.HighestModSeq,
		Exists:        state.Exists,
	})
}

// searchRemoveMailbox deletes the named scratch mailbox after expunging its
// messages, opening its own connection so it still runs if the test connection
// is gone.
func searchRemoveMailbox(t *testing.T, host string, port int, user, pass, mailbox string) {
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

// searchAccountEnv loads the shared dev environment and returns the IMAP host,
// port and the test3 lane's credentials, skipping when the file is absent.
func searchAccountEnv(t *testing.T) (host string, port int, user, pass string) {
	t.Helper()
	searchLoadEnv(t)

	host = os.Getenv("WEBMAIL_IMAP_HOST")
	if host == "" {
		t.Skip("WEBMAIL_IMAP_HOST not set")
	}
	p, err := strconv.Atoi(os.Getenv("WEBMAIL_IMAP_PORT"))
	if err != nil {
		t.Fatalf("WEBMAIL_IMAP_PORT: %v", err)
	}
	user = os.Getenv("WEBMAIL_TEST" + searchAccountSuffix + "_USER")
	pass = os.Getenv("WEBMAIL_TEST" + searchAccountSuffix + "_PASS")
	if user == "" || pass == "" {
		t.Fatalf("dev environment is missing credentials for test%s", searchAccountSuffix)
	}
	return host, p, user, pass
}

// searchLoadEnv loads the shared dev environment, setting only variables the
// caller has not already supplied. It skips when the file is absent.
func searchLoadEnv(t *testing.T) {
	t.Helper()
	if os.Getenv("WEBMAIL_TEST1_USER") != "" {
		return
	}
	data, err := os.ReadFile(searchEnvPath)
	if err != nil {
		t.Skipf("dev environment unavailable: %v", err)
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

// searchTestPool returns a pool resolving unqualified names to a freshly
// migrated private schema, skipping when the dev DSN is absent.
func searchTestPool(t *testing.T) *pgxpool.Pool {
	t.Helper()
	dsn := os.Getenv("WEBMAIL_POSTGRES_DSN")
	if dsn == "" {
		t.Skip("WEBMAIL_POSTGRES_DSN is not set; skipping Postgres-backed search test")
	}
	ctx := t.Context()
	schema := fmt.Sprintf("search_test_%d", time.Now().UnixNano())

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

// searchCreateUser inserts a user and returns its id.
func searchCreateUser(t *testing.T, pool *pgxpool.Pool, username string) int64 {
	t.Helper()
	var id int64
	if err := pool.QueryRow(t.Context(),
		`INSERT INTO users (username) VALUES ($1) RETURNING id`, username).Scan(&id); err != nil {
		t.Fatalf("insert user %q: %v", username, err)
	}
	return id
}

// searchDial opens an implicit-TLS IMAP connection and logs in.
func searchDial(t *testing.T, host string, port int, user, pass string) *imapclient.Client {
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
